package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/stretchr/testify/require"
)

// TestModeMatrix_AutoCommitRouting proves bead create and update commits land
// in the project repo for in-tree mode and in the XDG state repo for convention mode.
func TestModeMatrix_AutoCommitRouting(t *testing.T) {
	t.Run("InTree", func(t *testing.T) {
		assertAutoCommitRouting(t, true)
	})
	t.Run("Convention", func(t *testing.T) {
		assertAutoCommitRouting(t, false)
	})
}

func assertAutoCommitRouting(t *testing.T, inTree bool) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("DDX_DISABLE_UPDATE_CHECK", "1")

	project := t.TempDir()
	gitCmd(t, project, "init", "-b", "main")
	gitCmd(t, project, "config", "user.email", "matrix@ddx.test")
	gitCmd(t, project, "config", "user.name", "DDx Matrix")
	require.NoError(t, os.WriteFile(filepath.Join(project, "seed.txt"), []byte("seed\n"), 0o644))
	gitCmd(t, project, "add", "seed.txt")
	gitCmd(t, project, "commit", "-m", "chore: seed")
	projectHead := strings.TrimSpace(gitCmd(t, project, "rev-parse", "HEAD"))

	var stateRoot string
	if inTree {
		stateRoot = filepath.Join(project, ddxroot.DirName)
		require.NoError(t, os.MkdirAll(stateRoot, 0o755))
	} else {
		stateRoot = ddxroot.Path(context.Background(), project)
		_, err := os.Stat(filepath.Join(project, ddxroot.DirName))
		require.True(t, os.IsNotExist(err), "convention project must not grow an in-tree .ddx")
		gitCmd(t, stateRoot, "config", "user.email", "matrix@ddx.test")
		gitCmd(t, stateRoot, "config", "user.name", "DDx Matrix")
	}
	require.NoError(t, os.WriteFile(filepath.Join(stateRoot, "config.yaml"), []byte(autoCommitConfig), 0o644))
	stateHead := strings.TrimSpace(gitCmd(t, stateRoot, "rev-parse", "HEAD"))

	out, err := executeCommand(NewCommandFactory(project).NewRootCommand(), "bead", "create", "Matrix create")
	require.NoError(t, err, out)
	id := strings.TrimSpace(out)
	require.NotEmpty(t, id)

	_, err = executeCommand(NewCommandFactory(project).NewRootCommand(), "bead", "update", id, "--notes", "matrix update")
	require.NoError(t, err)

	log := gitCmd(t, stateRoot, "log", "--format=%s")
	require.Contains(t, log, "create")
	require.Contains(t, log, "update")

	if inTree {
		require.NotEqual(t, projectHead, strings.TrimSpace(gitCmd(t, project, "rev-parse", "HEAD")))
		return
	}
	require.Equal(t, projectHead, strings.TrimSpace(gitCmd(t, project, "rev-parse", "HEAD")),
		"convention tracker commits must stay out of the project repo")
	require.NotEqual(t, stateHead, strings.TrimSpace(gitCmd(t, stateRoot, "rev-parse", "HEAD")),
		"convention tracker commits must land in the XDG state repo")
}

func gitCmd(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	return string(out)
}
