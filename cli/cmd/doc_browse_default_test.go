//go:build !truss

package cmd

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestDocBrowseQuickStartWithoutConfiguredRoots(t *testing.T) {
	isolateHome(t)
	project := filepath.Join(t.TempDir(), "your-project")
	require.NoError(t, os.Mkdir(project, 0o755))
	t.Chdir(project)
	gitIn(t, project, "init")
	factory := NewCommandFactory(project)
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

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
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
	go func() { stopped <- command.ExecuteContext(ctx) }()
	require.NoError(t, stdout.SetReadDeadline(time.Now().Add(5*time.Second)))
	terminal := bufio.NewReader(stdout)
	launch, err := terminal.ReadString('\n')
	require.NoError(t, err)
	_, err = terminal.ReadString('\n')
	require.NoError(t, err)
	browserURL, err := url.Parse(strings.TrimSpace(launch))
	require.NoError(t, err)
	token := strings.TrimPrefix(browserURL.Fragment, "t=")
	origin := "http://" + browserURL.Host

	session := browseRequest(t, ctx, origin, "/session", token, "")
	sync := browseRequest(t, ctx, origin, "/api/sync", session["token"].(string), `{"format":1}`)
	require.Equal(t, "ddx", sync["source"])
	nodes := sync["nodes"].([]any)
	require.Len(t, nodes, 1)
	require.Equal(t, []any{"your-project", "guide"}, nodes[0].(map[string]any)["key"])
	cancel()
	require.NoError(t, <-stopped)
	require.Equal(t, "Using the docs/ folder for your-project because no document roots are configured.\n", diagnostics.String())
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

func TestDocBrowseDefaultHasNoTrussFlags(t *testing.T) {
	command := NewCommandFactory(t.TempDir()).newDocBrowseCommand()
	for _, name := range []string{"workspace", "no-truss"} {
		require.Nil(t, command.Flags().Lookup(name))
	}
}
