package agent

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/config"
	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	"github.com/DocumentDrivenDX/ddx/internal/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeAgedScratch(t *testing.T, dir, project string, age time.Duration) {
	t.Helper()
	require.NoError(t, os.MkdirAll(dir, 0o755))
	require.NoError(t, WriteExecutionCleanupMetadata(dir, ExecutionCleanupMetadata{
		ProjectRoot:  project,
		WorktreePath: dir,
	}))
	past := time.Now().Add(-age)
	require.NoError(t, os.Chtimes(dir, past, past))
}

func newInodePressureFixture(t *testing.T) (mgr *ExecutionCleanupManager, gitops *executionCleanupTestGitOps, stale, recent, registered, other string) {
	t.Helper()
	project := t.TempDir()
	testutils.MakeInitializedDDxRoot(t, project)
	tempRoot := filepath.Join(t.TempDir(), "temp-root")
	scratch := filepath.Join(t.TempDir(), "scratch")
	require.NoError(t, os.MkdirAll(tempRoot, 0o755))
	require.NoError(t, os.MkdirAll(scratch, 0o755))

	stale = filepath.Join(scratch, "ddx-home-stale")
	recent = filepath.Join(scratch, "ddx-home-recent")
	registered = filepath.Join(scratch, "ddx-home-registered")
	other = filepath.Join(scratch, "ddx-test-other")
	writeAgedScratch(t, stale, project, 30*time.Minute)
	writeAgedScratch(t, recent, project, 10*time.Second)
	writeAgedScratch(t, registered, project, 30*time.Minute)
	writeAgedScratch(t, other, project, 30*time.Minute)

	gitops = &executionCleanupTestGitOps{}
	mgr = &ExecutionCleanupManager{
		ProjectRoot:           project,
		TempRoot:              tempRoot,
		ScratchRoots:          []string{scratch},
		GitOps:                gitops,
		Now:                   time.Now,
		Probe:                 defaultExecutionCleanupLivenessProbe{},
		attemptProcessScanner: fakeExecutionCleanupAttemptProcessScanner{},
	}
	return mgr, gitops, stale, recent, registered, other
}

func inodePressurePreflight(mgr *ExecutionCleanupManager, stale string, inodesAfterRemoval uint64) *ExecutionResourcePreflight {
	return &ExecutionResourcePreflight{
		ProjectRoot:       mgr.ProjectRoot,
		TempRoot:          mgr.TempRoot,
		EvidenceRoots:     []string{filepath.Join(mgr.ProjectRoot, ddxroot.DirName, "executions")},
		SoftMinFreeBytes:  100,
		SoftMinFreeInodes: 100,
		HardMinFreeBytes:  10,
		HardMinFreeInodes: 10,
		CleanupRunner:     mgr,
		RootProbe: func(path string) (ExecutionResourceRootCheck, error) {
			inodes := uint64(50)
			if _, err := os.Stat(stale); os.IsNotExist(err) {
				inodes = inodesAfterRemoval
			}
			return ExecutionResourceRootCheck{
				Path:       path,
				Writable:   true,
				BytesFree:  1 << 30,
				InodesFree: inodes,
			}, nil
		},
	}
}

func TestPreClaimHighWaterInodeCleanupRunsAggressiveDDXScratchCleanup(t *testing.T) {
	mgr, gitops, stale, recent, registered, _ := newInodePressureFixture(t)
	gitops.worktrees = []string{registered}

	inner, first, _ := newExecuteLoopTestStore(t)
	store := &claimCountingStore{
		Store: inner,
		beforeClaim: func() {
			_, err := os.Stat(stale)
			assert.True(t, os.IsNotExist(err), "pressure cleanup must remove stale DDx scratch before claim")
		},
	}
	checker := inodePressurePreflight(mgr, stale, 500)

	var execCalls int32
	worker := &ExecuteBeadWorker{
		Store: store,
		Executor: ExecuteBeadExecutorFunc(func(_ context.Context, beadID string) (ExecuteBeadReport, error) {
			atomic.AddInt32(&execCalls, 1)
			return ExecuteBeadReport{BeadID: beadID, Status: ExecuteBeadStatusSuccess, SessionID: "sess-inode-pressure", ResultRev: "abc123"}, nil
		}),
	}
	cfgOpts := config.TestLoopConfigOpts{Assignee: "worker"}
	rcfg := config.NewTestConfigForLoop(cfgOpts).Resolve(config.TestLoopOverrides(cfgOpts))

	result, err := worker.Run(context.Background(), rcfg, ExecuteBeadLoopRuntime{
		Once:            true,
		ProjectRoot:     mgr.ProjectRoot,
		ResourceChecker: checker,
		SessionID:       "sess-inode-pressure",
		WorkerID:        "worker-inode-pressure",
	})
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.NoDirExists(t, stale)
	assert.DirExists(t, recent)
	assert.DirExists(t, registered)
	assert.Equal(t, int32(1), atomic.LoadInt32(&store.claimCalls))
	assert.Equal(t, int32(1), atomic.LoadInt32(&execCalls))
	got, err := inner.Get(context.Background(), first.ID)
	require.NoError(t, err)
	assert.Equal(t, "closed", got.Status)
}

func TestHighWaterCleanupUsesShorterPressureAgeButPreservesLiveScratch(t *testing.T) {
	mgr, gitops, stale, recent, registered, other := newInodePressureFixture(t)

	_, err := mgr.Cleanup(context.Background())
	require.NoError(t, err)
	assert.DirExists(t, stale, "ordinary age must keep scratch younger than 6h")
	assert.DirExists(t, recent)
	assert.DirExists(t, registered)
	assert.DirExists(t, other, "non-pressure prefixes keep the ordinary age")

	gitops.worktrees = []string{registered}
	_, err = mgr.CleanupUnderInodePressure(context.Background())
	require.NoError(t, err)
	assert.NoDirExists(t, stale)
	assert.DirExists(t, recent, "scratch younger than the pressure age stays")
	assert.DirExists(t, registered, "registered worktrees stay under inode pressure")
	assert.DirExists(t, other, "pressure age does not apply to other DDx prefixes")
	assert.False(t, mgr.inodePressure)
}

func TestWorkerStopsWhenHighWaterCleanupCannotRestoreHardMinimum(t *testing.T) {
	mgr, _, stale, recent, _, _ := newInodePressureFixture(t)
	inner, first, _ := newExecuteLoopTestStore(t)
	store := &claimCountingStore{Store: inner}

	checker := &ExecutionResourcePreflight{
		ProjectRoot:       mgr.ProjectRoot,
		TempRoot:          mgr.TempRoot,
		EvidenceRoots:     []string{filepath.Join(mgr.ProjectRoot, ddxroot.DirName, "executions")},
		SoftMinFreeBytes:  100,
		SoftMinFreeInodes: 100,
		HardMinFreeBytes:  10,
		HardMinFreeInodes: 10,
		CleanupRunner:     mgr,
		RootProbe: func(path string) (ExecutionResourceRootCheck, error) {
			return ExecutionResourceRootCheck{
				Path:       path,
				Writable:   true,
				BytesFree:  1 << 30,
				InodesFree: 1,
			}, nil
		},
	}

	var execCalls int32
	worker := &ExecuteBeadWorker{
		Store: store,
		Executor: ExecuteBeadExecutorFunc(func(_ context.Context, beadID string) (ExecuteBeadReport, error) {
			atomic.AddInt32(&execCalls, 1)
			t.Fatalf("executor must not run when inode cleanup cannot restore the hard minimum for %s", beadID)
			return ExecuteBeadReport{}, nil
		}),
	}

	var logBuf bytes.Buffer
	var events bytes.Buffer
	cfgOpts := config.TestLoopConfigOpts{Assignee: "worker"}
	rcfg := config.NewTestConfigForLoop(cfgOpts).Resolve(config.TestLoopOverrides(cfgOpts))

	result, err := worker.Run(context.Background(), rcfg, ExecuteBeadLoopRuntime{
		Log:             &logBuf,
		EventSink:       &events,
		Once:            false,
		ProjectRoot:     mgr.ProjectRoot,
		ResourceChecker: checker,
		SessionID:       "sess-inode-hard-stop",
		WorkerID:        "worker-inode-hard-stop",
	})
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.NoDirExists(t, stale, "pressure cleanup still reclaims stale DDx scratch")
	assert.DirExists(t, recent)
	assert.Equal(t, int32(0), atomic.LoadInt32(&store.claimCalls))
	assert.Equal(t, int32(0), atomic.LoadInt32(&execCalls))
	assert.Equal(t, 0, result.Attempts)
	assert.Equal(t, ExecuteBeadStatusResourceExhausted, result.LastFailureStatus)
	require.NotNil(t, result.OperatorAttention)
	assert.Equal(t, ReadinessSystemReasonResourceExhausted, result.OperatorAttention.Reason)
	assert.Contains(t, logBuf.String(), ResourceExhaustedStopMessage)
	assert.Contains(t, events.String(), "loop.operator_attention")
	assert.Contains(t, events.String(), ReadinessSystemReasonResourceExhausted)

	got, err := inner.Get(context.Background(), first.ID)
	require.NoError(t, err)
	assert.Equal(t, "open", got.Status)
	assert.Empty(t, got.Owner)
}
