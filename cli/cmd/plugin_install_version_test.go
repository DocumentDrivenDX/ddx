package cmd

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/registry"
	updatepkg "github.com/DocumentDrivenDX/ddx/internal/update"
	"github.com/stretchr/testify/require"
)

// These tests guard the fix for the v0.7.0-alpha2 release-job failure:
// `ddx plugin install ddx` fell back to the hardcoded registry version 0.4.7,
// a tag that never existed, and got HTTP 404. A released binary must install
// the default ddx plugin from its own release tag; a dev build keeps the
// latest-release lookup but must fail loudly when the lookup fails instead of
// downloading a version that may not exist. No test here touches the network.

const (
	// defaultPluginArchiveTag is the release tag the offline transport stub
	// serves for the default ddx plugin tarball.
	defaultPluginArchiveTag = "v9.9.9-test"
	// defaultPluginArchiveVersion is defaultPluginArchiveTag without the 'v'.
	defaultPluginArchiveVersion = "9.9.9-test"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (fn roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

// serveDefaultDDxPluginArchive swaps http.DefaultTransport for a stub that
// serves a tar.gz of the real repository layout (library/, and the ddx skill
// trees) for the default ddx plugin release-tarball URL. Any other request to
// github.com gets a 404, so an unexpected download fails the test loudly
// instead of reaching GitHub. Requests to other hosts (the local browser on
// 127.0.0.1, say) pass through untouched, so tests stay offline as far as DDx
// releases are concerned.
func serveDefaultDDxPluginArchive(t *testing.T) {
	t.Helper()
	payload := buildDefaultDDxPluginArchive(t)
	orig := http.DefaultTransport
	http.DefaultTransport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(req.URL.Host, "github.com") {
			return orig.RoundTrip(req)
		}
		want := "/DocumentDrivenDX/ddx/archive/refs/tags/" + defaultPluginArchiveTag + ".tar.gz"
		if req.Method != http.MethodGet || req.URL.Path != want {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(strings.NewReader("offline stub: unexpected request " + req.URL.String())),
				Header:     make(http.Header),
				Request:    req,
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewReader(payload)),
			Header:     make(http.Header),
			Request:    req,
		}, nil
	})
	t.Cleanup(func() { http.DefaultTransport = orig })
}

// buildDefaultDDxPluginArchive packs the files a real v<tag> tarball carries
// for installing the default plugin: the library/ tree copied into
// .ddx/plugins/ddx, plus the ddx skill folders copied into .agents/skills/
// and .claude/skills/. It reads the live checkout, so the archive keeps up
// with the repository without a second embedded copy.
func buildDefaultDDxPluginArchive(t *testing.T) []byte {
	t.Helper()
	repoRoot := filepath.Clean(filepath.Join("..", ".."))
	top := "ddx-" + defaultPluginArchiveVersion

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	addTree := func(rel string) {
		root := filepath.Join(repoRoot, filepath.FromSlash(rel))
		require.DirExists(t, root, "repository tree missing: %s", rel)
		err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name, err := filepath.Rel(repoRoot, path)
			if err != nil {
				return err
			}
			name = top + "/" + filepath.ToSlash(name)
			info, err := d.Info()
			if err != nil {
				return err
			}
			hdr := tar.Header{Name: name, Mode: int64(info.Mode())}
			switch {
			case d.IsDir():
				hdr.Typeflag = tar.TypeDir
			default:
				hdr.Typeflag = tar.TypeReg
				hdr.Size = info.Size()
			}
			if err := tw.WriteHeader(&hdr); err != nil {
				return err
			}
			if info.Mode().IsRegular() {
				data, readErr := os.ReadFile(path)
				if readErr != nil {
					return readErr
				}
				_, err = tw.Write(data)
				return err
			}
			return nil
		})
		require.NoError(t, err)
	}
	addTree("library")
	addTree(".agents/skills/ddx")
	addTree(".claude/skills/ddx")

	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

// capturingPrepare records the package version the installer would download
// and returns an empty prepared package, standing in for the download.
func capturingPrepare(got *string) func(*registry.Package, string) (*registry.Prepared, error) {
	return func(pkg *registry.Package, _ string) (*registry.Prepared, error) {
		*got = pkg.Version
		return &registry.Prepared{Entry: registry.InstalledEntry{
			Name: pkg.Name, Version: pkg.Version, Type: pkg.Type, Source: pkg.Source,
		}}, nil
	}
}

func forbiddenLookup(t *testing.T) func(string) (*updatepkg.GitHubRelease, error) {
	t.Helper()
	return func(string) (*updatepkg.GitHubRelease, error) {
		t.Fatalf("latest-release lookup must not run; the binary's own tag decides the version")
		return nil, nil
	}
}

// TestPluginInstall_DDx_ReleaseBuildUsesOwnVersion proves a released binary
// installs the default ddx plugin from its own version tag and never queries
// the latest-release endpoint (whose answer cannot beat the tag it came from).
func TestPluginInstall_DDx_ReleaseBuildUsesOwnVersion(t *testing.T) {
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	isolateHome(t)
	workDir := t.TempDir()

	factory := NewCommandFactory(workDir)
	factory.Version = defaultPluginArchiveVersion
	factory.updateFetchLatestReleaseForRepo = forbiddenLookup(t)
	var downloaded string
	factory.updatePreparePackage = capturingPrepare(&downloaded)

	output, err := executeCommand(factory.NewRootCommand(), "plugin", "install", "ddx")
	require.NoError(t, err, output)
	require.Equal(t, defaultPluginArchiveVersion, downloaded)
	require.Contains(t, output, "Installing ddx "+defaultPluginArchiveVersion)

	state, loadErr := registry.LoadStateFor(false)
	require.NoError(t, loadErr)
	entry := state.FindInstalled("ddx")
	require.NotNil(t, entry, "install must record the ddx plugin")
	require.Equal(t, defaultPluginArchiveVersion, entry.Version)
}

// TestPluginInstall_DDx_DevBuildUsesLatestLookup proves a dev build still
// resolves the default plugin through the latest-release lookup.
func TestPluginInstall_DDx_DevBuildUsesLatestLookup(t *testing.T) {
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	isolateHome(t)
	workDir := t.TempDir()

	factory := NewCommandFactory(workDir)
	factory.Version = "dev"
	factory.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
		return &updatepkg.GitHubRelease{TagName: "v8.8.8"}, nil
	}
	var downloaded string
	factory.updatePreparePackage = capturingPrepare(&downloaded)

	output, err := executeCommand(factory.NewRootCommand(), "plugin", "install", "ddx")
	require.NoError(t, err, output)
	require.Equal(t, "8.8.8", downloaded)
	require.Contains(t, output, "Installing ddx 8.8.8")
}

// TestPluginInstall_DDx_LookupFailureIsAnError proves a failed lookup on a
// dev build stops the install with a clear error. It must never fall back to
// a hardcoded registry version — the old 0.4.7 pin named a tag that never
// existed and produced HTTP 404 downloads.
func TestPluginInstall_DDx_LookupFailureIsAnError(t *testing.T) {
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	isolateHome(t)
	workDir := t.TempDir()

	factory := NewCommandFactory(workDir)
	factory.Version = "dev"
	factory.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
		return nil, io.ErrUnexpectedEOF
	}
	prepared := false
	factory.updatePreparePackage = func(pkg *registry.Package, root string) (*registry.Prepared, error) {
		prepared = true
		return capturingPrepare(new(string))(pkg, root)
	}

	output, err := executeCommand(factory.NewRootCommand(), "plugin", "install", "ddx")
	require.Error(t, err)
	require.Contains(t, err.Error(), "resolving the latest ddx release")
	require.NotContains(t, err.Error(), "0.4.7")
	require.False(t, prepared, "a failed lookup must stop before any download is prepared")

	state, loadErr := registry.LoadStateFor(false)
	require.NoError(t, loadErr)
	require.Nil(t, state.FindInstalled("ddx"), "a failed install must leave no record behind")
	_ = output
}

// TestPluginUpdate_DDx_ReleaseBuildUsesOwnVersion proves `ddx update` moves
// the default plugin onto the binary's own release tag without a lookup.
func TestPluginUpdate_DDx_ReleaseBuildUsesOwnVersion(t *testing.T) {
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	isolateHome(t)
	te := NewTestEnvironment(t, WithGitInit(false))
	writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "ddx", Version: "1.0.0"}})

	factory := NewCommandFactory(te.Dir)
	factory.Version = defaultPluginArchiveVersion
	factory.updateFetchLatestReleaseForRepo = forbiddenLookup(t)
	var downloaded string
	factory.updatePreparePackage = capturingPrepare(&downloaded)

	output, err := executeCommand(factory.NewRootCommand(), "update", "ddx")
	require.NoError(t, err, output)
	require.Equal(t, defaultPluginArchiveVersion, downloaded)
	require.Contains(t, output, "ddx 1.0.0 → "+defaultPluginArchiveVersion)

	state, loadErr := registry.LoadStateFor(false)
	require.NoError(t, loadErr)
	entry := state.FindInstalled("ddx")
	require.NotNil(t, entry)
	require.Equal(t, defaultPluginArchiveVersion, entry.Version)
}

// TestPluginUpdate_DDx_LookupFailureIsAnError proves `ddx update` reports a
// failed lookup instead of silently reinstalls a pinned version that may not
// exist.
func TestPluginUpdate_DDx_LookupFailureIsAnError(t *testing.T) {
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")
	isolateHome(t)
	te := NewTestEnvironment(t, WithGitInit(false))
	writeRegistryInstalled(t, []registry.InstalledEntry{{Name: "ddx", Version: "1.0.0"}})

	factory := NewCommandFactory(te.Dir)
	factory.Version = "dev"
	factory.updateFetchLatestReleaseForRepo = func(string) (*updatepkg.GitHubRelease, error) {
		return nil, io.ErrUnexpectedEOF
	}
	prepared := false
	factory.updatePreparePackage = func(pkg *registry.Package, root string) (*registry.Prepared, error) {
		prepared = true
		return capturingPrepare(new(string))(pkg, root)
	}

	output, err := executeCommand(factory.NewRootCommand(), "update", "ddx")
	require.Error(t, err)
	require.Contains(t, err.Error(), "resolving the latest ddx release")
	require.False(t, prepared, "a failed lookup must stop before any download is prepared")

	state, loadErr := registry.LoadStateFor(false)
	require.NoError(t, loadErr)
	entry := state.FindInstalled("ddx")
	require.NotNil(t, entry)
	require.Equal(t, "1.0.0", entry.Version, "a failed update must leave the record alone")
	_ = output
}
