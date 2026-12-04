//go:build linux

package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestProcExecutionCleanupAttemptProcessScanner_FdFallbackAttribution spawns a
// process whose cwd is outside every worktree but which holds an open file
// under a fake execute-bead worktree. inspect must attribute that worktree.
func TestProcExecutionCleanupAttemptProcessScanner_FdFallbackAttribution(t *testing.T) {
	skipRealProcHarnessTestsUnderSandbox(t)

	tempRoot := t.TempDir()
	worktree := filepath.Join(tempRoot, ExecuteBeadWtPrefix+"ddx-fd-20261204T000000-abcdef01")
	require.NoError(t, os.MkdirAll(worktree, 0o755))
	held, err := os.Create(filepath.Join(worktree, "held"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = held.Close() })

	cmd := exec.Command("sleep", "600")
	cmd.Dir = t.TempDir()
	cmd.ExtraFiles = []*os.File{held}
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	scanner := &procExecutionCleanupAttemptProcessScanner{now: time.Now, tempRoot: tempRoot}
	proc, ok := scanner.inspect(cmd.Process.Pid, time.Time{})
	require.True(t, ok, "fd under the worktree must attribute the process")
	assert.Equal(t, worktree, proc.Worktree)
}

// TestProcExecutionCleanupAttemptProcessScanner_NoFallbackWhenNoRootedFd keeps
// a process with neither a worktree cwd nor a worktree fd out of the scan.
func TestProcExecutionCleanupAttemptProcessScanner_NoFallbackWhenNoRootedFd(t *testing.T) {
	skipRealProcHarnessTestsUnderSandbox(t)

	tempRoot := t.TempDir()
	cmd := exec.Command("sleep", "600")
	cmd.Dir = t.TempDir()
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		_ = cmd.Wait()
	})

	scanner := &procExecutionCleanupAttemptProcessScanner{now: time.Now, tempRoot: tempRoot}
	_, ok := scanner.inspect(cmd.Process.Pid, time.Time{})
	assert.False(t, ok, "a process with no worktree cwd or fd stays unclassified")

	procs, err := scanner.Scan(context.Background())
	require.NoError(t, err)
	for _, proc := range procs {
		assert.NotEqual(t, cmd.Process.Pid, proc.PID, "Scan must omit the unrooted process")
	}
}
