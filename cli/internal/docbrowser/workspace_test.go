package docbrowser

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWorkspacePort(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	_, _, err := Workspace("two", DefaultPort, false)
	require.ErrorContains(t, err, "needs --port")
	_, _, err = Workspace("two", DefaultPort, true)
	require.ErrorContains(t, err, "belongs to the default workspace")
	path, port, err := Workspace("two", 49002, true)
	require.NoError(t, err)
	require.Equal(t, 49002, port)
	require.Equal(t, filepath.Join(state, "ddx", "doc-browser", "two", "truss"), path)
	_, port, err = Workspace("two", DefaultPort, false)
	require.NoError(t, err)
	require.Equal(t, 49002, port)
	_, _, err = Workspace("two", 49003, true)
	require.ErrorContains(t, err, "tied to 127.0.0.1:49002")
	_, _, err = Workspace("other", 49002, true)
	require.ErrorContains(t, err, "already reserved")
}
