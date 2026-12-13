package docbrowser

import (
	"net"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkspacePort(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	_, err := PrepareWorkspace("two", DefaultPort, false)
	require.ErrorContains(t, err, "needs --port")
	_, err = PrepareWorkspace("two", DefaultPort, true)
	require.ErrorContains(t, err, "belongs to the default workspace")
	plan, err := PrepareWorkspace("two", 49002, true)
	require.NoError(t, err)
	require.Equal(t, 49002, plan.Port)
	require.Equal(t, filepath.Join(state, "ddx", "doc-browser", "two", "truss"), plan.Dir)
	release, err := plan.Reserve()
	require.NoError(t, err)
	_ = release // the reservation survives while the workspace serves
	plan, err = PrepareWorkspace("two", DefaultPort, false)
	require.NoError(t, err)
	require.Equal(t, 49002, plan.Port)
	_, err = PrepareWorkspace("two", 49003, true)
	require.ErrorContains(t, err, "tied to 127.0.0.1:49002")
	other, err := PrepareWorkspace("other", 49002, true)
	require.NoError(t, err)
	_, err = other.Reserve()
	require.ErrorContains(t, err, "already reserved")
}

// A run that fails before the store opens releases exactly the records its
// own reserve created, so the port stays free for the next run; releasing
// twice is safe and never touches a record an earlier run left.
func TestWorkspaceReserveRelease(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	root := filepath.Join(state, "ddx", "doc-browser")
	plan, err := PrepareWorkspace("demo", 49010, true)
	require.NoError(t, err)
	release, err := plan.Reserve()
	require.NoError(t, err)
	claim := filepath.Join(root, ".ports", "49010")
	record := filepath.Join(root, "demo", "port")
	require.FileExists(t, claim)
	require.FileExists(t, record)
	require.NoError(t, release())
	require.NoError(t, release())
	require.NoFileExists(t, claim)
	require.NoFileExists(t, record)
	other, err := PrepareWorkspace("other", 49010, true)
	require.NoError(t, err)
	second, err := other.Reserve()
	require.NoError(t, err)
	require.NoError(t, second())
}

func TestWorkspaceListenFailureDoesNotReservePort(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	socket, err := net.Listen("tcp4", "127.0.0.1:0")
	require.NoError(t, err)
	defer socket.Close()
	busy := socket.Addr().(*net.TCPAddr).Port
	plan, err := PrepareWorkspace("demo", busy, true)
	require.NoError(t, err)
	_, err = Listen(Options{Port: plan.Port})
	require.Error(t, err)
	require.NoFileExists(t, filepath.Join(filepath.Dir(plan.Dir), "port"))
	listener, err := Listen(Options{})
	require.NoError(t, err)
	defer listener.Close()
	free := listener.listener.Addr().(*net.TCPAddr).Port
	plan, err = PrepareWorkspace("demo", free, true)
	require.NoError(t, err)
	release, err := plan.Reserve()
	require.NoError(t, err)
	_ = release
	saved, err := PrepareWorkspace("demo", DefaultPort, false)
	require.NoError(t, err)
	require.Equal(t, free, saved.Port)
}

func TestWorkspaceUnusableState(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/dev/null/unusable")
	_, err := PrepareWorkspace("default", DefaultPort, false)
	require.ErrorIs(t, err, ErrWorkspaceState)
}
