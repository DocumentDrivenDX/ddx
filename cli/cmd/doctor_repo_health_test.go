package cmd

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	gitpkg "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// initTestRepo creates a git repo at dir with a clean initial commit.
func initTestRepo(t *testing.T, dir string) {
	t.Helper()
	env := gitpkg.CleanEnv()

	run := func(args ...string) {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = env
		out, err := c.CombinedOutput()
		require.NoError(t, err, "git %v: %s", args, string(out))
	}
	run("init")
	run("config", "user.email", "test@example.com")
	run("config", "user.name", "Test")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "README"), []byte("x"), 0o644))
	run("add", "README")
	run("commit", "-m", "init")
}

func TestPreCommitDDXValidateFailsOnCoreWorktreeRedirect(t *testing.T) {
	dir := t.TempDir()
	initTestRepo(t, dir)

	redirect := filepath.Join(t.TempDir(), "redirected-worktree")
	add := exec.Command("git", "worktree", "add", "--detach", redirect, "HEAD")
	add.Dir = dir
	add.Env = gitpkg.CleanEnv()
	require.NoError(t, add.Run())

	set := exec.Command("git", "config", "core.worktree", redirect)
	set.Dir = dir
	set.Env = gitpkg.CleanEnv()
	require.NoError(t, set.Run())

	script, absErr := filepath.Abs(filepath.Join("..", "..", "scripts", "git-config-health.sh"))
	require.NoError(t, absErr)
	cmd := exec.Command("sh", script)
	cmd.Dir = dir
	cmd.Env = append(gitpkg.CleanEnv(), "DDX_GIT_CONFIG_HEALTH_ROOT="+dir)
	out, err := cmd.CombinedOutput()
	require.Error(t, err, "hook guard should fail on redirected core.worktree")
	assert.Contains(t, string(out), "Invalid local git config: core.worktree=")
	assert.Contains(t, string(out), "git config --unset core.worktree")

	lefthook, readErr := os.ReadFile(filepath.Join("..", "..", "lefthook.yml"))
	require.NoError(t, readErr)
	assert.Contains(t, string(lefthook), "git-config-health:")
	assert.Contains(t, string(lefthook), "sh scripts/git-config-health.sh")
}

// TestPreCommitGitConfigHealthFailsOnCoreHooksPath verifies the pre-commit
// guard fails before lefthook can silently continue with stale hook-path config.
func TestPreCommitGitConfigHealthFailsOnCoreHooksPath(t *testing.T) {
	dir := t.TempDir()
	initTestRepo(t, dir)

	set := exec.Command("git", "config", "core.hooksPath", ".git/hooks")
	set.Dir = dir
	set.Env = gitpkg.CleanEnv()
	require.NoError(t, set.Run())

	script, absErr := filepath.Abs(filepath.Join("..", "..", "scripts", "git-config-health.sh"))
	require.NoError(t, absErr)
	cmd := exec.Command("sh", script)
	cmd.Dir = dir
	cmd.Env = append(gitpkg.CleanEnv(), "DDX_GIT_CONFIG_HEALTH_ROOT="+dir)
	out, err := cmd.CombinedOutput()
	require.Error(t, err, "hook guard should fail on local core.hooksPath")
	assert.Contains(t, string(out), "Invalid local git config: core.hooksPath=.git/hooks")
	assert.Contains(t, string(out), "git config --unset-all --local core.hooksPath")
}
