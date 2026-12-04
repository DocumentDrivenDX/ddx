package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/workerstatus"
)

var errExecutionCleanupAttemptProcessUnavailable = errors.New("execution cleanup attempt process census unavailable")

// defaultAttemptProcessScanBudget caps the host-wide process census so a
// slow /proc walk cannot starve worktree and scratch reclamation.
const defaultAttemptProcessScanBudget = 5 * time.Second

type executionCleanupAttemptProcessScanner interface {
	Scan(context.Context) ([]executionCleanupAttemptProcess, error)
}

// attemptTempRootSetter receives the cleanup temp root before a scan so fd
// fallback attribution can ignore worktrees outside that root.
type attemptTempRootSetter interface {
	SetAttemptTempRoot(string)
}

type executionCleanupAttemptProcessKiller interface {
	KillGroup(int) error
}

type executionCleanupAttemptProcessKillerFunc func(int) error

func (f executionCleanupAttemptProcessKillerFunc) KillGroup(pgid int) error {
	if f == nil {
		return nil
	}
	return f(pgid)
}

type executionCleanupAttemptProcess struct {
	PID       int
	PPID      int
	PGID      int
	Command   string
	Cwd       string
	Worktree  string
	StartedAt time.Time
}

type executionCleanupAttemptProcessGroup struct {
	GroupID int
	Members []executionCleanupAttemptProcess
}

func newExecutionCleanupAttemptProcessScanner() executionCleanupAttemptProcessScanner {
	return newExecutionCleanupAttemptProcessScannerImpl()
}

func newExecutionCleanupAttemptProcessKiller() executionCleanupAttemptProcessKiller {
	return executionCleanupAttemptProcessKillerFunc(killProcessGroup)
}

// CleanupAttemptProcesses reaps stale attempt-descendant process groups using
// the same conservative classifier as Cleanup(), but without scanning temp
// dirs, evidence dirs, or scratch roots.
func (m *ExecutionCleanupManager) CleanupAttemptProcesses(
	ctx context.Context,
	summary *ExecutionCleanupSummary,
	runStates []RunState,
	registered map[string]struct{},
	probe ExecutionCleanupLivenessProbe,
	now time.Time,
) error {
	if m == nil || summary == nil {
		return nil
	}
	if probe == nil {
		probe = defaultExecutionCleanupLivenessProbe{}
	}
	if summary.ProjectRoot == "" {
		summary.ProjectRoot = m.ProjectRoot
	}
	if summary.TempRoot == "" {
		summary.TempRoot = m.tempRoot()
	}
	return m.cleanupStaleAttemptProcessGroups(ctx, summary, runStates, registered, probe, now)
}

func (m *ExecutionCleanupManager) cleanupStaleAttemptProcessGroups(
	ctx context.Context,
	summary *ExecutionCleanupSummary,
	runStates []RunState,
	registered map[string]struct{},
	probe ExecutionCleanupLivenessProbe,
	now time.Time,
) error {
	if m == nil || summary == nil {
		return nil
	}
	if probe == nil {
		probe = defaultExecutionCleanupLivenessProbe{}
	}
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	scanner := m.attemptProcessScanner
	if scanner == nil {
		scanner = newExecutionCleanupAttemptProcessScanner()
	}
	if scanner == nil {
		return nil
	}
	if setter, ok := scanner.(attemptTempRootSetter); ok {
		tempRoot := summary.TempRoot
		if tempRoot == "" {
			tempRoot = m.tempRoot()
		}
		setter.SetAttemptTempRoot(tempRoot)
	}
	// Host-wide /proc census can stall for tens of seconds on busy machines
	// (slow/missing cwd readlinks under virtiofs test trees). Cap the scan so
	// worktree/scratch reclamation still runs in the same cleanup pass.
	// Run the scan in a goroutine: a single blocked Readlink of /proc/*/cwd
	// does not honor context cancellation, so we abandon the result on timeout.
	base := ctx
	if base == nil {
		base = context.Background()
	}
	scanCtx, scanCancel := context.WithTimeout(base, defaultAttemptProcessScanBudget)
	type scanResult struct {
		processes []executionCleanupAttemptProcess
		err       error
	}
	ch := make(chan scanResult, 1)
	go func() {
		p, e := scanner.Scan(scanCtx)
		ch <- scanResult{p, e}
	}()
	var processes []executionCleanupAttemptProcess
	var err error
	select {
	case res := <-ch:
		scanCancel()
		processes, err = res.processes, res.err
	case <-scanCtx.Done():
		scanCancel()
		summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
			Path:    m.ProjectRoot,
			Class:   "attempt_process_scan_timeout",
			Message: scanCtx.Err().Error(),
		})
		summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
			Path:    m.ProjectRoot,
			Class:   "attempt_process_scan_timeout",
			Message: "process census timed out; continuing with worktree/scratch reclamation",
		})
		return nil
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    m.ProjectRoot,
				Class:   "attempt_process_scan_timeout",
				Message: err.Error(),
			})
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    m.ProjectRoot,
				Class:   "attempt_process_scan_timeout",
				Message: "process census timed out; continuing with worktree/scratch reclamation",
			})
			return nil
		}
		if errors.Is(err, errExecutionCleanupAttemptProcessUnavailable) {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    m.ProjectRoot,
				Class:   "attempt_process_cleanup_unavailable",
				Message: err.Error(),
			})
			summary.ProcessFindings = append(summary.ProcessFindings, ExecutionCleanupProcessFinding{
				StaleReason: err.Error(),
			})
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    m.ProjectRoot,
				Class:   "attempt_process_cleanup_unavailable",
				Message: err.Error(),
			})
			return nil
		}
		summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
			Path:    m.ProjectRoot,
			Class:   "attempt_process_census",
			Message: err.Error(),
		})
		summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
			Path:    m.ProjectRoot,
			Class:   "attempt_process_census",
			Message: err.Error(),
		})
		return nil
	}

	for _, group := range groupExecutionCleanupAttemptProcesses(processes) {
		if ctx != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		finding, stale, err := m.classifyExecutionCleanupAttemptProcessGroup(group.Members, runStates, registered, probe, now, summary)
		if err != nil {
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    m.ProjectRoot,
				Class:   "attempt_process_classify",
				Message: err.Error(),
			})
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    m.ProjectRoot,
				Class:   "preserved_uncertain_attempt_process",
				Message: err.Error(),
			})
			continue
		}
		if !stale {
			continue
		}
		finding.WouldKill = true
		observation := ExecutionCleanupObservation{
			Path:    finding.Worktree,
			Message: finding.StaleReason,
		}
		if m.DryRun {
			observation.Class = "would_reap_stale_attempt_process"
		} else {
			observation.Class = "reaped_stale_attempt_process"
		}
		if !m.DryRun {
			killer := m.attemptProcessKiller
			if killer == nil {
				killer = newExecutionCleanupAttemptProcessKiller()
			}
			if killer != nil {
				if killErr := killer.KillGroup(finding.PGID); killErr != nil {
					summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
						Path:    finding.Worktree,
						Class:   "attempt_process_kill",
						Message: killErr.Error(),
					})
					observation.Class = "cannot_reap_stale_attempt_process"
					observation.Message = killErr.Error()
					summary.ProcessFindings = append(summary.ProcessFindings, finding)
					summary.Observations = append(summary.Observations, observation)
					continue
				}
			}
			finding.Terminated = true
		}
		summary.ProcessFindings = append(summary.ProcessFindings, finding)
		summary.Observations = append(summary.Observations, observation)
	}
	return nil
}

func (m *ExecutionCleanupManager) classifyExecutionCleanupAttemptProcessGroup(
	group []executionCleanupAttemptProcess,
	runStates []RunState,
	registered map[string]struct{},
	probe ExecutionCleanupLivenessProbe,
	now time.Time,
	summary *ExecutionCleanupSummary,
) (ExecutionCleanupProcessFinding, bool, error) {
	if len(group) == 0 {
		return ExecutionCleanupProcessFinding{}, false, nil
	}
	var staleProc *executionCleanupAttemptProcess
	var staleMeta ExecutionCleanupMetadata
	var staleReason string

	for i := range group {
		proc := group[i]
		if proc.PID <= 0 || proc.Worktree == "" {
			continue
		}
		if !isPathWithin(proc.Worktree, m.tempRoot()) {
			continue
		}

		meta, err := ReadExecutionCleanupMetadata(proc.Worktree)
		candidateRunStates := runStates
		var matchedRunState *RunState

		switch {
		case err == nil:
			if _, ok := registered[filepath.Clean(proc.Worktree)]; ok {
				// Registered worktrees are active project state and are preserved
				// even when the run-state file has already gone stale.
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    proc.Worktree,
					Class:   "preserved_registered_worktree_process",
					Message: "registered worktree is still active",
				})
				continue
			}
			if meta.ProjectRoot != "" && !sameCleanPath(meta.ProjectRoot, m.ProjectRoot) {
				if !m.canReclaimForeignTestOwnedPath(meta.ProjectRoot, proc.Worktree) {
					summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
						Path:    proc.Worktree,
						Class:   "preserved_foreign_project_process",
						Message: fmt.Sprintf("foreign project_root=%s does not match manager project_root=%s", meta.ProjectRoot, m.ProjectRoot),
					})
					continue
				}
				candidateRunStates = m.runStatesForMetadata(meta, runStates, summary)
			}
			matchedRunState = matchingRunStateForMeta(candidateRunStates, meta)
		case errors.Is(err, os.ErrNotExist):
			if _, ok := registered[filepath.Clean(proc.Worktree)]; ok {
				// Registered worktree without metadata stays conservative and
				// does not get reaped from the process census alone.
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    proc.Worktree,
					Class:   "preserved_registered_missing_metadata_process",
					Message: "registered worktree without cleanup metadata",
				})
				continue
			}
			matchedRunState = matchingRunStateForMeta(runStates, ExecutionCleanupMetadata{WorktreePath: proc.Worktree})
			if matchedRunState == nil {
				summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
					Path:    proc.Worktree,
					Class:   "preserved_uncertain_attempt_process",
					Message: "no live run-state or cleanup metadata matched",
				})
				continue
			}
			meta = candidateCycleMetadataFromRunState(*matchedRunState)
			meta.ProjectRoot = m.ProjectRoot
		default:
			summary.Warnings = append(summary.Warnings, ExecutionCleanupWarning{
				Path:    proc.Worktree,
				Class:   "attempt_process_metadata_read",
				Message: err.Error(),
			})
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    proc.Worktree,
				Class:   "preserved_uncertain_attempt_process",
				Message: err.Error(),
			})
			continue
		}

		live, reason := probe.IsLive(meta, matchedRunState, now)
		if live {
			summary.Observations = append(summary.Observations, ExecutionCleanupObservation{
				Path:    proc.Worktree,
				Class:   "preserved_live_attempt_process",
				Message: reason,
			})
			return ExecutionCleanupProcessFinding{}, false, nil
		}

		if staleProc == nil {
			staleCopy := proc
			staleProc = &staleCopy
			staleMeta = meta
			staleReason = reason
		}
	}

	if staleProc == nil {
		return ExecutionCleanupProcessFinding{}, false, nil
	}

	finding := ExecutionCleanupProcessFinding{
		PID:         staleProc.PID,
		PPID:        staleProc.PPID,
		PGID:        staleProc.PGID,
		BeadID:      staleMeta.BeadID,
		AttemptID:   staleMeta.AttemptID,
		Command:     staleProc.Command,
		Cwd:         staleProc.Cwd,
		Worktree:    staleProc.Worktree,
		StartedAt:   staleProc.StartedAt,
		StaleReason: staleReason,
		WouldKill:   true,
		Members:     make([]ExecutionCleanupProcessFact, 0, len(group)),
	}
	if finding.PGID <= 0 {
		finding.PGID = finding.PID
	}
	for _, proc := range group {
		finding.Members = append(finding.Members, ExecutionCleanupProcessFact(proc))
	}
	return finding, true, nil
}

func groupExecutionCleanupAttemptProcesses(processes []executionCleanupAttemptProcess) []executionCleanupAttemptProcessGroup {
	if len(processes) == 0 {
		return nil
	}
	buckets := make(map[int][]executionCleanupAttemptProcess, len(processes))
	for _, proc := range processes {
		if proc.PID <= 0 || proc.PID == os.Getpid() {
			continue
		}
		groupID := proc.PGID
		if groupID <= 0 {
			groupID = proc.PID
		}
		buckets[groupID] = append(buckets[groupID], proc)
	}
	if len(buckets) == 0 {
		return nil
	}

	groups := make([]executionCleanupAttemptProcessGroup, 0, len(buckets))
	for groupID, members := range buckets {
		sort.Slice(members, func(i, j int) bool {
			if members[i].PID == members[j].PID {
				return members[i].Command < members[j].Command
			}
			return members[i].PID < members[j].PID
		})
		groups = append(groups, executionCleanupAttemptProcessGroup{
			GroupID: groupID,
			Members: members,
		})
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].GroupID == groups[j].GroupID {
			return pickExecutionCleanupAttemptRepresentative(groups[i].Members).PID < pickExecutionCleanupAttemptRepresentative(groups[j].Members).PID
		}
		return groups[i].GroupID < groups[j].GroupID
	})
	return groups
}

func pickExecutionCleanupAttemptRepresentative(processes []executionCleanupAttemptProcess) executionCleanupAttemptProcess {
	if len(processes) == 0 {
		return executionCleanupAttemptProcess{}
	}
	for _, proc := range processes {
		if proc.PID == proc.PGID && proc.PID > 0 {
			return proc
		}
	}
	return processes[0]
}

func executionCleanupAttemptWorktreeRoot(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	path = strings.TrimSuffix(path, " (deleted)")
	if !strings.Contains(path, ExecuteBeadWtPrefix) {
		return ""
	}
	start := strings.Index(path, ExecuteBeadWtPrefix)
	if start < 0 {
		return ""
	}
	end := start + len(ExecuteBeadWtPrefix)
	for end < len(path) {
		switch path[end] {
		case '/', '\\', ' ', '\t', '\x00':
			return filepath.Clean(path[:end])
		}
		end++
	}
	return filepath.Clean(path)
}

func executionCleanupAttemptFactFromRaw(proc executionCleanupAttemptProcess) ExecutionCleanupProcessFact {
	return ExecutionCleanupProcessFact(proc)
}

func executionCleanupAttemptProcessFromWorkerStatus(cmdline, cwd string, pid, ppid, pgid int, startedAt time.Time) executionCleanupAttemptProcess {
	_, worktree := workerstatus.InferBead(cmdline, cwd)
	worktree = executionCleanupAttemptWorktreeRoot(worktree)
	return executionCleanupAttemptProcess{
		PID:       pid,
		PPID:      ppid,
		PGID:      pgid,
		Command:   cmdline,
		Cwd:       cwd,
		Worktree:  worktree,
		StartedAt: startedAt,
	}
}
