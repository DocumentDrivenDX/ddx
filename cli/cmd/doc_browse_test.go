package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/docbrowser/web"
	"github.com/stretchr/testify/require"
)

// skipUnlessTrussHost skips a test that needs the Truss store's private
// PostgreSQL. The Truss module builds that host only for linux/amd64,
// linux/arm64 and darwin/arm64, and refuses to run as root; everywhere else
// the test skips with a stated reason instead of failing (TP-022).
func skipUnlessTrussHost(t *testing.T) {
	t.Helper()
	supported := (runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64")) ||
		(runtime.GOOS == "darwin" && runtime.GOARCH == "arm64")
	if !supported {
		t.Skipf("Truss runs only on linux/amd64, linux/arm64 and darwin/arm64; skipping on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if uid := os.Geteuid(); uid == 0 {
		t.Skip("Truss refuses to run as root; skipping")
	}
}

func TestDocBrowseQuickStartWithoutConfiguredRoots(t *testing.T) {
	skipUnlessTrussHost(t)
	isolateHome(t)
	if _, err := web.BrowserBundle(); err != nil {
		t.Skip("the browser bundle is not built:", err)
	}
	// Run offline like the release job: serve the default plugin tarball from
	// a local stub and simulate a released binary, which installs the ddx
	// plugin from its own release tag instead of a latest-release lookup.
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	serveDefaultDDxPluginArchive(t)
	project := filepath.Join(t.TempDir(), "your-project")
	require.NoError(t, os.Mkdir(project, 0o755))
	t.Chdir(project)
	gitIn(t, project, "init")
	factory := NewCommandFactory(project)
	factory.Version = defaultPluginArchiveTag
	for _, args := range [][]string{{"init"}, {"plugin", "install", "ddx"}} {
		out, err := executeCommand(factory.NewRootCommand(), args...)
		require.NoError(t, err, out)
	}
	writeString(t, filepath.Join(project, "docs", "guide.md"), "---\nddx:\n  id: guide\n---\n# Guide\n")
	for _, args := range [][]string{{"doctor"}, {"persona", "list"}, {"doc", "validate"}, {"doc", "graph"}} {
		out, err := executeCommand(factory.NewRootCommand(), args...)
		require.NoError(t, err, out)
	}
	require.NoDirExists(t, filepath.Join(project, ".ddx", "graphs"))
	require.NoFileExists(t, filepath.Join(project, ".helix.yml"))
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := socket.Addr().(*net.TCPAddr).Port
	require.NoError(t, socket.Close())

	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	command := factory.newDocBrowseCommand()
	command.SetArgs([]string{"--port", strconv.Itoa(port)})
	stdout, write := net.Pipe()
	defer stdout.Close()
	defer write.Close()
	var diagnostics bytes.Buffer
	command.SetErr(&diagnostics)
	command.SetOut(write)
	command.SetIn(strings.NewReader(""))
	stopped := make(chan error, 1)
	go func() {
		defer write.Close()
		stopped <- command.ExecuteContext(ctx)
	}()
	require.NoError(t, stdout.SetReadDeadline(time.Now().Add(2*time.Minute)))
	terminal := bufio.NewReader(stdout)
	launch, err := terminal.ReadString('\n')
	if err != nil {
		select {
		case runErr := <-stopped:
			require.NoError(t, runErr, "doc browse exited before printing launch URL (stderr=%q)", diagnostics.String())
		default:
		}
	}
	require.NoError(t, err)
	_, err = terminal.ReadString('\n')
	require.NoError(t, err)
	browserURL, err := url.Parse(strings.TrimSpace(launch))
	require.NoError(t, err)
	token := strings.TrimPrefix(browserURL.Fragment, "t=")
	origin := "http://" + browserURL.Host

	session := browseRequest(t, ctx, origin, "/session", token, "")
	sync := browseNDJSON(t, ctx, origin, "/api/sync", session["token"].(string), `{"format":2,"position":""}`)
	require.Len(t, sync, 3)
	var header map[string]any
	require.NoError(t, json.Unmarshal([]byte(sync[0]), &header))
	require.Equal(t, true, header["reset"])
	require.Equal(t, "truss 0.2.0", header["source"])
	var nodeFound bool
	for _, line := range sync[1 : len(sync)-1] {
		if strings.Contains(string(line), `"text":"your-project"`) && strings.Contains(string(line), `"text":"guide"`) {
			nodeFound = true
		}
	}
	require.True(t, nodeFound, "expected the guide document in the copy stream")
	cancel()
	require.NoError(t, <-stopped)
	require.Equal(t, "Using the docs/ folder for your-project because no document roots are configured.\n", diagnostics.String())
}

// A start that fails before the store opens leaves no port reservation behind:
// the workspace stays free for another run or another port.
func TestDocBrowseFailedStoreOpenLeavesNoReservation(t *testing.T) {
	home := isolateHome(t)
	if _, err := web.BrowserBundle(); err != nil {
		t.Skip("the browser bundle is not built:", err)
	}
	project := filepath.Join(t.TempDir(), "your-project")
	require.NoError(t, os.Mkdir(project, 0o755))
	t.Chdir(project)
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	port := socket.Addr().(*net.TCPAddr).Port
	require.NoError(t, socket.Close())

	// Make the workspace's Truss state root a regular file so opening the
	// store fails at once, wherever Truss can build its host.
	root := filepath.Join(home, ".local", "state", "ddx", "doc-browser")
	writeString(t, filepath.Join(root, "default", "truss"), "")

	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	command := NewCommandFactory(project).newDocBrowseCommand()
	command.SetArgs([]string{"--port", strconv.Itoa(port)})
	var diagnostics bytes.Buffer
	command.SetErr(&diagnostics)
	command.SetOut(io.Discard)
	command.SetIn(strings.NewReader(""))
	require.Error(t, command.ExecuteContext(ctx))

	require.NoFileExists(t, filepath.Join(root, ".ports", strconv.Itoa(port)))
	require.NoFileExists(t, filepath.Join(root, "default", "port"))
}

func browseRequest(t *testing.T, ctx context.Context, origin, path, token, body string) map[string]any {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", origin)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	var answer map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&answer))
	return answer
}

// browseNDJSON posts one request and returns its response lines.
func browseNDJSON(t *testing.T, ctx context.Context, origin, path, token, body string) []string {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, origin+path, strings.NewReader(body))
	require.NoError(t, err)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Origin", origin)
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)
	require.Equal(t, "application/x-ndjson", resp.Header.Get("Content-Type"))
	raw, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for i, line := range lines {
		require.NotEmpty(t, line, "line %d is empty", i)
	}
	return lines
}

// The browse command has exactly one store. There is no flag to opt out of
// it and no second encoding to fall back to.
func TestDocBrowseHasOneStore(t *testing.T) {
	command := NewCommandFactory(t.TempDir()).newDocBrowseCommand()
	require.NotNil(t, command.Flags().Lookup("workspace"))
	require.Nil(t, command.Flags().Lookup("no-truss"))
}
