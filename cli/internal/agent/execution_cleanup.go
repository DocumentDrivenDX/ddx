package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/bead"
	"github.com/DocumentDrivenDX/ddx/internal/config"
	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	internalgit "github.com/DocumentDrivenDX/ddx/internal/git"
	"github.com/DocumentDrivenDX/ddx/internal/scratchowner"
)

// ExecutionCleanupMetadataFileName is the filename used to describe ownership
// and liveness for a DDx temp execution directory.
const ExecutionCleanupMetadataFileName = "cleanup.json"

const defaultExecutionCleanupScratchMinAge = 6 * time.Hour

// defaultExecutionCleanupPressureScratchMinAge is the age gate used only
// while a temp root is over the inode high-water mark. It is shorter than
// the ordinary scratch age so stale DDx-owned prefixes can be reclaimed
// before a worker claims work it cannot run. Live and recent scratch still
// has to be older than this gate.
const defaultExecutionCleanupPressureScratchMinAge = 2 * time.Minute

const defaultEvidenceRetainDays = 90

// executionCleanupPressureScratchPrefixes are the only names eligible for
// the shorter inode-pressure age. Other DDx scratch keeps the ordinary age
// even while inodes are scarce.
var executionCleanupPressureScratchPrefixes = []string{
	"ddx-home-",
	"ddx-fixture-bin-",
	"ddx-provider-shim-",
}

var defaultExecutionCleanupScratchPrefixes = []string{
	"ddx-test-",
	"ddx-e2e-",
	"ddx-test-bin-",
	"ddx-test-binary-",
	"ddx-lifecycle-",
	"ddx-agent-support-keepalive",
	"ddx-config-anchor-",
	"ddx-exec-keepalive",
	"ddx-metric-keepalive",
	"ddx-metaprompt-keepalive",
	"ddx-persona-keepalive",
	"ddx-vale-",
	"ddx-gate-wt-",
	"ddx-land-finalize-",
	"ddx-land-wt-",
	"ddx-push-recover-",
	"ddx-conflict-recover-",
	"ddx-home-",
	"ddx-fixture-bin-",
	"ddx-fizeau-testseam-bin-",
	// Provider PATH shims (cli/internal/agent/provider_spawn.go). Orphaned
	// after worker crash when process-lifetime release did not run.
	"ddx-provider-shim-",
}

const executionCleanupUnownedScratchObservationClass = "preserved_unowned_scratch_dir"
const executionCleanupUncertainScratchObservationClass = "preserved_uncertain_scratch_dir"

// ExecutionCleanupLiveness records the refreshable liveness signal attached to
// a temp execution directory.
type ExecutionCleanupLiveness struct {
	PID          int       `json:"pid,omitempty"`
	SessionID    string    `json:"session_id,omitempty"`
	RefreshedAt  time.Time `json:"refreshed_at,omitempty"`
	ExpiresAt    time.Time `json:"expires_at,omitempty"`
	LastChecked  time.Time `json:"last_checked,omitempty"`
	HeartbeatSeq int       `json:"heartbeat_seq,omitempty"`
}

// ExecutionCleanupMetadata records the ownership metadata for one DDx temp
// execution directory.
type ExecutionCleanupMetadata struct {
	ProjectRoot  string `json:"project_root,omitempty"`
	BeadID       string `json:"bead_id,omitempty"`
	AttemptID    string `json:"attempt_id,omitempty"`
	WorktreePath string `json:"worktree_path,omitempty"`
	Registered   bool   `json:"registered,omitempty"`
	Preserved    bool   `json:"preserved,omitempty"`
	// ActiveCandidateCycle is set by AttemptCycleCoordinator while it holds the
	// worktree open for candidate evaluation (checks, review, repair). The
	// cleanup manager preserves any worktree with this flag set so it is never
	// deleted mid-cycle before the coordinator reaches terminal disposition.
	ActiveCandidateCycle bool `json:"active_candidate_cycle,omitempty"`
	// Candidate-cycle metadata lets crash recovery distinguish a stale
	// unpinned worktree from one that still has a project-root candidate ref
	// worth preserving for operator inspection.
	CandidateCyclePhase string                    `json:"candidate_cycle_phase,omitempty"`
	CandidateRef        string                    `json:"candidate_ref,omitempty"`
	CandidateRev        string                    `json:"candidate_rev,omitempty"`
	CycleIndex          int                       `json:"cycle_index,omitempty"`
	ReviewActive        bool                      `json:"review_active,omitempty"`
	RepairActive        bool                      `json:"repair_active,omitempty"`
	CreatedAt           time.Time                 `json:"created_at,omitempty"`
	Liveness            *ExecutionCleanupLiveness `json:"liveness,omitempty"`
}

// ExecutionCleanupObservation is a structured note emitted by the cleanup
// manager when it preserves or removes a resource.
type ExecutionCleanupObservation struct {
	Path    string `json:"path"`
	Class   string `json:"class"`
	Message string `json:"message"`
	Bytes   int64  `json:"bytes,omitempty"`
	Inodes  int64  `json:"inodes,omitempty"`
}

// ExecutionCleanupProcessFact captures one process observed during the
// execution cleanup census.
type ExecutionCleanupProcessFact struct {
	PID       int       `json:"pid"`
	PPID      int       `json:"ppid,omitempty"`
	PGID      int       `json:"pgid,omitempty"`
	Command   string    `json:"command,omitempty"`
	Cwd       string    `json:"cwd,omitempty"`
	Worktree  string    `json:"worktree,omitempty"`
	StartedAt time.Time `json:"started_at,omitempty"`
}

// ExecutionCleanupProcessFinding records one stale or unavailable process
// group observed while scanning for leaked attempt descendants.
type ExecutionCleanupProcessFinding struct {
	PID         int                           `json:"pid,omitempty"`
	PPID        int                           `json:"ppid,omitempty"`
	PGID        int                           `json:"pgid,omitempty"`
	BeadID      string                        `json:"bead_id,omitempty"`
	AttemptID   string                        `json:"attempt_id,omitempty"`
	Command     string                        `json:"command,omitempty"`
	Cwd         string                        `json:"cwd,omitempty"`
	Worktree    string                        `json:"worktree,omitempty"`
	StartedAt   time.Time                     `json:"started_at,omitempty"`
	StaleReason string                        `json:"stale_reason,omitempty"`
	WouldKill   bool                          `json:"would_kill,omitempty"`
	Terminated  bool                          `json:"terminated,omitempty"`
	Members     []ExecutionCleanupProcessFact `json:"members,omitempty"`
}

// ExecutionCleanupWarning records a non-blocking issue encountered while the
// manager was scanning or reclaiming execution resources.
type ExecutionCleanupWarning struct {
	Path    string `json:"path,omitempty"`
	Class   string `json:"class"`
	Message string `json:"message"`
}

// ExecutionCleanupIssue records a blocking failure for a path the cleanup
// manager tried to reclaim.
type ExecutionCleanupIssue struct {
	Path     string `json:"path"`
	Class    string `json:"class"`
	Message  string `json:"message"`
	Blocking bool   `json:"blocking"`
}

// ExecutionCleanupSummary is the structured result of one cleanup pass.
type ExecutionCleanupSummary struct {
	ProjectRoot string `json:"project_root"`
	TempRoot    string `json:"temp_root"`

	ScannedTempDirs      int `json:"scanned_temp_dirs"`
	ScannedEvidenceDirs  int `json:"scanned_evidence_dirs"`
	CompleteEvidenceDirs int `json:"complete_evidence_dirs"`
	ScannedScratchDirs   int `json:"scanned_scratch_dirs"`

	RemovedUnregisteredTempDirs  int64 `json:"removed_unregistered_temp_dirs"`
	RemovedRegisteredWorktrees   int64 `json:"removed_registered_worktrees"`
	RemovedRunStateFiles         int64 `json:"removed_run_state_files"`
	RemovedScratchDirs           int64 `json:"removed_scratch_dirs"`
	PreservedActiveScratchDirs   int64 `json:"preserved_active_scratch_dirs"`
	PrunedCandidateRefs          int64 `json:"pruned_candidate_refs"`
	RemovedEvidenceDirs          int64 `json:"removed_evidence_dirs"`
	RemovedAgentLogs             int64 `json:"removed_agent_logs"`
	RemovedWorkerDirs            int64 `json:"removed_worker_dirs"`
	RemovedClaimLivenessTmpFiles int64 `json:"removed_claim_liveness_tmp_files"`

	BytesReclaimed               int64 `json:"bytes_reclaimed"`
	InodesReclaimed              int64 `json:"inodes_reclaimed"`
	ScratchBytesReclaimed        int64 `json:"scratch_bytes_reclaimed"`
	ScratchInodesReclaimed       int64 `json:"scratch_inodes_reclaimed"`
	ClaimLivenessBytesReclaimed  int64 `json:"claim_liveness_bytes_reclaimed"`
	ClaimLivenessInodesReclaimed int64 `json:"claim_liveness_inodes_reclaimed"`

	Warnings        []ExecutionCleanupWarning        `json:"warnings,omitempty"`
	Issues          []ExecutionCleanupIssue          `json:"issues,omitempty"`
	Observations    []ExecutionCleanupObservation    `json:"observations,omitempty"`
	ProcessFindings []ExecutionCleanupProcessFinding `json:"process_findings,omitempty"`
}

// ExecutionCleanupLivenessProbe decides whether a cleanup candidate should be
// preserved because it is still live.
type ExecutionCleanupLivenessProbe interface {
	IsLive(meta ExecutionCleanupMetadata, runState *RunState, now time.Time) (bool, string)
}

// defaultExecutionCleanupLivenessProbe preserves preserved metadata, a temp
// execution directory referenced by a *live* run-state (alive PID and/or
// unexpired heartbeat), or a candidate with an unexpired liveness marker.
//
// Matching a run-state file alone is NOT enough: crashed workers leave
// per-attempt run-state JSON behind with dead PIDs and expired heartbeats.
// Treating those as live created a deadlock where worktrees were preserved
// because the run-state existed and run-state was preserved because the
// worktree still existed. Tests can override the probe to model more specific
// host behavior.
type defaultExecutionCleanupLivenessProbe struct{}

func (defaultExecutionCleanupLivenessProbe) IsLive(meta ExecutionCleanupMetadata, runState *RunState, now time.Time) (bool, string) {
	if meta.Preserved {
		return true, "preserved metadata"
	}
	// Explicit operator/preserve flags still win. Active-cycle and candidate-ref
	// recovery only hold the worktree while a process/liveness marker is still
	// live; durable recovery is via the candidate git ref, not abandoned trees.
	if meta.ActiveCandidateCycle {
		if livenessMarkerAlive(meta.Liveness, now) || runStateIndicatesLive(runState, now) {
			return true, candidateCycleRecoveryReason(meta, "active candidate cycle")
		}
	}
	if strings.TrimSpace(meta.CandidateRef) != "" {
		if livenessMarkerAlive(meta.Liveness, now) || runStateIndicatesLive(runState, now) {
			return true, candidateCycleRecoveryReason(meta, "candidate ref recovery")
		}
	}
	if runState != nil && runStateIndicatesLive(runState, now) {
		if strings.TrimSpace(runState.CandidateCyclePhase) != "" {
			return true, candidateCycleRecoveryReason(candidateCycleMetadataFromRunState(*runState), "active candidate cycle")
		}
		if meta.WorktreePath != "" && runState.WorktreePath != "" &&
			filepath.Clean(runState.WorktreePath) == filepath.Clean(meta.WorktreePath) {
			return true, "matched live run-state"
		}
		if meta.AttemptID != "" && runState.AttemptID == meta.AttemptID {
			return true, "matched live run-state"
		}
	}
	if reason, ok := livenessMarkerReason(meta.Liveness, now); ok {
		return true, reason
	}
	return false, "stale liveness"
}

// runStateIndicatesLive reports whether a run-state record still represents a
// running attempt. Dead PIDs with expired/missing heartbeats are not live even
// when the JSON file remains on disk after a worker crash.
func runStateIndicatesLive(state *RunState, now time.Time) bool {
	if state == nil {
		return false
	}
	if state.PID > 0 && trackerProcessAlive(state.PID) {
		return true
	}
	if !state.ExpiresAt.IsZero() && now.Before(state.ExpiresAt) {
		return true
	}
	if !state.RefreshedAt.IsZero() && now.Sub(state.RefreshedAt) <= RunStateLivenessTTL {
		return true
	}
	return false
}

func livenessMarkerAlive(liveness *ExecutionCleanupLiveness, now time.Time) bool {
	_, ok := livenessMarkerReason(liveness, now)
	return ok
}

func livenessMarkerReason(liveness *ExecutionCleanupLiveness, now time.Time) (string, bool) {
	if liveness == nil {
		return "", false
	}
	if liveness.PID > 0 && trackerProcessAlive(liveness.PID) {
		return "live pid", true
	}
	if !liveness.ExpiresAt.IsZero() && now.Before(liveness.ExpiresAt) {
		return "unexpired liveness", true
	}
	if !liveness.RefreshedAt.IsZero() && now.Sub(liveness.RefreshedAt) <= 2*time.Minute {
		return "fresh liveness", true
	}
	return "", false
}

// DefaultExecutionCleanupLiveness applies the same conservative liveness rules
// as the default cleanup probe. Callers that need to layer extra policy on top
// of the stock DDx rules can use this helper as the first check in a custom
// probe.
func DefaultExecutionCleanupLiveness(meta ExecutionCleanupMetadata, runState *RunState, now time.Time) (bool, string) {
	return defaultExecutionCleanupLivenessProbe{}.IsLive(meta, runState, now)
}

// ExecutionCleanupManager owns conservative reclamation of DDx temp execution
// resources for one project.
type ExecutionCleanupManager struct {
	ProjectRoot     string
	TempRoot        string
	ScratchRoots    []string
	ScratchPrefixes []string
	ScratchMinAge   time.Duration
	// PressureScratchMinAge overrides the inode-pressure age gate. Zero
	// uses defaultExecutionCleanupPressureScratchMinAge.
	PressureScratchMinAge time.Duration
	// inodePressure is set for the duration of CleanupUnderInodePressure.
	inodePressure         bool
	GitOps                GitOps
	DryRun                bool
	Now                   func() time.Time
	Probe                 ExecutionCleanupLivenessProbe
	attemptProcessScanner executionCleanupAttemptProcessScanner
	attemptProcessKiller  executionCleanupAttemptProcessKiller
	// RetainDays controls how many days of evidence dirs under
	// .ddx/executions/ to retain. 0 disables the prune; default is 90.
	RetainDays int
}

// NewExecutionCleanupManager constructs a cleanup manager with the default
// DDx temp worktree root and the default liveness probe.
func NewExecutionCleanupManager(projectRoot string, gitOps GitOps) *ExecutionCleanupManager {
	return &ExecutionCleanupManager{
		ProjectRoot:           projectRoot,
		TempRoot:              executionCleanupTempRoot(projectRoot),
		RetainDays:            executionCleanupRetainDays(projectRoot),
		GitOps:                gitOps,
		Now:                   time.Now,
		Probe:                 defaultExecutionCleanupLivenessProbe{},
		attemptProcessScanner: newExecutionCleanupAttemptProcessScanner(),
		attemptProcessKiller:  newExecutionCleanupAttemptProcessKiller(),
	}
}

// executionCleanupRetainDays returns the configured retain_days for evidence
// dirs, defaulting to defaultEvidenceRetainDays when not set in config.
func executionCleanupRetainDays(projectRoot string) int {
	if projectRoot != "" {
		projectConfig := ddxroot.JoinProject(projectRoot, "config.yaml")
		cfg, err := config.LoadFromFile(projectConfig)
		if err == nil && cfg != nil && cfg.Executions != nil {
			return cfg.Executions.ResolveRetainDays()
		}
	}
	return defaultEvidenceRetainDays
}

// CleanupUnderInodePressure runs Cleanup with the shorter age gate for
// inode-pressure scratch prefixes. Registered worktrees and scratch younger
// than that gate are preserved. The flag is cleared before return so a later
// ordinary Cleanup keeps the normal age.
func (m *ExecutionCleanupManager) CleanupUnderInodePressure(ctx context.Context) (ExecutionCleanupSummary, error) {
	if m == nil {
		return ExecutionCleanupSummary{}, errors.New("execution cleanup: nil manager")
	}
	prev := m.inodePressure
	m.inodePressure = true
	defer func() { m.inodePressure = prev }()
	return m.Cleanup(ctx)
}

// Cleanup scans the configured DDx temp worktree root, consults the project
// run-state file and git worktree registry, and conservatively removes stale
// DDx-owned temp resources.
func (m *ExecutionCleanupManager) Cleanup(ctx context.Context) (ExecutionCleanupSummary, error) {
	summary := ExecutionCleanupSummary{
		ProjectRoot: m.ProjectRoot,
		TempRoot:    m.tempRoot(),
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
	}
	if summary.TempRoot == "" {
		summary.TempRoot = executionCleanupTempRoot(m.ProjectRoot)
	}
	if summary.TempRoot == "" {
		return summary, errors.New("execution cleanup: temp root is empty")
	}
	if m.ProjectRoot == "" {
		return summary, errors.New("execution cleanup: project root is empty")
	}
	now := time.Now
	if m.Now != nil {
		now = m.Now
	}
	probe := m.Probe
	if probe == nil {
		probe = defaultExecutionCleanupLivenessProbe{}
	}

	registered := map[string]struct{}{}
	liveRunStates := map[string]struct{}{}
	if m.GitOps != nil {
		paths, err := m.GitOps.WorktreeList(m.ProjectRoot)
		if err != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    m.ProjectRoot,
				Class:   "git_worktree_list",
				Message: err.Error(),
			})
		} else {
			for _, p := range paths {
				registered[canonicalRegisteredWorktreePath(p)] = struct{}{}
			}
		}
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
	}

	runStates, runStateErr := ReadRunStates(m.ProjectRoot)
	if runStateErr != nil {
		summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
			Path:    runStateDirPath(m.ProjectRoot),
			Class:   "run_state_read",
			Message: runStateErr.Error(),
		})
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
	}

	if err := m.cleanupStaleAttemptProcessGroups(ctx, &summary, runStates, registered, probe, now()); err != nil {
		return summary, err
	}

	entries, err := os.ReadDir(summary.TempRoot)
	if err != nil {
		if os.IsNotExist(err) {
			entries = nil
		} else {
			return summary, fmt.Errorf("execution cleanup: read temp root: %w", err)
		}
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return summary, err
			}
		}
		if !hasAnyPrefix(entry.Name(), executionAttemptDirPrefixes()) {
			continue
		}
		summary.ScannedTempDirs++
		path := filepath.Join(summary.TempRoot, entry.Name())

		meta, metaErr := ReadExecutionCleanupMetadata(path)
		missingMetadata := false
		if metaErr != nil {
			if errors.Is(metaErr, os.ErrNotExist) {
				missingMetadata = true
				meta = ExecutionCleanupMetadata{
					ProjectRoot:  m.ProjectRoot,
					WorktreePath: path,
				}
			} else {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    path,
					Class:   "metadata_read",
					Message: metaErr.Error(),
				})
				continue
			}
		}
		candidateRunStates := runStates
		ownershipMismatch := meta.ProjectRoot != "" && !sameCleanPath(meta.ProjectRoot, m.ProjectRoot)
		if ownershipMismatch {
			candidateRunStates = m.runStatesForMetadata(meta, runStates, &summary)
		}

		matchedRunState := matchingRunStateForMeta(candidateRunStates, meta)
		live, reason := probe.IsLive(meta, matchedRunState, now())
		if live {
			if matchedRunState != nil {
				liveRunStates[runStateLiveKey(*matchedRunState)] = struct{}{}
			}
			class := "preserved_temp_dir"
			if isLiveAttemptPreservation(reason) {
				class = "preserved_live_attempt"
			}
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    path,
				Class:   class,
				Message: reason,
			})
			continue
		}
		// Setup-race grace: cleanup.json is written before WriteRunState during
		// local-clone isolation. Without a matching run-state yet, do not reap
		// young trees — that race deleted live attempt clones (worktree_lost).
		// Proven-dead run-states (matched but not live) skip this grace.
		// Abandoned foreign/test project trees also skip grace: the owning
		// project is gone, so there is no mid-setup race to protect, and test
		// suites that share the host exec-wt cache would otherwise pin multi-
		// GB leftovers for the full grace window on every package-gate run.
		if matchedRunState == nil && !AbandonedForeignProjectRoot(meta.ProjectRoot, m.ProjectRoot) {
			const setupGrace = 30 * time.Minute
			if info, statErr := os.Stat(path); statErr == nil && now().Sub(info.ModTime()) < setupGrace {
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    path,
					Class:   "preserved_setup_grace",
					Message: fmt.Sprintf("no matching run-state; age under setup grace %s", setupGrace),
				})
				continue
			}
		}
		if ownershipMismatch {
			if !m.canReclaimForeignTestOwnedPath(meta.ProjectRoot, path) {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    path,
					Class:   "ownership_mismatch",
					Message: fmt.Sprintf("metadata project_root=%s does not match manager project_root=%s", meta.ProjectRoot, m.ProjectRoot),
				})
				continue
			}
			if m.isRegisteredWorktree(meta.ProjectRoot, path, &summary) {
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    path,
					Class:   "preserved_foreign_registered_worktree",
					Message: "foreign project worktree is still registered",
				})
				continue
			}
		}

		if _, ok := registered[canonicalRegisteredWorktreePath(path)]; ok {
			if missingMetadata {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    path,
					Class:   "registered_missing_metadata",
					Message: "registered DDx worktree has no cleanup metadata; preserving",
				})
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    path,
					Class:   "preserved_registered_missing_metadata",
					Message: "registered worktree without cleanup metadata",
				})
				continue
			}
			if m.GitOps == nil {
				summary.Issues = append(summary.Issues, ExecutionCleanupIssue{
					Path:     path,
					Class:    "registered_worktree",
					Message:  "no git ops available to remove registered worktree",
					Blocking: true,
				})
				continue
			}
			reclaimedBytes, reclaimedInodes, measureErr := measureTreeBounded(ctx, path)
			if measureErr != nil {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    path,
					Class:   "measure_tree",
					Message: measureErr.Error(),
				})
			}
			if !m.DryRun {
				if err := m.GitOps.WorktreeRemove(m.ProjectRoot, path); err != nil {
					summary.Issues = append(summary.Issues, ExecutionCleanupIssue{
						Path:     path,
						Class:    "registered_worktree_remove",
						Message:  err.Error(),
						Blocking: true,
					})
					continue
				}
			}
			summary.RemovedRegisteredWorktrees++
			summary.BytesReclaimed += reclaimedBytes
			summary.InodesReclaimed += reclaimedInodes
			class := "removed_registered_worktree"
			if m.DryRun {
				class = "would_remove_registered_worktree"
			}
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    path,
				Class:   class,
				Message: reason,
				Bytes:   reclaimedBytes,
				Inodes:  reclaimedInodes,
			})
			continue
		}

		reclaimedBytes, reclaimedInodes, measureErr := measureTreeBounded(ctx, path)
		if measureErr != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    path,
				Class:   "measure_tree",
				Message: measureErr.Error(),
			})
		}
		if !m.DryRun {
			if err := os.RemoveAll(path); err != nil {
				summary.Issues = append(summary.Issues, ExecutionCleanupIssue{
					Path:     path,
					Class:    "unregistered_temp_dir_remove",
					Message:  err.Error(),
					Blocking: false,
				})
				continue
			}
		}
		summary.RemovedUnregisteredTempDirs++
		summary.BytesReclaimed += reclaimedBytes
		summary.InodesReclaimed += reclaimedInodes
		class := "removed_unregistered_temp_dir"
		if m.DryRun {
			class = "would_remove_unregistered_temp_dir"
		}
		summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
			Path:    path,
			Class:   class,
			Message: reason,
			Bytes:   reclaimedBytes,
			Inodes:  reclaimedInodes,
		})
	}

	if err := m.cleanupScratchRoots(ctx, &summary, runStates, registered, probe, now()); err != nil {
		return summary, err
	}

	// Reclaim registered DDx worktrees that live outside TempRoot/scratch
	// scan roots (e.g. cross-device leftovers after config relocation, or
	// incomplete land-wts only visible via git worktree list).
	m.cleanupRegisteredDDxWorktrees(ctx, &summary, runStates, registered, probe, now())

	if m.GitOps != nil && summary.RemovedRegisteredWorktrees > 0 && !m.DryRun {
		if err := m.GitOps.WorktreePrune(m.ProjectRoot); err != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    m.ProjectRoot,
				Class:   "worktree_prune",
				Message: err.Error(),
			})
		}
	}

	// Stale run-state files are removed when they no longer represent a live
	// attempt, or when their worktree is already gone. A dead PID with an
	// expired heartbeat must clear even if a prior pass failed to delete the
	// tree (otherwise run-state and worktree preserve each other). A "fresh"
	// run-state whose worktree was just reaped is also cleared so operators do
	// not see ghost attempts.
	for _, state := range runStates {
		if _, ok := liveRunStates[runStateLiveKey(state)]; ok {
			continue
		}
		// Goal-only / non-attempt records (empty worktree, synthetic bead ids)
		// are not attempt liveness.
		if strings.TrimSpace(state.AttemptID) == "" && strings.TrimSpace(state.WorktreePath) == "" {
			continue
		}
		worktreeExists := runStateWorktreeStillExists(state)
		if runStateIndicatesLive(&state, now()) && worktreeExists {
			continue
		}
		if removed, bytes := m.removeStaleRunState(state, &summary); removed {
			summary.RemovedRunStateFiles++
			summary.BytesReclaimed += bytes
			summary.InodesReclaimed++
		}
	}

	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
	}
	summary.ScannedEvidenceDirs += scanCompleteEvidenceDirs(m.ProjectRoot, ExecuteBeadArtifactDir, "manifest.json", "result.json", &summary)
	m.pruneEvidenceDirs(ctx, &summary, runStates, now())
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
	}
	m.pruneAgentLogs(ctx, &summary, runStates, now())
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
	}
	m.pruneWorkerDirs(ctx, &summary, now())
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return summary, err
		}
	}
	summary.ScannedEvidenceDirs += scanCompleteEvidenceDirs(m.ProjectRoot, ".ddx/runs", "record.json", "", &summary)
	m.cleanupDurableLandedCandidateRefs(&summary)
	m.cleanupClaimLivenessTmpFiles(&summary, now())

	return summary, nil
}

// cleanupClaimLivenessTmpFiles reclaims abandoned atomic "*.tmp-*" sidecars
// under the claim-liveness heartbeat root so crashed writers or a full
// filesystem don't leave inode-consuming leftovers behind. It never removes
// published heartbeat files, so cross-worker stale-claim protection is
// unaffected.
func (m *ExecutionCleanupManager) cleanupClaimLivenessTmpFiles(summary *ExecutionCleanupSummary, now time.Time) {
	if m.ProjectRoot == "" {
		return
	}
	ddxDir := ddxroot.JoinProject(m.ProjectRoot)
	filesRemoved, bytesRemoved, err := bead.CleanupStaleClaimLivenessTmpFiles(ddxDir, now)
	if err != nil {
		summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
			Path:    bead.ClaimLivenessRoot(ddxDir),
			Class:   "claim_liveness_tmp_cleanup",
			Message: err.Error(),
		})
		return
	}
	if filesRemoved == 0 {
		return
	}
	summary.RemovedClaimLivenessTmpFiles += filesRemoved
	summary.ClaimLivenessBytesReclaimed += bytesRemoved
	summary.ClaimLivenessInodesReclaimed += filesRemoved
	summary.BytesReclaimed += bytesRemoved
	summary.InodesReclaimed += filesRemoved
	summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
		Path:    bead.ClaimLivenessRoot(ddxDir),
		Class:   "removed_claim_liveness_tmp_files",
		Message: fmt.Sprintf("removed %d stale claim-liveness tmp files", filesRemoved),
		Bytes:   bytesRemoved,
		Inodes:  filesRemoved,
	})
}

func (m *ExecutionCleanupManager) cleanupScratchRoots(ctx context.Context, summary *ExecutionCleanupSummary, runStates []RunState, registered map[string]struct{}, probe ExecutionCleanupLivenessProbe, now time.Time) error {
	prefixes := m.scratchPrefixes()
	minAge := m.scratchMinAge()
	tempRoot := filepath.Clean(summary.TempRoot)

	for _, root := range m.scratchRoots(summary.TempRoot) {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			if !os.IsNotExist(err) {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    root,
					Class:   "scratch_root_read",
					Message: err.Error(),
				})
			}
			continue
		}
		for _, entry := range entries {
			if !entry.IsDir() || !hasAnyPrefix(entry.Name(), prefixes) {
				continue
			}
			if ctx != nil {
				if err := ctx.Err(); err != nil {
					return err
				}
			}
			path := filepath.Join(root, entry.Name())
			if sameCleanPath(path, tempRoot) || isPathWithin(path, tempRoot) {
				continue
			}
			summary.ScannedScratchDirs++

			info, err := entry.Info()
			if err != nil {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    path,
					Class:   "scratch_stat",
					Message: err.Error(),
				})
				continue
			}

			meta, metaErr := ReadExecutionCleanupMetadata(path)
			deadScratchOwner := false
			if metaErr != nil {
				// Process-lifetime scratch (fixture-bin, fizeau testseam) owns
				// via scratch-owner.json, not cleanup.json. Honor that marker
				// before the host-global "missing metadata → preserve" rule so
				// dead owners under ~/.cache/ddx/fixture-bin are reclaimed.
				if ownerStatus, _, ownerErr := scratchowner.Evaluate(path); ownerErr == nil {
					switch ownerStatus {
					case scratchowner.StatusLive:
						summary.PreservedActiveScratchDirs++
						summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
							Path:    path,
							Class:   "preserved_active_scratch_dir",
							Message: "scratch-owner process is live",
						})
						continue
					case scratchowner.StatusUncertain:
						summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
							Path:    path,
							Class:   executionCleanupUncertainScratchObservationClass,
							Message: "scratch-owner identity uncertain; preserving",
						})
						continue
					case scratchowner.StatusDead:
						// Owner process is gone — reclaim without waiting out
						// ScratchMinAge (that gate protects live test runs, not
						// crashed producers that left multi-GB binaries behind).
						deadScratchOwner = true
						meta = ExecutionCleanupMetadata{
							ProjectRoot:  m.ProjectRoot,
							WorktreePath: path,
						}
						metaErr = nil
					}
				}
			}
			if metaErr != nil {
				if trustReason := m.trustedScratchRootReason(root); trustReason != "" {
					class := executionCleanupUnownedScratchObservationClass
					message := fmt.Sprintf("missing cleanup metadata under %s; preserving", trustReason)
					if !errors.Is(metaErr, os.ErrNotExist) {
						class = executionCleanupUncertainScratchObservationClass
						message = fmt.Sprintf("unreadable cleanup metadata under %s; preserving", trustReason)
					}
					summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
						Path:    path,
						Class:   class,
						Message: message,
					})
					continue
				}
				if !errors.Is(metaErr, os.ErrNotExist) {
					summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
						Path:    path,
						Class:   "scratch_metadata_read",
						Message: metaErr.Error(),
					})
				}
				meta = ExecutionCleanupMetadata{
					ProjectRoot:  m.ProjectRoot,
					WorktreePath: path,
				}
			}
			if meta.WorktreePath == "" {
				meta.WorktreePath = path
			}

			candidateRunStates := runStates
			if meta.ProjectRoot != "" && !sameCleanPath(meta.ProjectRoot, m.ProjectRoot) {
				if !m.canReclaimForeignTestOwnedPath(meta.ProjectRoot, path) {
					summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
						Path:    path,
						Class:   "scratch_ownership_mismatch",
						Message: fmt.Sprintf("metadata project_root=%s does not match manager project_root=%s", meta.ProjectRoot, m.ProjectRoot),
					})
					continue
				}
				candidateRunStates = m.runStatesForMetadata(meta, runStates, summary)
				if m.isRegisteredWorktree(meta.ProjectRoot, path, summary) {
					summary.PreservedActiveScratchDirs++
					summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
						Path:    path,
						Class:   "preserved_active_scratch_dir",
						Message: "foreign project worktree is still registered",
					})
					continue
				}
			}
			matchedRunState := matchingRunStateForMeta(candidateRunStates, meta)
			if live, reason := probe.IsLive(meta, matchedRunState, now); live {
				summary.PreservedActiveScratchDirs++
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    path,
					Class:   "preserved_active_scratch_dir",
					Message: reason,
				})
				continue
			}

			// Registered DDx land/gate worktrees are short-lived and must not
			// wait out ScratchMinAge: a hung `git worktree add` on a slow FS
			// leaves locked multi-GB trees that would otherwise sit for hours
			// while measureTree walks them. Unregistered fresh scratch still
			// respects minAge so live tests are not reaped mid-run. Dead
			// scratch-owner markers already proved the producer is gone.
			// Inode-pressure mode does not take that immediate path: a
			// registered worktree stays, and only the pressure prefixes use
			// the shorter age.
			_, isRegistered := registered[canonicalRegisteredWorktreePath(path)]
			if m.inodePressure && isRegistered {
				summary.PreservedActiveScratchDirs++
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    path,
					Class:   "preserved_registered_worktree",
					Message: "registered worktree preserved under inode pressure",
				})
				continue
			}
			if !isRegistered && !deadScratchOwner {
				gate := m.scratchAgeGate(entry.Name(), minAge)
				if age := now.Sub(info.ModTime()); age < gate {
					summary.PreservedActiveScratchDirs++
					summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
						Path:    path,
						Class:   "preserved_active_scratch_dir",
						Message: fmt.Sprintf("fresh scratch dir age=%s min_age=%s", age.Round(time.Second), gate),
					})
					continue
				}
			}

			// Measure is best-effort and time-bounded: multi-GB trees on
			// virtiofs/NFS must not block reclamation.
			reclaimedBytes, reclaimedInodes, measureErr := measureTreeBounded(ctx, path)
			if measureErr != nil {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    path,
					Class:   "scratch_measure_tree",
					Message: measureErr.Error(),
				})
			}
			// Registered land/gate worktrees must be detached via git, not
			// os.RemoveAll — otherwise git worktree list keeps ghosts and the
			// next pass re-preserves them as "registered".
			if isRegistered {
				if m.GitOps == nil {
					summary.Issues = append(summary.Issues, ExecutionCleanupIssue{
						Path:     path,
						Class:    "registered_scratch_worktree",
						Message:  "no git ops available to remove registered scratch worktree",
						Blocking: true,
					})
					continue
				}
				if !m.DryRun {
					if err := m.GitOps.WorktreeRemove(m.ProjectRoot, path); err != nil {
						summary.Issues = append(summary.Issues, ExecutionCleanupIssue{
							Path:     path,
							Class:    "registered_scratch_worktree_remove",
							Message:  err.Error(),
							Blocking: true,
						})
						continue
					}
				}
				summary.RemovedRegisteredWorktrees++
				summary.BytesReclaimed += reclaimedBytes
				summary.InodesReclaimed += reclaimedInodes
				class := "removed_registered_scratch_worktree"
				if m.DryRun {
					class = "would_remove_registered_scratch_worktree"
				}
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    path,
					Class:   class,
					Message: "stale registered DDx scratch worktree",
					Bytes:   reclaimedBytes,
					Inodes:  reclaimedInodes,
				})
				continue
			}
			if !m.DryRun {
				if err := os.RemoveAll(path); err != nil {
					summary.Issues = append(summary.Issues, ExecutionCleanupIssue{
						Path:     path,
						Class:    "scratch_dir_remove",
						Message:  err.Error(),
						Blocking: false,
					})
					continue
				}
			}
			summary.RemovedScratchDirs++
			summary.ScratchBytesReclaimed += reclaimedBytes
			summary.ScratchInodesReclaimed += reclaimedInodes
			summary.BytesReclaimed += reclaimedBytes
			summary.InodesReclaimed += reclaimedInodes
			class := "removed_scratch_dir"
			if m.DryRun {
				class = "would_remove_scratch_dir"
			}
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    path,
				Class:   class,
				Message: "stale DDx scratch dir",
				Bytes:   reclaimedBytes,
				Inodes:  reclaimedInodes,
			})
		}
	}
	return nil
}

func (m *ExecutionCleanupManager) runStatesForMetadata(meta ExecutionCleanupMetadata, fallback []RunState, summary *ExecutionCleanupSummary) []RunState {
	if meta.ProjectRoot == "" || sameCleanPath(meta.ProjectRoot, m.ProjectRoot) {
		return fallback
	}
	states, err := ReadRunStates(meta.ProjectRoot)
	if err != nil {
		summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
			Path:    runStateDirPath(meta.ProjectRoot),
			Class:   "foreign_run_state_read",
			Message: err.Error(),
		})
		return fallback
	}
	return states
}

func (m *ExecutionCleanupManager) canReclaimForeignTestOwnedPath(projectRoot, path string) bool {
	if projectRoot == "" || !isPathWithin(projectRoot, os.TempDir()) {
		return false
	}
	cleanPath := filepath.Clean(path)
	for _, root := range m.reclaimableTempRoots() {
		if sameCleanPath(cleanPath, root) || isPathWithin(cleanPath, root) {
			return true
		}
	}
	return false
}

func (m *ExecutionCleanupManager) isRegisteredWorktree(projectRoot, path string, summary *ExecutionCleanupSummary) bool {
	if m.GitOps == nil || projectRoot == "" || path == "" {
		return false
	}
	// Foreign/test project roots (fleet-tmp fixtures, deleted t.TempDir paths)
	// cannot still register worktrees once the root is gone or is not a git
	// checkout. Skip the git subprocess — with thousands of pollution dirs
	// under a shared exec root, spawning `git worktree list` per missing or
	// non-git root dominated cleanup wall time.
	if st, err := os.Stat(projectRoot); err != nil || !st.IsDir() {
		return false
	}
	if !gitCheckoutPresent(projectRoot) {
		return false
	}
	paths, err := m.GitOps.WorktreeList(projectRoot)
	if err != nil {
		summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
			Path:    projectRoot,
			Class:   "foreign_git_worktree_list",
			Message: err.Error(),
		})
		return false
	}
	clean := canonicalRegisteredWorktreePath(path)
	for _, p := range paths {
		if canonicalRegisteredWorktreePath(p) == clean {
			return true
		}
	}
	return false
}

// gitCheckoutPresent reports whether path looks like a usable git working
// tree (directory .git or a .git file pointing at a worktree gitdir).
func gitCheckoutPresent(path string) bool {
	if path == "" {
		return false
	}
	gitPath := filepath.Join(path, ".git")
	st, err := os.Stat(gitPath)
	if err != nil {
		return false
	}
	return st.IsDir() || st.Mode().IsRegular()
}

func (m *ExecutionCleanupManager) scratchRoots(tempRoot string) []string {
	if len(m.ScratchRoots) > 0 {
		return cleanUniquePaths(m.ScratchRoots)
	}
	var roots []string
	if tempRoot != "" {
		parent := filepath.Dir(filepath.Clean(tempRoot))
		if parent != "" && parent != "." {
			roots = append(roots, parent)
			// testutils.fixtureBinaryScratchDir nests process-lifetime binaries
			// one level under the cache parent as <parent>/fixture-bin/ddx-fixture-bin-*.
			// A single-level scan of parent never sees those dirs (the container
			// name does not match ddx-fixture-bin-), leaving multi-GB dead
			// binaries unreclaimed. Scan the known container explicitly.
			roots = append(roots, filepath.Join(parent, "fixture-bin"))
		}
	}
	if m.ProjectRoot != "" {
		roots = append(roots, config.ExecutionScratchRoot(m.ProjectRoot))
	}
	// Always include the legacy process temp dir so changing
	// executions.temp_worktree_root does not strand older DDx-owned scratch.
	roots = append(roots, os.TempDir())
	return cleanUniquePaths(roots)
}

// AbandonedForeignProjectRoot reports whether metaProject names a foreign
// project that no longer exists on disk. Those trees cannot be mid-setup for
// this manager's project and are safe to reclaim without the setup grace.
func AbandonedForeignProjectRoot(metaProject, managerProject string) bool {
	metaProject = strings.TrimSpace(metaProject)
	if metaProject == "" || sameCleanPath(metaProject, managerProject) {
		return false
	}
	info, err := os.Stat(metaProject)
	if err != nil {
		return os.IsNotExist(err)
	}
	return !info.IsDir()
}

func (m *ExecutionCleanupManager) reclaimableTempRoots() []string {
	tempRoot := m.tempRoot()
	roots := []string{tempRoot}
	roots = append(roots, m.scratchRoots(tempRoot)...)
	roots = append(roots, config.LegacyExecutionTempRoot(), os.TempDir())
	return cleanUniquePaths(roots)
}

func (m *ExecutionCleanupManager) scratchPrefixes() []string {
	if len(m.ScratchPrefixes) > 0 {
		return append([]string(nil), m.ScratchPrefixes...)
	}
	return append([]string(nil), defaultExecutionCleanupScratchPrefixes...)
}

func (m *ExecutionCleanupManager) scratchMinAge() time.Duration {
	if m.ScratchMinAge > 0 {
		return m.ScratchMinAge
	}
	return defaultExecutionCleanupScratchMinAge
}

// scratchAgeGate returns the age a scratch directory must exceed before
// reclamation. Inode-pressure mode shortens the gate only for the pressure
// prefixes; every other name keeps the ordinary age.
func (m *ExecutionCleanupManager) scratchAgeGate(name string, normal time.Duration) time.Duration {
	if m == nil || !m.inodePressure || !hasAnyPrefix(name, executionCleanupPressureScratchPrefixes) {
		return normal
	}
	pressure := m.pressureScratchMinAge()
	if pressure < normal {
		return pressure
	}
	return normal
}

func (m *ExecutionCleanupManager) pressureScratchMinAge() time.Duration {
	if m != nil && m.PressureScratchMinAge > 0 {
		return m.PressureScratchMinAge
	}
	return defaultExecutionCleanupPressureScratchMinAge
}

func (m *ExecutionCleanupManager) trustedScratchRootReason(root string) string {
	switch {
	case sameCleanPath(root, os.TempDir()):
		return "host-global scratch root"
	case sameCleanPath(root, config.LegacyExecutionTempRoot()):
		return "legacy process-temp root"
	default:
		return ""
	}
}

func cleanUniquePaths(paths []string) []string {
	seen := map[string]struct{}{}
	var out []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		clean := filepath.Clean(p)
		if _, ok := seen[clean]; ok {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func hasAnyPrefix(name string, prefixes []string) bool {
	for _, prefix := range prefixes {
		if prefix != "" && strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

// sameCleanPath reports whether a and b refer to the same path. Comparisons
// canonicalize both sides (resolving symlinks such as macOS's /var ->
// /private/var) because callers regularly compare a project root recorded on
// disk (e.g. cleanup.json's meta.ProjectRoot, written from a caller's raw
// working directory) against m.ProjectRoot, which some callers derive via
// gitpkg.FindProjectRoot — a canonical, symlink-resolved path. Without
// canonicalizing both sides the same way, a project root behind a symlink
// (any macOS temp dir, or any real project checked out under a symlinked
// path) spuriously mismatches its own recorded metadata, misclassifying an
// owned worktree as "foreign" and preserving it instead of reclaiming it.
func sameCleanPath(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return canonicalRegisteredWorktreePath(a) == canonicalRegisteredWorktreePath(b)
}

// canonicalRegisteredWorktreePath normalizes a worktree path for use as a registered/
// observed-set map key. `git worktree list` resolves symlinks when reporting
// registered worktree paths (e.g. macOS's /var -> /private/var), while paths
// built by walking TempRoot/scratch scan roots preserve whatever form the
// project root was given in. Without canonicalizing both sides the same way,
// a genuinely registered worktree fails the registered-set lookup, gets
// mis-classified and force-removed as "unregistered", and is then processed
// a second time by cleanupRegisteredDDxWorktrees against a directory that no
// longer exists.
//
// The path itself may already have been removed by the time this is called
// (e.g. an earlier pass in the same Cleanup() call already ran `git worktree
// remove` on it), so a plain filepath.EvalSymlinks on the full path would
// fail and silently fall back to the raw, uncanonicalized form — right when
// canonicalization matters most for matching an already-recorded
// observation. Walk upward to the nearest existing ancestor, resolve that,
// and rejoin the remainder — the ancestor (TempRoot/ProjectRoot) is present
// for the lifetime of the Cleanup() call even after a leaf worktree is gone.
func canonicalRegisteredWorktreePath(path string) string {
	clean := filepath.Clean(path)
	if clean == "." || clean == string(filepath.Separator) {
		return clean
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		return resolved
	}
	parent := filepath.Dir(clean)
	if parent == clean {
		return clean
	}
	return filepath.Join(canonicalRegisteredWorktreePath(parent), filepath.Base(clean))
}

func isPathWithin(path, root string) bool {
	if path == "" || root == "" {
		return false
	}
	cleanPath := filepath.Clean(path)
	cleanRoot := filepath.Clean(root)
	if cleanPath == cleanRoot {
		return true
	}
	rel, err := filepath.Rel(cleanRoot, cleanPath)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func matchingRunStateForMeta(states []RunState, meta ExecutionCleanupMetadata) *RunState {
	if meta.CandidateRef != "" {
		for i := range states {
			state := states[i]
			if state.CandidateRef != meta.CandidateRef {
				continue
			}
			if meta.CycleIndex != 0 && state.CycleIndex != meta.CycleIndex {
				continue
			}
			return &states[i]
		}
	}
	for i := range states {
		state := states[i]
		if meta.AttemptID != "" && state.AttemptID == meta.AttemptID {
			return &states[i]
		}
		if meta.WorktreePath != "" && state.WorktreePath != "" && filepath.Clean(state.WorktreePath) == filepath.Clean(meta.WorktreePath) {
			return &states[i]
		}
	}
	return nil
}

func isLiveAttemptPreservation(reason string) bool {
	if strings.HasPrefix(reason, "active candidate cycle") || strings.HasPrefix(reason, "candidate ref recovery") {
		return true
	}
	switch reason {
	case "matched live run-state", "unexpired liveness", "fresh liveness", "live pid", "active candidate cycle":
		return true
	default:
		return false
	}
}

func candidateCycleRecoveryReason(meta ExecutionCleanupMetadata, prefix string) string {
	var parts []string
	if meta.CandidateCyclePhase != "" {
		parts = append(parts, "phase="+meta.CandidateCyclePhase)
	}
	if meta.CandidateRef != "" {
		parts = append(parts, "candidate_ref="+meta.CandidateRef)
	}
	if meta.CandidateRev != "" {
		parts = append(parts, "candidate_rev="+meta.CandidateRev)
	}
	if meta.ReviewActive {
		parts = append(parts, "review_active=true")
	}
	if meta.RepairActive {
		parts = append(parts, "repair_active=true")
	}
	if len(parts) == 0 {
		return prefix
	}
	return prefix + " (" + strings.Join(parts, " ") + ")"
}

func candidateCycleMetadataFromRunState(state RunState) ExecutionCleanupMetadata {
	return ExecutionCleanupMetadata{
		BeadID:               state.BeadID,
		AttemptID:            state.AttemptID,
		WorktreePath:         state.WorktreePath,
		ActiveCandidateCycle: strings.TrimSpace(state.CandidateCyclePhase) != "",
		CandidateCyclePhase:  state.CandidateCyclePhase,
		CandidateRef:         state.CandidateRef,
		CandidateRev:         state.CandidateRev,
		CycleIndex:           state.CycleIndex,
		ReviewActive:         state.ReviewActive,
		RepairActive:         state.RepairActive,
	}
}

func runStateLiveKey(state RunState) string {
	if state.AttemptID != "" {
		return "attempt:" + state.AttemptID
	}
	if state.WorktreePath != "" {
		return "path:" + filepath.Clean(state.WorktreePath)
	}
	return "bead:" + state.BeadID
}

func runStateWorktreeStillExists(state RunState) bool {
	if state.WorktreePath == "" {
		return false
	}
	_, err := os.Stat(state.WorktreePath)
	return err == nil
}

func (m *ExecutionCleanupManager) removeStaleRunState(state RunState, summary *ExecutionCleanupSummary) (bool, int64) {
	path := runStatePath(m.ProjectRoot)
	clear := func() error {
		return ClearRunState(m.ProjectRoot)
	}
	if state.AttemptID != "" {
		if attemptPath, err := runStateAttemptPath(m.ProjectRoot, state.AttemptID); err == nil {
			path = attemptPath
			clear = func() error {
				return ClearRunStateAttempt(m.ProjectRoot, state.AttemptID)
			}
		}
	}

	var bytes int64
	present := false
	if info, statErr := os.Stat(path); statErr == nil {
		present = true
		bytes = info.Size()
	} else if os.IsNotExist(statErr) && path != runStatePath(m.ProjectRoot) {
		path = runStatePath(m.ProjectRoot)
		if info, legacyErr := os.Stat(path); legacyErr == nil {
			present = true
			bytes = info.Size()
			clear = func() error {
				return ClearRunState(m.ProjectRoot)
			}
		}
	}
	if !m.DryRun {
		if err := clear(); err != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    path,
				Class:   "run_state_clear",
				Message: err.Error(),
			})
		}
	}
	if !present {
		return false, 0
	}
	class := "removed_run_state"
	if m.DryRun {
		class = "would_remove_run_state"
	}
	summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
		Path:    path,
		Class:   class,
		Message: "stale run-state",
		Bytes:   bytes,
		Inodes:  1,
	})
	return true, bytes
}

func (m *ExecutionCleanupManager) tempRoot() string {
	if m != nil && m.TempRoot != "" {
		return m.TempRoot
	}
	if m != nil {
		return executionCleanupTempRoot(m.ProjectRoot)
	}
	return executionCleanupTempRoot("")
}

type candidateRefResultMetadata struct {
	Status       string `json:"status"`
	CandidateRef string `json:"candidate_ref"`
	CycleIndex   int    `json:"cycle_index"`
	AttemptID    string `json:"attempt_id"`
	BaseRev      string `json:"base_rev"`
	ResultRev    string `json:"result_rev"`
}

func (m *ExecutionCleanupManager) cleanupDurableLandedCandidateRefs(summary *ExecutionCleanupSummary) {
	if m == nil || m.GitOps == nil || m.ProjectRoot == "" {
		return
	}
	resultRoot := executeBeadArtifactRoot(m.ProjectRoot)
	entries, err := os.ReadDir(resultRoot)
	if err != nil {
		return
	}
	seen := map[string]struct{}{}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		resultPath := filepath.Join(resultRoot, entry.Name(), "result.json")
		data, readErr := os.ReadFile(resultPath)
		if readErr != nil {
			continue
		}
		var meta candidateRefResultMetadata
		if err := json.Unmarshal(data, &meta); err != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    resultPath,
				Class:   "candidate_ref_result_parse",
				Message: err.Error(),
			})
			continue
		}
		if !candidateRefResultDurable(meta) {
			continue
		}
		if _, ok := seen[meta.CandidateRef]; ok {
			continue
		}
		seen[meta.CandidateRef] = struct{}{}
		if _, err := m.GitOps.ResolveRev(m.ProjectRoot, meta.CandidateRef); err != nil {
			continue
		}
		if !m.DryRun {
			if err := m.GitOps.DeleteRef(m.ProjectRoot, meta.CandidateRef); err != nil {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    meta.CandidateRef,
					Class:   "candidate_ref_prune",
					Message: err.Error(),
				})
				continue
			}
		}
		summary.PrunedCandidateRefs++
		class := "pruned_candidate_ref"
		if m.DryRun {
			class = "would_prune_candidate_ref"
		}
		summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
			Path:    meta.CandidateRef,
			Class:   class,
			Message: "landed candidate metadata durable in " + filepath.ToSlash(filepath.Join(ExecuteBeadArtifactDir, entry.Name(), "result.json")),
		})
	}
}

func candidateRefResultDurable(meta candidateRefResultMetadata) bool {
	return meta.Status == ExecuteBeadStatusSuccess &&
		strings.HasPrefix(strings.TrimSpace(meta.CandidateRef), "refs/ddx/iterations/") &&
		strings.TrimSpace(meta.AttemptID) != "" &&
		strings.TrimSpace(meta.BaseRev) != "" &&
		strings.TrimSpace(meta.ResultRev) != ""
}

func executionCleanupTempRoot(projectRoot string) string {
	return config.ExecutionTempRoot(projectRoot)
}

// WriteExecutionCleanupMetadata writes the ownership metadata used by the
// cleanup manager for tests and future call sites.
func WriteExecutionCleanupMetadata(dir string, meta ExecutionCleanupMetadata) error {
	if dir == "" {
		return errors.New("write execution cleanup metadata: dir is empty")
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return fmt.Errorf("write execution cleanup metadata: marshal: %w", err)
	}
	data = append(data, '\n')
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("write execution cleanup metadata: mkdir: %w", err)
	}
	return os.WriteFile(filepath.Join(dir, ExecutionCleanupMetadataFileName), data, 0o644)
}

// ReadExecutionCleanupMetadata reads the cleanup metadata file from dir.
func ReadExecutionCleanupMetadata(dir string) (ExecutionCleanupMetadata, error) {
	data, err := os.ReadFile(filepath.Join(dir, ExecutionCleanupMetadataFileName))
	if err != nil {
		return ExecutionCleanupMetadata{}, err
	}
	var meta ExecutionCleanupMetadata
	if err := json.Unmarshal(data, &meta); err != nil {
		return ExecutionCleanupMetadata{}, fmt.Errorf("read execution cleanup metadata: parse: %w", err)
	}
	return meta, nil
}

// measureTreeBounded caps tree walks so multi-GB worktrees on slow
// filesystems cannot stall an entire cleanup pass. A timed-out measure still
// allows reclamation; bytes/inodes may under-count.
const defaultMeasureTreeBudget = 3 * time.Second

func measureTreeBounded(ctx context.Context, path string) (bytes int64, inodes int64, err error) {
	base := ctx
	if base == nil {
		base = context.Background()
	}
	measureCtx, cancel := context.WithTimeout(base, defaultMeasureTreeBudget)
	defer cancel()
	return measureTreeWithContext(measureCtx, path)
}

func measureTreeWithContext(ctx context.Context, path string) (bytes int64, inodes int64, err error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
	}
	info, err := os.Lstat(path)
	if err != nil {
		return 0, 0, err
	}
	if !info.IsDir() {
		return info.Size(), 1, nil
	}
	err = filepath.WalkDir(path, func(p string, d os.DirEntry, walkErr error) error {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		if walkErr != nil {
			return walkErr
		}
		inodes++
		fi, statErr := d.Info()
		if statErr != nil {
			return statErr
		}
		bytes += fi.Size()
		return nil
	})
	return bytes, inodes, err
}

// cleanupRegisteredDDxWorktrees reaps git-registered paths whose basenames
// match DDx attempt/scratch prefixes even when they sit outside the configured
// TempRoot/scratch scan roots (cross-device leftovers after relocation).
func (m *ExecutionCleanupManager) cleanupRegisteredDDxWorktrees(
	ctx context.Context,
	summary *ExecutionCleanupSummary,
	runStates []RunState,
	registered map[string]struct{},
	probe ExecutionCleanupLivenessProbe,
	now time.Time,
) {
	if m == nil || m.GitOps == nil || summary == nil || len(registered) == 0 {
		return
	}
	if probe == nil {
		probe = defaultExecutionCleanupLivenessProbe{}
	}
	prefixes := append(executionAttemptDirPrefixes(), m.scratchPrefixes()...)
	seenObs := map[string]struct{}{}
	for _, obs := range summary.Observations {
		if obs.Path != "" {
			seenObs[canonicalRegisteredWorktreePath(obs.Path)] = struct{}{}
		}
	}
	for path := range registered {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return
			}
		}
		// registered keys are already canonicalized when built above, but
		// re-canonicalize defensively in case a caller populates the map
		// directly (e.g. tests).
		clean := canonicalRegisteredWorktreePath(path)
		if _, done := seenObs[clean]; done {
			continue
		}
		base := filepath.Base(clean)
		if !hasAnyPrefix(base, prefixes) {
			continue
		}
		// Main worktree is never a DDx temp path.
		if sameCleanPath(clean, m.ProjectRoot) {
			continue
		}
		meta, metaErr := ReadExecutionCleanupMetadata(clean)
		if metaErr != nil {
			meta = ExecutionCleanupMetadata{
				ProjectRoot:  m.ProjectRoot,
				WorktreePath: clean,
				Registered:   true,
			}
		}
		if meta.WorktreePath == "" {
			meta.WorktreePath = clean
		}
		matched := matchingRunStateForMeta(runStates, meta)
		if live, reason := probe.IsLive(meta, matched, now); live {
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    clean,
				Class:   "preserved_registered_ddx_worktree",
				Message: reason,
			})
			continue
		}
		reclaimedBytes, reclaimedInodes, measureErr := measureTreeBounded(ctx, clean)
		if measureErr != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    clean,
				Class:   "measure_tree",
				Message: measureErr.Error(),
			})
		}
		if !m.DryRun {
			if err := m.GitOps.WorktreeRemove(m.ProjectRoot, clean); err != nil {
				summary.Issues = append(summary.Issues, ExecutionCleanupIssue{
					Path:     clean,
					Class:    "registered_ddx_worktree_remove",
					Message:  err.Error(),
					Blocking: true,
				})
				continue
			}
		}
		summary.RemovedRegisteredWorktrees++
		summary.BytesReclaimed += reclaimedBytes
		summary.InodesReclaimed += reclaimedInodes
		class := "removed_registered_ddx_worktree"
		if m.DryRun {
			class = "would_remove_registered_ddx_worktree"
		}
		summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
			Path:    clean,
			Class:   class,
			Message: "stale registered DDx worktree outside scan roots",
			Bytes:   reclaimedBytes,
			Inodes:  reclaimedInodes,
		})
		seenObs[clean] = struct{}{}
	}
}

// pruneEvidenceDirs deletes .ddx/executions/<attempt-id>/ dirs whose mtime
// is older than m.RetainDays. Dirs referenced by active run-states or lacking
// a result.json are preserved. No-op when RetainDays == 0 (disabled).
func (m *ExecutionCleanupManager) pruneEvidenceDirs(ctx context.Context, summary *ExecutionCleanupSummary, runStates []RunState, now time.Time) {
	if m.RetainDays == 0 {
		return
	}
	if ctx != nil && ctx.Err() != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -m.RetainDays)

	activeAttempts := map[string]struct{}{}
	for _, rs := range runStates {
		if rs.AttemptID != "" {
			activeAttempts[rs.AttemptID] = struct{}{}
		}
	}

	root := executeBeadArtifactRoot(m.ProjectRoot)
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    root,
				Class:   "evidence_dir_read",
				Message: err.Error(),
			})
		}
		return
	}

	for _, entry := range entries {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		if !entry.IsDir() {
			continue
		}
		dirName := entry.Name()
		dirPath := filepath.Join(root, dirName)
		relPath := filepath.ToSlash(filepath.Join(ExecuteBeadArtifactDir, dirName))

		if _, ok := activeAttempts[dirName]; ok {
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    relPath,
				Class:   "preserved_active_evidence_dir",
				Message: "active run-state reference",
			})
			continue
		}

		// Defensive: skip dirs with no result.json (may be in-flight).
		if _, statErr := os.Stat(filepath.Join(dirPath, "result.json")); statErr != nil {
			continue
		}

		info, infoErr := entry.Info()
		if infoErr != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    dirPath,
				Class:   "evidence_dir_stat",
				Message: infoErr.Error(),
			})
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}

		if !m.DryRun {
			m.removeEvidenceDir(ctx, dirPath, summary)
		}
		summary.RemovedEvidenceDirs++
		class := "removed_evidence_dir"
		if m.DryRun {
			class = "would_remove_evidence_dir"
		}
		summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
			Path:    relPath,
			Class:   class,
			Message: fmt.Sprintf("evidence dir older than %d days", m.RetainDays),
		})
	}
}

// removeEvidenceDir stages tracked files for deletion via git rm, then
// removes any remaining files with os.RemoveAll.
func (m *ExecutionCleanupManager) removeEvidenceDir(ctx context.Context, dirPath string, summary *ExecutionCleanupSummary) {
	if m.ProjectRoot == "" {
		_ = os.RemoveAll(dirPath)
		return
	}
	rel, err := filepath.Rel(m.ProjectRoot, dirPath)
	if err != nil || strings.HasPrefix(rel, "..") {
		_ = os.RemoveAll(dirPath)
		return
	}
	relSlash := filepath.ToSlash(rel)

	// Check for tracked files; if any, stage their deletion via git rm.
	lsOut, lsErr := internalgit.Command(ctx, m.ProjectRoot, "ls-files", relSlash).Output()
	if lsErr == nil && len(strings.TrimSpace(string(lsOut))) > 0 {
		rmOut, rmErr := internalgit.Command(ctx, m.ProjectRoot, "rm", "-rf", relSlash).CombinedOutput()
		if rmErr != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    dirPath,
				Class:   "evidence_dir_git_rm",
				Message: fmt.Sprintf("git rm: %s: %v", strings.TrimSpace(string(rmOut)), rmErr),
			})
		}
	}
	// Remove remaining untracked files.
	_ = os.RemoveAll(dirPath)
}

// pruneAgentLogs deletes .ddx/agent-logs/agent-*.jsonl and svc-*.jsonl files
// whose mtime is older than m.RetainDays. Files whose session_id matches an
// active run-state are skipped. No-op when RetainDays == 0.
func (m *ExecutionCleanupManager) pruneAgentLogs(ctx context.Context, summary *ExecutionCleanupSummary, runStates []RunState, now time.Time) {
	if m.RetainDays == 0 {
		return
	}
	if ctx != nil && ctx.Err() != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -m.RetainDays)

	activeSessions := map[string]struct{}{}
	for _, rs := range runStates {
		if rs.SessionID != "" {
			activeSessions[rs.SessionID] = struct{}{}
		}
	}

	root := ddxroot.JoinProject(m.ProjectRoot, "agent-logs")
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    root,
				Class:   "agent_log_read",
				Message: err.Error(),
			})
		}
		return
	}

	for _, entry := range entries {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		var sessionID string
		switch {
		case strings.HasPrefix(name, "agent-") && strings.HasSuffix(name, ".jsonl"):
			sessionID = strings.TrimSuffix(strings.TrimPrefix(name, "agent-"), ".jsonl")
		case strings.HasPrefix(name, "svc-") && strings.HasSuffix(name, ".jsonl"):
			sessionID = strings.TrimSuffix(strings.TrimPrefix(name, "svc-"), ".jsonl")
		default:
			continue
		}
		if _, ok := activeSessions[sessionID]; ok {
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    filepath.ToSlash(filepath.Join(".ddx/agent-logs", name)),
				Class:   "preserved_active_agent_log",
				Message: "active run-state session reference",
			})
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    filepath.Join(root, name),
				Class:   "agent_log_stat",
				Message: infoErr.Error(),
			})
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}
		path := filepath.Join(root, name)
		if !m.DryRun {
			if err := os.Remove(path); err != nil {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    path,
					Class:   "agent_log_remove",
					Message: err.Error(),
				})
				continue
			}
		}
		summary.RemovedAgentLogs++
		class := "removed_agent_log"
		if m.DryRun {
			class = "would_remove_agent_log"
		}
		summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
			Path:    filepath.ToSlash(filepath.Join(".ddx/agent-logs", name)),
			Class:   class,
			Message: fmt.Sprintf("agent log older than %d days", m.RetainDays),
		})
	}
}

// workerDirPID reads the PID from .ddx/workers/<id>/status.json. Returns 0
// if the file cannot be read or has no PID.
func workerDirPID(dirPath string) int {
	data, err := os.ReadFile(filepath.Join(dirPath, "status.json"))
	if err != nil {
		return 0
	}
	var rec struct {
		PID int `json:"pid"`
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return 0
	}
	return rec.PID
}

func workerDirsRoot(projectRoot string) string {
	inTree := ddxroot.InTree(projectRoot)
	if info, err := os.Stat(inTree); err == nil && info.IsDir() {
		return filepath.Join(inTree, "workers")
	}
	return ddxroot.JoinProject(projectRoot, "workers")
}

// pruneWorkerDirs deletes .ddx/workers/<id>/ directories whose mtime is older
// than m.RetainDays. Directories whose status.json PID is still alive are
// skipped. No-op when RetainDays == 0.
func (m *ExecutionCleanupManager) pruneWorkerDirs(ctx context.Context, summary *ExecutionCleanupSummary, now time.Time) {
	if m.RetainDays == 0 {
		return
	}
	if ctx != nil && ctx.Err() != nil {
		return
	}
	cutoff := now.AddDate(0, 0, -m.RetainDays)

	root := workerDirsRoot(m.ProjectRoot)
	entries, err := os.ReadDir(root)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    root,
				Class:   "worker_dir_read",
				Message: err.Error(),
			})
		}
		return
	}

	for _, entry := range entries {
		if ctx != nil && ctx.Err() != nil {
			return
		}
		if !entry.IsDir() {
			continue
		}
		dirPath := filepath.Join(root, entry.Name())
		relPath := filepath.ToSlash(filepath.Join(".ddx/workers", entry.Name()))

		if pid := workerDirPID(dirPath); pid > 0 && trackerProcessAlive(pid) {
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    relPath,
				Class:   "preserved_active_worker_dir",
				Message: fmt.Sprintf("worker pid %d is alive", pid),
			})
			continue
		}

		info, infoErr := entry.Info()
		if infoErr != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    dirPath,
				Class:   "worker_dir_stat",
				Message: infoErr.Error(),
			})
			continue
		}
		if !info.ModTime().Before(cutoff) {
			continue
		}

		if !m.DryRun {
			if err := os.RemoveAll(dirPath); err != nil {
				summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
					Path:    dirPath,
					Class:   "worker_dir_remove",
					Message: err.Error(),
				})
				continue
			}
		}
		summary.RemovedWorkerDirs++
		class := "removed_worker_dir"
		if m.DryRun {
			class = "would_remove_worker_dir"
		}
		summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
			Path:    relPath,
			Class:   class,
			Message: fmt.Sprintf("worker dir older than %d days", m.RetainDays),
		})
	}
}

func scanCompleteEvidenceDirs(projectRoot, rootRel string, primaryFile, secondaryFile string, summary *ExecutionCleanupSummary) int {
	root := projectStatePath(projectRoot, rootRel)
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0
	}
	count := 0
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		count++
		full := filepath.Join(root, entry.Name())
		complete := false
		if primaryFile != "" {
			if _, err := os.Stat(filepath.Join(full, primaryFile)); err == nil {
				complete = true
			}
		}
		if !complete && secondaryFile != "" {
			if _, err := os.Stat(filepath.Join(full, secondaryFile)); err == nil {
				complete = true
			}
		}
		if complete {
			summary.CompleteEvidenceDirs++
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    filepath.ToSlash(filepath.Join(rootRel, entry.Name())),
				Class:   "complete_evidence",
				Message: "complete evidence preserved",
			})
		}
	}
	return count
}
