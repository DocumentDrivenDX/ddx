// Package testgit confines document-browser Git fixtures to test directories.
package testgit

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// Run runs Git after verifying the fixture owns the repository.
func Run(t *testing.T, repo string, args ...string) string {
	t.Helper()
	require.NoError(t, checkRepo(t, repo))
	out, err := command(t, repo, args...).CombinedOutput()
	require.NoError(t, err, "git %s: %s", strings.Join(args, " "), out)
	return string(out)
}

// Init initializes the fixture directory after checking Git finds no repository.
func Init(t *testing.T, repo string) {
	t.Helper()
	require.NoError(t, checkInit(t, repo))
	out, err := command(t, repo, "init", "--quiet", "--template=").CombinedOutput()
	require.NoError(t, err, "git init: %s", out)
	RequireRepo(t, repo)
}

// RequireRepo verifies the worktree and Git metadata both belong to repo.
func RequireRepo(t *testing.T, repo string) {
	t.Helper()
	require.NoError(t, checkRepo(t, repo))
}

func checkInit(t *testing.T, repo string) error {
	t.Helper()
	out, err := command(t, repo, "rev-parse", "--absolute-git-dir").CombinedOutput()
	if err == nil {
		return fmt.Errorf("%q already resolves to Git repository %q", repo, strings.TrimSpace(string(out)))
	}
	if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 128 &&
		strings.HasPrefix(string(out), "fatal: not a git repository") {
		return nil
	}
	return fmt.Errorf("check Git repository before init in %q: %w: %s", repo, err, out)
}

func checkRepo(t *testing.T, repo string) error {
	t.Helper()
	root, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return err
	}
	out, err := command(t, repo, "rev-parse", "--path-format=absolute",
		"--show-toplevel", "--absolute-git-dir", "--git-common-dir").CombinedOutput()
	if err != nil {
		return fmt.Errorf("resolve Git repository in %q: %w: %s", repo, err, out)
	}
	paths := strings.Split(strings.TrimSuffix(string(out), "\n"), "\n")
	wanted := []string{root, filepath.Join(root, ".git"), filepath.Join(root, ".git")}
	if len(paths) != len(wanted) {
		return fmt.Errorf("unexpected Git repository paths in %q: %q", repo, paths)
	}
	for i, path := range paths {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || resolved != wanted[i] {
			return fmt.Errorf("Git resolved %q outside the fixture repository %q (expected %q)", path, root, wanted[i])
		}
	}
	return nil
}

func command(t *testing.T, repo string, args ...string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", append([]string{"-c", "core.hooksPath=/dev/null"}, args...)...)
	cmd.Dir = repo
	cmd.Env = Env()
	return cmd
}

// Env strips inherited Git settings from fixture subprocesses.
func Env() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			env = append(env, entry)
		}
	}
	return append(env, "LC_ALL=C")
}
