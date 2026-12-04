package agent

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/bead"
	"github.com/DocumentDrivenDX/ddx/internal/testutils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeLandBuildBase(t *testing.T, dir string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/landbuild\n\ngo 1.22\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "api.go"), []byte("package landbuild\n\nfunc Foo(a int) int { return a }\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "caller.go"), []byte("package landbuild\n\nvar x = Foo(1)\n"), 0o644))
	runGitInteg(t, dir, "add", "go.mod", "api.go", "caller.go")
	runGitInteg(t, dir, "commit", "-m", "feat: compiling package")
	return mustGitRevParse(t, dir, "HEAD")
}

func commitDetachedFile(t *testing.T, dir, branch, name, content, message string) string {
	t.Helper()
	runGitInteg(t, dir, "checkout", "-b", branch)
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644))
	runGitInteg(t, dir, "add", name)
	runGitInteg(t, dir, "commit", "-m", message)
	sha := mustGitRevParse(t, dir, "HEAD")
	runGitInteg(t, dir, "checkout", "main")
	return sha
}

func TestLand_PostMergeBuildFailureRejectsPreserve(t *testing.T) {
	workDir, _, _ := setupBareOrigin(t)
	baseSHA := writeLandBuildBase(t, workDir)
	resultSHA := commitDetachedFile(t, workDir, "worker-broken-merge", "extra.go", "package landbuild\n\nvar z = Foo(1)\n", "feat: call Foo")
	require.NoError(t, os.WriteFile(filepath.Join(workDir, "api.go"), []byte("package landbuild\n\nfunc Foo(a, b int) int { return a + b }\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(workDir, "caller.go"), []byte("package landbuild\n\nvar x = Foo(1, 2)\n"), 0o644))
	runGitInteg(t, workDir, "add", "api.go", "caller.go")
	runGitInteg(t, workDir, "commit", "-m", "feat: widen Foo")
	mainTip := mustGitRevParse(t, workDir, "HEAD")

	const beadID = "ddx-post-merge-build-fail"
	ddxDir := testutils.MakeInitializedDDxRoot(t, workDir)
	store := bead.NewStore(ddxDir)
	require.NoError(t, store.Init(context.Background()))
	require.NoError(t, store.Create(context.Background(), &bead.Bead{ID: beadID, Title: "post-merge build failure", IssueType: "task"}))
	require.NoError(t, store.Claim(beadID, "worker"))
	writeResultJSON(t, workDir, "20261204T000100-buildfail", ExecuteBeadResult{
		BeadID: beadID, AttemptID: "20261204T000100-buildfail", SessionID: "sess-build-fail",
		ExitCode: 0, Outcome: ExecuteBeadOutcomeTaskSucceeded, ResultRev: resultSHA, BaseRev: baseSHA, Status: ExecuteBeadStatusSuccess,
	})

	recovery, err := recoverDanglingSuccess(store, workDir, beadID, "worker", func() time.Time {
		return time.Date(2026, 12, 4, 0, 1, 0, 0, time.UTC)
	}, nil)
	require.NoError(t, err)
	assert.Nil(t, recovery)

	assert.Equal(t, mainTip, mustGitRevParse(t, workDir, "HEAD"), "HEAD must stay off the broken merge tip")
	_, statErr := os.Stat(filepath.Join(workDir, "extra.go"))
	assert.Error(t, statErr, "rejected merge must not leave the worker file on main")

	got, err := store.Get(context.Background(), beadID)
	require.NoError(t, err)
	assert.NotEqual(t, bead.StatusClosed, got.Status)
	events, err := store.Events(beadID)
	require.NoError(t, err)
	rej := beadEventByKind(events, "preserved-result-rejected")
	require.NotNil(t, rej)
	assert.Contains(t, rej.Body, "result_rev="+resultSHA)
	assert.Contains(t, rej.Body, "reason=post_land_build")
}

func TestLand_PostMergeBuildSuccessClosesBead(t *testing.T) {
	workDir, _, _ := setupBareOrigin(t)
	baseSHA := writeLandBuildBase(t, workDir)
	resultSHA := commitDetachedFile(t, workDir, "worker-green-merge", "extra.go", "package landbuild\n\nvar z = 2\n", "feat: add z")
	require.NoError(t, os.WriteFile(filepath.Join(workDir, "notes.txt"), []byte("advanced\n"), 0o644))
	runGitInteg(t, workDir, "add", "notes.txt")
	runGitInteg(t, workDir, "commit", "-m", "chore: advance main")

	const beadID = "ddx-post-merge-build-ok"
	ddxDir := testutils.MakeInitializedDDxRoot(t, workDir)
	store := bead.NewStore(ddxDir)
	require.NoError(t, store.Init(context.Background()))
	require.NoError(t, store.Create(context.Background(), &bead.Bead{ID: beadID, Title: "post-merge build success", IssueType: "task"}))
	require.NoError(t, store.Claim(beadID, "worker"))
	writeResultJSON(t, workDir, "20261204T000200-buildok", ExecuteBeadResult{
		BeadID: beadID, AttemptID: "20261204T000200-buildok", SessionID: "sess-build-ok",
		ExitCode: 0, Outcome: ExecuteBeadOutcomeTaskSucceeded, ResultRev: resultSHA, BaseRev: baseSHA, Status: ExecuteBeadStatusSuccess,
	})

	recovery, err := recoverDanglingSuccess(store, workDir, beadID, "worker", func() time.Time {
		return time.Date(2026, 12, 4, 0, 2, 0, 0, time.UTC)
	}, nil)
	require.NoError(t, err)
	require.NotNil(t, recovery)
	assert.Equal(t, danglingSuccessOutcomeClosed, recovery.Outcome)

	got, err := store.Get(context.Background(), beadID)
	require.NoError(t, err)
	assert.Equal(t, bead.StatusClosed, got.Status)
	sha, _ := got.Extra["closing_commit_sha"].(string)
	assert.NotEmpty(t, sha, "CloseWithEvidence must record the landed commit")
}
