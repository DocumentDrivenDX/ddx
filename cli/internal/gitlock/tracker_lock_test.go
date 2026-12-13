package gitlock

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/lockmetrics"
	"github.com/DocumentDrivenDX/ddx/internal/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// initTrackerRepo creates a temp git repo with an initial commit and a
// .ddx/beads.jsonl file already committed. Returns the project root.
func initTrackerRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()

	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		cmd.Env = scrubbedGitEnvInteg()
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}

	run("init", "-b", "main")
	run("config", "user.email", "test@ddx.test")
	run("config", "user.name", "DDx Test")

	require.NoError(t, os.WriteFile(filepath.Join(root, "seed.txt"), []byte("seed\n"), 0o644))
	run("add", "seed.txt")
	run("commit", "-m", "chore: initial seed")

	ddxDir := testutils.MakeInitializedDDxRoot(t, root)
	require.NoError(t, os.WriteFile(filepath.Join(ddxDir, "beads.jsonl"), []byte(""), 0o644))
	run("add", ".ddx/beads.jsonl", ".ddx/config.yaml")
	run("commit", "-m", "chore: seed tracker")

	return root
}

// TestTrackerLock_SharedAcrossLinkedWorktrees ensures the main-git lock uses a
// shared DDx workspace for linked worktrees, not the caller's checkout-local
// .ddx directory. Without this, two worktrees for the same repository can both
// enter the landing/tracker critical section and interleave ref updates.
func TestTrackerLock_SharedAcrossLinkedWorktrees(t *testing.T) {
	root := initTrackerRepo(t)
	linked := filepath.Join(t.TempDir(), "linked")
	runGitInteg(t, root, "worktree", "add", "--detach", linked)
	t.Cleanup(func() { runGitInteg(t, root, "worktree", "remove", "--force", linked) })

	require.Equal(t, trackerLockPath(root), trackerLockPath(linked), "linked worktrees must share the same main-git lock")

	acquired := make(chan string, 2)
	release := make(chan struct{})
	done := make(chan error, 2)

	go func() {
		done <- WithMainGitLock(root, "test", func() error {
			acquired <- "root"
			<-release
			return nil
		})
	}()

	select {
	case who := <-acquired:
		require.Equal(t, "root", who)
	case <-time.After(2 * time.Second):
		t.Fatal("primary worktree did not acquire the tracker lock")
	}

	go func() {
		done <- WithMainGitLock(linked, "test", func() error {
			acquired <- "linked"
			return nil
		})
	}()

	select {
	case who := <-acquired:
		t.Fatalf("linked worktree acquired the tracker lock while the primary holder was still active: %s", who)
	case <-time.After(200 * time.Millisecond):
		// Expected: the second caller is blocked on the shared lock.
	}

	close(release)

	select {
	case who := <-acquired:
		require.Equal(t, "linked", who)
	case <-time.After(2 * time.Second):
		t.Fatal("linked worktree did not acquire the tracker lock after release")
	}

	for i := 0; i < 2; i++ {
		require.NoError(t, <-done)
	}
}

// TestTrackerLock_RecordsRetryCount asserts that TrackerLockMetricsSink
// captures a non-zero retry count under simulated lock contention.
func TestTrackerLock_RecordsRetryCount(t *testing.T) {
	root := initTrackerRepo(t)

	var mu sync.Mutex
	var captured []TrackerLockSample
	prev := SetTrackerLockMetricsSink(func(s TrackerLockSample) {
		mu.Lock()
		captured = append(captured, s)
		mu.Unlock()
	})
	defer func() { SetTrackerLockMetricsSink(prev) }()

	// Pre-acquire the lock with the current PID so breakStaleTrackerLock
	// cannot reclaim it.
	lockDir := trackerLockPath(root)
	require.NoError(t, os.MkdirAll(lockDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "pid"),
		[]byte(fmt.Sprintf("%d", os.Getpid())), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "acquired_at"),
		[]byte(time.Now().UTC().Format(time.RFC3339)), 0o644))

	// Deterministic contention: release the held lock from the retry
	// loop's contended-attempt hook on the first failed Mkdir. This
	// guarantees Retries >= 1 regardless of scheduler load (a previous
	// time.Sleep(30ms) based release was flaky under parallel-package
	// load when the releaser goroutine ran before withTrackerLockPolicy
	// even reached its Mkdir call).
	var releaseOnce sync.Once
	prevHook := trackerLockContendedAttemptHook
	trackerLockContendedAttemptHook = func(int) {
		releaseOnce.Do(func() {
			_ = os.RemoveAll(lockDir)
		})
	}
	defer func() { trackerLockContendedAttemptHook = prevHook }()

	policy := LockRetryPolicy{
		InitialBackoff: 5 * time.Millisecond,
		MaxBackoff:     10 * time.Millisecond,
		Multiplier:     2.0,
		MaxRetries:     200,
		MaxElapsed:     5 * time.Second,
	}
	err := withTrackerLockPolicy(root, "test", policy, func() error { return nil })
	require.NoError(t, err)

	mu.Lock()
	got := append([]TrackerLockSample(nil), captured...)
	mu.Unlock()

	if len(got) == 0 {
		t.Fatal("TrackerLockMetricsSink was not called")
	}
	if got[0].Retries == 0 {
		t.Fatalf("expected Retries > 0 for contended lock, got %d", got[0].Retries)
	}
	if got[0].Wait < 5*time.Millisecond {
		t.Fatalf("expected Wait >= 5ms, got %v", got[0].Wait)
	}
	if got[0].LockDir != lockDir {
		t.Fatalf("LockDir = %q, want %q", got[0].LockDir, lockDir)
	}
}

// TestTrackerLock_SectionField asserts that withMainGitLock with a given section
// string propagates that section into TrackerLockSample.Section.
func TestTrackerLock_SectionField(t *testing.T) {
	root := initTrackerRepo(t)

	var got TrackerLockSample
	prev := SetTrackerLockMetricsSink(func(s TrackerLockSample) { got = s })
	defer func() { SetTrackerLockMetricsSink(prev) }()

	err := WithMainGitLock(root, "durable_audit", func() error { return nil })
	require.NoError(t, err)
	require.Equal(t, "durable_audit", got.Section)
}

// TestTrackerLock_HoldPastCapForceReleasesAndRecordsViolation asserts that a
// tracker hold exceeding the configured cap force-releases the lock and writes
// lock-violation.json for the attempt.
func TestTrackerLock_HoldPastCapForceReleasesAndRecordsViolation(t *testing.T) {
	root := initTrackerRepo(t)
	evidenceDir := filepath.Join(t.TempDir(), "evidence")

	t.Setenv("DDX_LOCK_CAP_TRACKER_MS", "25")
	lockmetrics.SetCapEnforcement(root, evidenceDir)
	t.Cleanup(func() { lockmetrics.SetCapEnforcement("", "") })

	policy := LockRetryPolicy{
		InitialBackoff: 5 * time.Millisecond,
		MaxBackoff:     10 * time.Millisecond,
		Multiplier:     2.0,
		MaxRetries:     100,
		MaxElapsed:     2 * time.Second,
	}

	entered := make(chan struct{})
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- withTrackerLockPolicy(root, "hold_cap", policy, func() error {
			close(entered)
			time.Sleep(150 * time.Millisecond)
			return nil
		})
	}()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first tracker hold never entered the critical section")
	}

	secondAcquired := make(chan struct{})
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- withTrackerLockPolicy(root, "followup", policy, func() error {
			close(secondAcquired)
			return nil
		})
	}()

	select {
	case <-secondAcquired:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("second tracker acquisition never succeeded after the cap fired")
	}

	require.NoError(t, <-firstDone)
	require.NoError(t, <-secondDone)

	data, err := os.ReadFile(filepath.Join(evidenceDir, "lock-violation.json"))
	require.NoError(t, err, "lock-violation.json must be written when the cap is exceeded")

	var v lockmetrics.Violation
	require.NoError(t, json.Unmarshal(data, &v))
	require.Equal(t, "tracker.lock", v.LockName)
	require.Equal(t, int64(25), v.CapMS)
	require.GreaterOrEqual(t, v.ActualHoldMS, int64(25))
	require.Equal(t, os.Getpid(), v.HolderPID)
	require.NotEmpty(t, v.Stack)

	_, statErr := os.Stat(trackerLockPath(root))
	assert.True(t, os.IsNotExist(statErr), "tracker lock dir must be removed after force release")
}

// TestTrackerLock_SinkWorkerInstall asserts that the worker-style sink
// (the same closure installed by ExecuteBeadWorker.Run) emits both a
// loop.tracker_lock event and a plain log line with all four fields
// (section, wait, hold, retries) on each acquire/release cycle.
func TestTrackerLock_SinkWorkerInstall(t *testing.T) {
	root := initTrackerRepo(t)

	type emittedEvent struct {
		kind string
		data map[string]any
	}
	var events []emittedEvent
	var evMu sync.Mutex
	fakeEmit := func(kind string, data map[string]any) {
		evMu.Lock()
		events = append(events, emittedEvent{kind: kind, data: data})
		evMu.Unlock()
	}

	var logBuf strings.Builder

	prev := SetTrackerLockMetricsSink(func(s TrackerLockSample) {
		fakeEmit("loop.tracker_lock", map[string]any{
			"section": s.Section,
			"wait_ms": s.Wait.Milliseconds(),
			"hold_ms": s.Hold.Milliseconds(),
			"retries": s.Retries,
		})
		_, _ = fmt.Fprintf(&logBuf, "tracker_lock section=%s wait=%s hold=%s retries=%d\n",
			s.Section, s.Wait.Round(time.Millisecond), s.Hold.Round(time.Millisecond), s.Retries)
	})
	defer func() { SetTrackerLockMetricsSink(prev) }()

	err := WithMainGitLock(root, "durable_audit", func() error { return nil })
	require.NoError(t, err)

	evMu.Lock()
	got := append([]emittedEvent(nil), events...)
	evMu.Unlock()

	require.Len(t, got, 1, "expected exactly one loop.tracker_lock event")
	require.Equal(t, "loop.tracker_lock", got[0].kind)
	require.Equal(t, "durable_audit", got[0].data["section"])
	require.Contains(t, got[0].data, "wait_ms")
	require.Contains(t, got[0].data, "hold_ms")
	require.Contains(t, got[0].data, "retries")

	logOutput := logBuf.String()
	require.Contains(t, logOutput, "tracker_lock")
	require.Contains(t, logOutput, "section=durable_audit")
	require.Contains(t, logOutput, "wait=")
	require.Contains(t, logOutput, "hold=")
	require.Contains(t, logOutput, "retries=")
}

func scrubbedGitEnvInteg() []string {
	var env []string
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") {
			env = append(env, entry)
		}
	}
	return append(env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
}
func runGitInteg(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = scrubbedGitEnvInteg()
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "git %v: %s", args, out)
}

// TestTrackerLock_MalformedRegularFileLockRecovery verifies that a stale
// regular file at the lock path (as opposed to the expected directory) is
// removed with single-path removal and that the lock then succeeds.
func TestTrackerLock_MalformedRegularFileLockRecovery(t *testing.T) {
	root := initTrackerRepo(t)

	lockPath := trackerLockPath(root)
	require.NoError(t, os.WriteFile(lockPath, []byte("stale"), 0o644))
	// Back-date the mtime so it exceeds trackerLockStaleAge.
	staleTime := time.Now().Add(-2 * trackerLockStaleAge)
	require.NoError(t, os.Chtimes(lockPath, staleTime, staleTime))

	if err := WithMainGitLock(root, "test", func() error { return nil }); err != nil {
		t.Fatalf("the lock failed to recover from malformed stale regular file: %v", err)
	}

	// Lock path must be gone after recovery (removed, then replaced by a dir, then dir removed).
	if _, err := os.Lstat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("lock path was not cleaned up after stale regular-file recovery: lstat err = %v", err)
	}
}

// TestTrackerLock_MalformedFreshRegularFileFailsFast verifies that a fresh
// regular file at the lock path causes fail-fast (< 100ms) without consuming
// the retry budget and that the file is left in place.
func TestTrackerLock_MalformedFreshRegularFileFailsFast(t *testing.T) {
	root := initTrackerRepo(t)

	lockPath := trackerLockPath(root)
	require.NoError(t, os.WriteFile(lockPath, []byte("fresh"), 0o644))

	policy := LockRetryPolicy{
		InitialBackoff: 500 * time.Millisecond,
		MaxBackoff:     1 * time.Second,
		Multiplier:     2.0,
		MaxRetries:     100,
		MaxElapsed:     60 * time.Second,
	}

	start := time.Now()
	err := withTrackerLockPolicy(root, "test", policy, func() error { return nil })
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("expected malformed-lock error, got nil")
	}
	if elapsed >= 100*time.Millisecond {
		t.Fatalf("expected fail-fast (< 100ms), took %v; err = %v", elapsed, err)
	}
	if !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("expected malformed-lock diagnostic, got: %v", err)
	}

	// Fresh file must remain in place.
	info, statErr := os.Lstat(lockPath)
	if statErr != nil {
		t.Fatalf("fresh regular file was unexpectedly removed: %v", statErr)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("lock path is no longer a regular file: mode = %v", info.Mode())
	}
}

// TestTrackerLock_MalformedSymlinkLockFailsFast verifies that a symlink at
// the lock path causes fail-fast without removing the symlink or its target.
// Skipped on platforms that do not support symlink creation.
func TestTrackerLock_MalformedSymlinkLockFailsFast(t *testing.T) {
	root := initTrackerRepo(t)
	lockPath := trackerLockPath(root)

	targetPath := lockPath + ".target"
	require.NoError(t, os.WriteFile(targetPath, []byte("target"), 0o644))
	if err := os.Symlink(targetPath, lockPath); err != nil {
		t.Skipf("symlink creation unsupported on this platform: %v", err)
	}

	policy := LockRetryPolicy{
		InitialBackoff: 500 * time.Millisecond,
		MaxBackoff:     1 * time.Second,
		Multiplier:     2.0,
		MaxRetries:     100,
		MaxElapsed:     60 * time.Second,
	}

	start := time.Now()
	err := withTrackerLockPolicy(root, "test", policy, func() error { return nil })
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("expected malformed-lock error for symlink, got nil")
	}
	if elapsed >= 100*time.Millisecond {
		t.Fatalf("expected fail-fast (< 100ms), took %v; err = %v", elapsed, err)
	}
	if !strings.Contains(err.Error(), "malformed") {
		t.Fatalf("expected malformed-lock diagnostic, got: %v", err)
	}

	// Symlink must remain in place.
	if _, err := os.Lstat(lockPath); err != nil {
		t.Fatalf("symlink was removed: %v", err)
	}
	// Symlink target must remain in place.
	if _, err := os.Stat(targetPath); err != nil {
		t.Fatalf("symlink target was removed: %v", err)
	}
}

// TestTrackerLock_MissingOwnerDoesNotReportUnknown verifies that a real lock
// directory without a pid sidecar reports "owner pid: missing" (not "unknown")
// in the timeout diagnostic.
func TestTrackerLock_MissingOwnerDoesNotReportUnknown(t *testing.T) {
	root := initTrackerRepo(t)

	lockDir := trackerLockPath(root)
	require.NoError(t, os.MkdirAll(lockDir, 0o755))
	// Write a fresh acquired_at so age-based stale detection does not fire.
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "acquired_at"),
		[]byte(time.Now().UTC().Format(time.RFC3339)), 0o644))
	// Deliberately omit the pid sidecar.
	defer os.RemoveAll(lockDir)

	policy := LockRetryPolicy{
		InitialBackoff: 1 * time.Millisecond,
		MaxBackoff:     1 * time.Millisecond,
		Multiplier:     1.0,
		MaxRetries:     1,
	}

	err := withTrackerLockPolicy(root, "test", policy, func() error { return nil })
	if err == nil {
		t.Fatalf("expected lock timeout error, got nil")
	}
	if strings.Contains(err.Error(), "owner pid: unknown") {
		t.Fatalf("diagnostic must not say 'owner pid: unknown', got: %v", err)
	}
	if !strings.Contains(err.Error(), "owner pid: missing") {
		t.Fatalf("diagnostic must say 'owner pid: missing', got: %v", err)
	}
}

// TestTrackerLock_StaleLockRecovery verifies that a stale lock left behind
// by a crashed prior process (acquired_at older than trackerLockStaleAge,
// pid pointing at a non-existent process) is forcibly broken so a later
// lock acquisition can proceed.
func TestTrackerLock_StaleLockRecovery(t *testing.T) {
	root := initTrackerRepo(t)

	// Simulate a crash: create the lock dir manually with an old timestamp
	// and a pid that does not exist.
	lockDir := trackerLockPath(root)
	require.NoError(t, os.MkdirAll(lockDir, 0o755))
	// PID 0 is reserved and signal(0) returns ESRCH on POSIX; on Windows
	// the age-based fallback handles it.
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "pid"), []byte("0"), 0o644))
	old := time.Now().Add(-2 * trackerLockStaleAge).UTC().Format(time.RFC3339)
	require.NoError(t, os.WriteFile(filepath.Join(lockDir, "acquired_at"), []byte(old), 0o644))

	// Acquiring the tracker lock must break the stale lock.
	if err := WithMainGitLock(root, "test", func() error { return nil }); err != nil {
		t.Fatalf("the lock failed to recover from stale lock: %v", err)
	}

	// Lock dir must be cleaned up.
	if _, err := os.Stat(lockDir); !os.IsNotExist(err) {
		t.Fatalf("tracker lock dir not cleaned up after stale recovery: stat err = %v", err)
	}
}

// TestTrackerLock_RetryBackoffPolicy verifies the retry/backoff curve
// owned by this bead (ddx-da11a34a AC#4): exponential growth, capped at
// MaxBackoff, bounded by MaxRetries, and surfacing a timeout error
// (consumed upstream as lock_contention by triage, never a persisted
// status change per TD-031 §8.5).
func TestTrackerLock_RetryBackoffPolicy(t *testing.T) {
	t.Run("step curve grows exponentially then caps", func(t *testing.T) {
		p := LockRetryPolicy{
			InitialBackoff: 10 * time.Millisecond,
			MaxBackoff:     80 * time.Millisecond,
			Multiplier:     2.0,
			MaxRetries:     10,
		}
		// n=0: 10ms, n=1: 20ms, n=2: 40ms, n=3: 80ms (cap), n=4..: 80ms.
		want := []time.Duration{
			10 * time.Millisecond,
			20 * time.Millisecond,
			40 * time.Millisecond,
			80 * time.Millisecond,
			80 * time.Millisecond,
			80 * time.Millisecond,
		}
		for i, w := range want {
			got := p.step(i)
			if got != w {
				t.Fatalf("step(%d) = %v, want %v", i, got, w)
			}
		}
	})

	t.Run("default policy has at least 3 backoff steps before exhaustion", func(t *testing.T) {
		// AC#1 (sibling triage child): "at least 3 backoff steps before
		// escalation". The lock-level policy must not exhaust before
		// triage gets a chance to escalate.
		p := DefaultLockRetryPolicy()
		if p.MaxRetries < 3 {
			t.Fatalf("DefaultLockRetryPolicy MaxRetries = %d, want >= 3", p.MaxRetries)
		}
		if p.InitialBackoff <= 0 || p.MaxBackoff <= 0 {
			t.Fatalf("DefaultLockRetryPolicy backoff bounds invalid: %+v", p)
		}
		if p.Multiplier < 1 {
			t.Fatalf("DefaultLockRetryPolicy multiplier < 1: %v", p.Multiplier)
		}
	})

	t.Run("max retries exhaustion returns timeout without crashing", func(t *testing.T) {
		root := initTrackerRepo(t)

		// Pre-acquire the lock under a fake live PID (current process)
		// so breakStaleTrackerLock cannot reclaim it.
		lockDir := trackerLockPath(root)
		require.NoError(t, os.MkdirAll(lockDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "pid"),
			[]byte(fmt.Sprintf("%d", os.Getpid())), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "acquired_at"),
			[]byte(time.Now().UTC().Format(time.RFC3339)), 0o644))
		defer os.RemoveAll(lockDir)

		policy := LockRetryPolicy{
			InitialBackoff: 1 * time.Millisecond,
			MaxBackoff:     2 * time.Millisecond,
			Multiplier:     2.0,
			MaxRetries:     3,
			MaxElapsed:     1 * time.Second,
		}

		called := false
		err := withTrackerLockPolicy(root, "test", policy, func() error {
			called = true
			return nil
		})
		if err == nil {
			t.Fatalf("expected timeout error, got nil")
		}
		if called {
			t.Fatalf("fn must not run when lock acquisition exhausts retries")
		}
		if !strings.Contains(err.Error(), "tracker lock timeout") {
			t.Fatalf("expected tracker lock timeout error, got: %v", err)
		}
	})

	t.Run("retry succeeds when contender releases mid-curve", func(t *testing.T) {
		root := initTrackerRepo(t)

		// Hold the lock for ~50ms then release.
		lockDir := trackerLockPath(root)
		require.NoError(t, os.MkdirAll(lockDir, 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "pid"),
			[]byte(fmt.Sprintf("%d", os.Getpid())), 0o644))
		require.NoError(t, os.WriteFile(filepath.Join(lockDir, "acquired_at"),
			[]byte(time.Now().UTC().Format(time.RFC3339)), 0o644))

		go func() {
			time.Sleep(50 * time.Millisecond)
			_ = os.RemoveAll(lockDir)
		}()

		// Default policy should easily ride out a 50ms hold.
		if err := WithMainGitLock(root, "test", func() error { return nil }); err != nil {
			t.Fatalf("the lock did not retry through transient contention: %v", err)
		}
	})
}
