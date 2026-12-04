package agent

// execute_bead_dangling_success.go — detection and recovery for
// dangling-success beads (ddx-2b2d114e, ddx-f1e7dfdf).
//
// A "dangling success" is an in_progress bead whose most recent execution
// produced outcome=task_succeeded and a non-empty result_rev, but the
// bead-close step (CloseWithEvidence) never ran — typically because the
// process crashed between Land() and the store write.
//
// Two sub-cases:
//   A. result_rev IS reachable from HEAD (merge succeeded, close didn't).
//      Recovery: call CloseWithEvidence directly; no re-execution needed.
//   B. result_rev is NOT reachable from HEAD (crash during Land / dangling
//      commit, or empty-gate false-reject that still left a good commit).
//      Recovery: try Land() first so clean results close without operator
//      hand-landing; only preserve under refs/ddx/iterations/... when land
//      fails or the object is missing.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/DocumentDrivenDX/ddx/internal/bead"
	"github.com/DocumentDrivenDX/ddx/internal/ddxroot"
	internalgit "github.com/DocumentDrivenDX/ddx/internal/git"
)

// DanglingSuccessFinding describes a bead whose last successful execution was
// not finalized. Returned by DetectDanglingSuccessBeads.
type DanglingSuccessFinding struct {
	// BeadID is the bead that stalled.
	BeadID string `json:"bead_id"`
	// AttemptID is the attempt whose result.json shows task_succeeded.
	AttemptID string `json:"attempt_id"`
	// ResultRev is the commit SHA the agent produced.
	ResultRev string `json:"result_rev"`
	// Reachable is true when ResultRev is already merged into the target branch.
	// When true the bead can be closed idempotently.
	// When false the merge itself was lost and manual intervention is required.
	Reachable bool `json:"reachable"`
	// ResultFile is the absolute path to the result.json artifact.
	ResultFile string `json:"result_file"`
}

type danglingSuccessOutcome string

const (
	danglingSuccessOutcomeClosed           danglingSuccessOutcome = "closed"
	danglingSuccessOutcomePreserved        danglingSuccessOutcome = "preserved"
	danglingSuccessOutcomeOperatorRequired danglingSuccessOutcome = "operator_required"
)

// DanglingSuccessRecovery is the terminal decision for a previously successful
// attempt. Any non-nil result means the caller must skip a fresh execution.
type DanglingSuccessRecovery struct {
	Outcome       danglingSuccessOutcome
	AttemptID     string
	BaseRev       string
	ResultRev     string
	PreserveRef   string
	FailureReason string
	SessionID     string
}

// latestTaskSucceededResult scans .ddx/executions/ for the most recent
// result.json that belongs to beadID and has outcome=task_succeeded with a
// non-empty result_rev. Returns nil when no such entry is found.
//
// The scan is intentionally cheap (directory listing + JSON decode per dir);
// it only runs when the work loop has already claimed a bead and is checking
// whether a prior successful attempt must be reconciled before retry.
func latestTaskSucceededResult(projectRoot, beadID string) *ExecuteBeadResult {
	execDir := executeBeadArtifactRoot(projectRoot)
	entries, err := os.ReadDir(execDir)
	if err != nil {
		return nil
	}

	// Attempt IDs are formatted as 20060102T150405-<hex>, so lexicographic
	// descending order gives us newest first.
	// We want the newest entry that matches beadID and task_succeeded.
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if !entry.IsDir() {
			continue
		}
		resultPath := filepath.Join(execDir, entry.Name(), "result.json")
		data, err := os.ReadFile(resultPath)
		if err != nil {
			continue
		}
		var res ExecuteBeadResult
		if err := json.Unmarshal(data, &res); err != nil {
			continue
		}
		if res.BeadID != beadID {
			continue
		}
		if res.Outcome != ExecuteBeadOutcomeTaskSucceeded {
			continue
		}
		if res.ResultRev == "" || res.ResultRev == res.BaseRev {
			continue
		}
		// Found a valid prior success.
		return &res
	}
	return nil
}

// isRevReachableFromHead returns true when rev is reachable from the HEAD of
// the given directory (i.e., `git merge-base --is-ancestor rev HEAD` exits 0).
// Returns false on any error.
func isRevReachableFromHead(projectRoot, rev string) bool {
	if rev == "" || projectRoot == "" {
		return false
	}
	err := internalgit.Command(context.Background(), projectRoot, "merge-base", "--is-ancestor", rev, "HEAD").Run()
	return err == nil
}

func isCommitObjectPresent(projectRoot, rev string) bool {
	if rev == "" || projectRoot == "" {
		return false
	}
	err := internalgit.Command(context.Background(), projectRoot, "cat-file", "-e", rev+"^{commit}").Run()
	return err == nil
}

// pushPreserveRefToOrigin publishes a local preserve ref to origin so operators
// on other machines can fetch the result commit. Best-effort only: callers must
// treat any returned error as non-fatal (local preserve remains authoritative).
func pushPreserveRefToOrigin(projectRoot, ref string) error {
	if projectRoot == "" || ref == "" {
		return fmt.Errorf("projectRoot and ref are required")
	}
	out, err := internalgit.Command(context.Background(), projectRoot, "push", "origin", ref).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git push origin %s: %s: %w", ref, strings.TrimSpace(string(out)), err)
	}
	return nil
}

// DetectDanglingSuccessBeads scans all in_progress beads in the store and
// returns findings for any that have a prior task_succeeded result. Called by
// ddx bead doctor --dangling to surface operator-actionable cases.
//
// For each in_progress bead:
//   - scan .ddx/executions/ for a task_succeeded result.json
//   - check whether result_rev is reachable from HEAD
//   - report a DanglingSuccessFinding with Reachable=true/false
func DetectDanglingSuccessBeads(projectRoot string) ([]DanglingSuccessFinding, error) {
	execDir := executeBeadArtifactRoot(projectRoot)

	entries, err := os.ReadDir(execDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading executions dir: %w", err)
	}

	// Index all task_succeeded results by bead_id → newest entry.
	type candidateEntry struct {
		res        ExecuteBeadResult
		resultFile string
	}
	byBead := make(map[string]candidateEntry)
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if !entry.IsDir() {
			continue
		}
		resultPath := filepath.Join(execDir, entry.Name(), "result.json")
		data, err := os.ReadFile(resultPath)
		if err != nil {
			continue
		}
		var res ExecuteBeadResult
		if err := json.Unmarshal(data, &res); err != nil {
			continue
		}
		if res.Outcome != ExecuteBeadOutcomeTaskSucceeded {
			continue
		}
		if res.ResultRev == "" || res.ResultRev == res.BaseRev {
			continue
		}
		if _, seen := byBead[res.BeadID]; !seen {
			byBead[res.BeadID] = candidateEntry{res: res, resultFile: resultPath}
		}
	}
	if len(byBead) == 0 {
		return nil, nil
	}

	// Read the tracker to find in_progress beads.
	beadsPath := ddxroot.JoinProject(projectRoot, "beads.jsonl")
	raw, err := os.ReadFile(beadsPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("reading beads.jsonl: %w", err)
	}

	var findings []DanglingSuccessFinding
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var b struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		if err := json.Unmarshal([]byte(line), &b); err != nil {
			continue
		}
		if b.Status != "in_progress" {
			continue
		}
		cand, ok := byBead[b.ID]
		if !ok {
			continue
		}
		reachable := isRevReachableFromHead(projectRoot, cand.res.ResultRev)
		findings = append(findings, DanglingSuccessFinding{
			BeadID:     b.ID,
			AttemptID:  cand.res.AttemptID,
			ResultRev:  cand.res.ResultRev,
			Reachable:  reachable,
			ResultFile: cand.resultFile,
		})
	}
	return findings, nil
}

func appendDanglingSuccessEvent(store ExecuteBeadLoopStore, beadID string, event bead.BeadEvent) {
	if store == nil || beadID == "" {
		return
	}
	_ = store.AppendEvent(beadID, event)
}

func rejectedPreservedResultRev(events []bead.BeadEvent, resultRev string) bool {
	if resultRev == "" {
		return false
	}
	needle := "result_rev=" + resultRev
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Kind != "preserved-result-rejected" {
			continue
		}
		if strings.Contains(ev.Body, needle) {
			return true
		}
	}
	return false
}

func parkDanglingSuccessForOperator(store ExecuteBeadLoopStore, beadID, reason, suggestedAction, summary string, at time.Time) error {
	return store.ParkToProposed(beadID, bead.ParkAutoRecoveryFailed, func(b *bead.Bead) {
		bead.SetNeedsHumanMeta(b, bead.NeedsHumanMeta{
			Reason:          reason,
			Since:           at.UTC().Format(time.RFC3339),
			Source:          "ddx work",
			SuggestedAction: suggestedAction,
			Summary:         summary,
		})
	})
}

// recoverDanglingSuccess reconciles the latest task_succeeded result for a
// just-claimed bead before the loop dispatches another agent attempt.
func recoverDanglingSuccess(
	store ExecuteBeadLoopStore,
	projectRoot string,
	beadID string,
	assignee string,
	nowFn func() time.Time,
	emit func(string, map[string]any),
) (*DanglingSuccessRecovery, error) {
	if projectRoot == "" {
		return nil, nil
	}

	prior := latestTaskSucceededResult(projectRoot, beadID)
	if prior == nil {
		return nil, nil
	}

	if events, err := store.Events(beadID); err == nil && rejectedPreservedResultRev(events, prior.ResultRev) {
		return nil, nil
	}

	t := time.Now().UTC()
	if nowFn != nil {
		t = nowFn().UTC()
	}

	reachable := isRevReachableFromHead(projectRoot, prior.ResultRev)
	if reachable {
		if emit != nil {
			emit("bead.dangling_success_recovery", map[string]any{
				"bead_id":    beadID,
				"attempt_id": prior.AttemptID,
				"result_rev": prior.ResultRev,
				"reachable":  true,
			})
		}

		appendDanglingSuccessEvent(store, beadID, bead.BeadEvent{
			Kind:      "dangling-success-recovery",
			Summary:   "recovered dangling success: closing bead after merged result_rev detected",
			Body:      fmt.Sprintf("attempt_id=%s\nresult_rev=%s\naction=idempotent_close", prior.AttemptID, prior.ResultRev),
			Actor:     assignee,
			Source:    "ddx work",
			CreatedAt: t,
		})

		if cerr := store.CloseWithEvidence(beadID, prior.SessionID, prior.ResultRev); cerr != nil {
			return nil, fmt.Errorf("dangling-success recovery: CloseWithEvidence(%s): %w", beadID, cerr)
		}
		return &DanglingSuccessRecovery{
			Outcome:   danglingSuccessOutcomeClosed,
			AttemptID: prior.AttemptID,
			BaseRev:   prior.BaseRev,
			ResultRev: prior.ResultRev,
			SessionID: prior.SessionID,
		}, nil
	}

	payload := map[string]any{
		"bead_id":    beadID,
		"attempt_id": prior.AttemptID,
		"result_rev": prior.ResultRev,
		"reachable":  false,
	}

	if isCommitObjectPresent(projectRoot, prior.ResultRev) {
		// Prefer automatic land of the successful result over parking for
		// operator hand-merge. Empty-gate / crash-after-success left many
		// green commits stranded; Land() preserves the worker commit parent
		// (merge-over-rebase) and only preserves on conflict.
		landRes, landErr := Land(projectRoot, LandRequest{
			WorktreeDir:     projectRoot,
			BaseRev:         prior.BaseRev,
			ResultRev:       prior.ResultRev,
			BeadID:          beadID,
			AttemptID:       prior.AttemptID,
			PostLandCommand: danglingSuccessPostLandCommand(projectRoot, prior.BaseRev, prior.ResultRev),
		}, RealLandingGitOps{})
		if landErr == nil && landRes != nil && landRes.Status == "landed" {
			closeRev := landRes.NewTip
			if closeRev == "" {
				closeRev = prior.ResultRev
			}
			payload["action"] = "auto_land_and_close"
			payload["landed_tip"] = closeRev
			if emit != nil {
				emit("bead.dangling_success_recovery", payload)
			}
			appendDanglingSuccessEvent(store, beadID, bead.BeadEvent{
				Kind:      "dangling-success-recovery",
				Summary:   "recovered dangling success: landed result_rev and closed bead",
				Body:      fmt.Sprintf("attempt_id=%s\nresult_rev=%s\nlanded_tip=%s\naction=auto_land_and_close", prior.AttemptID, prior.ResultRev, closeRev),
				Actor:     assignee,
				Source:    "ddx work",
				CreatedAt: t,
			})
			if cerr := store.CloseWithEvidence(beadID, prior.SessionID, closeRev); cerr != nil {
				return nil, fmt.Errorf("dangling-success recovery: CloseWithEvidence after land(%s): %w", beadID, cerr)
			}
			return &DanglingSuccessRecovery{
				Outcome:   danglingSuccessOutcomeClosed,
				AttemptID: prior.AttemptID,
				BaseRev:   prior.BaseRev,
				ResultRev: prior.ResultRev,
				SessionID: prior.SessionID,
			}, nil
		}
		if landRes != nil && landRes.Status == "preserved" {
			// Merge conflict or a post-merge build failure: the result_rev is
			// stale relative to HEAD. Mark it rejected so a fresh attempt can run
			// instead of closing the bead on a broken tip.
			reasonCode := "land_conflict"
			summary := "auto-rejected merge-conflicting dangling success for re-execution"
			if strings.Contains(landRes.Reason, "post-land gate") {
				reasonCode = "post_land_build"
				summary = "auto-rejected dangling success whose merge does not build"
			}
			payload["land_status"] = "preserved"
			payload["land_reason"] = landRes.Reason
			payload["action"] = "reject_stale_for_reexec"
			if emit != nil {
				emit("bead.dangling_success_rejected_for_reexec", payload)
			}
			appendDanglingSuccessEvent(store, beadID, bead.BeadEvent{
				Kind:      "preserved-result-rejected",
				Summary:   summary,
				Body:      fmt.Sprintf("result_rev=%s\nreason=%s\nland_reason=%s\naction=reject_stale_for_reexec", prior.ResultRev, reasonCode, landRes.Reason),
				Actor:     assignee,
				Source:    "ddx work",
				CreatedAt: t,
			})
			return nil, nil
		}
		if landErr != nil {
			payload["land_error"] = landErr.Error()
		}

		ref := PreserveRef(beadID, prior.BaseRev)
		if err := (&RealGitOps{}).UpdateRef(projectRoot, ref, prior.ResultRev); err == nil {
			payload["preserve_ref"] = ref
			payload["action"] = "preserve_and_park"
			// Best-effort: push the preserve ref so operators on other machines
			// can fetch the result_rev. Offline / network failure must not undo
			// local preserve or block parking (ddx-d9bf40c8).
			body := fmt.Sprintf("attempt_id=%s\nresult_rev=%s\npreserve_ref=%s", prior.AttemptID, prior.ResultRev, ref)
			if pushErr := pushPreserveRefToOrigin(projectRoot, ref); pushErr != nil {
				payload["pushed"] = false
				payload["push_error"] = pushErr.Error()
				body += fmt.Sprintf("\npushed=false\npush_error=%s", pushErr.Error())
			} else {
				payload["pushed"] = true
				body += "\npushed=true"
			}
			if emit != nil {
				emit("bead.dangling_success_preserved", payload)
			}
			appendDanglingSuccessEvent(store, beadID, bead.BeadEvent{
				Kind:      "dangling-success-preserved",
				Summary:   "successful detached result preserved for operator landing",
				Body:      body,
				Actor:     assignee,
				Source:    "ddx work",
				CreatedAt: t,
			})
			if err := parkDanglingSuccessForOperator(
				store,
				beadID,
				"successful result commit was preserved for manual landing",
				fmt.Sprintf("inspect %s and land or close the bead manually", ref),
				"successful detached result preserved for operator landing",
				t,
			); err != nil {
				return nil, fmt.Errorf("dangling-success recovery: ParkToProposed(%s): %w", beadID, err)
			}
			return &DanglingSuccessRecovery{
				Outcome:     danglingSuccessOutcomePreserved,
				AttemptID:   prior.AttemptID,
				BaseRev:     prior.BaseRev,
				ResultRev:   prior.ResultRev,
				PreserveRef: ref,
				SessionID:   prior.SessionID,
			}, nil
		} else {
			payload["failure_reason"] = fmt.Sprintf("failed to preserve successful result_rev under durable ref: %v", err)
		}
	} else {
		payload["failure_reason"] = "successful result_rev is not present in the local git object database"
	}

	failureReason, _ := payload["failure_reason"].(string)
	if emit != nil {
		emit("bead.dangling_success_operator_required", payload)
	}
	appendDanglingSuccessEvent(store, beadID, bead.BeadEvent{
		Kind:      "dangling-success-operator-required",
		Summary:   "successful detached result could not be landed automatically",
		Body:      fmt.Sprintf("attempt_id=%s\nresult_rev=%s\nfailure_reason=%s", prior.AttemptID, prior.ResultRev, failureReason),
		Actor:     assignee,
		Source:    "ddx work",
		CreatedAt: t,
	})
	if err := parkDanglingSuccessForOperator(
		store,
		beadID,
		"successful result commit could not be recovered automatically",
		fmt.Sprintf("recover or reconstruct result_rev %s from execution evidence before rerunning the bead", prior.ResultRev),
		"successful detached result requires operator recovery",
		t,
	); err != nil {
		return nil, fmt.Errorf("dangling-success recovery: ParkToProposed(%s): %w", beadID, err)
	}
	return &DanglingSuccessRecovery{
		Outcome:       danglingSuccessOutcomeOperatorRequired,
		AttemptID:     prior.AttemptID,
		BaseRev:       prior.BaseRev,
		ResultRev:     prior.ResultRev,
		FailureReason: failureReason,
		SessionID:     prior.SessionID,
	}, nil
}

// danglingSuccessPostLandCommand builds the Go packages touched by either side
// of a merge. An empty command means no Go files changed under a module.
func danglingSuccessPostLandCommand(wd, baseRev, resultRev string) []string {
	head := ""
	out, err := internalgit.Command(context.Background(), wd, "rev-parse", "HEAD").Output()
	if err == nil {
		head = strings.TrimSpace(string(out))
	}
	return postMergeBuildCommand(wd, baseRev, head, resultRev)
}

func postMergeBuildCommand(wd, baseRev, headRev, resultRev string) []string {
	modules := map[string]map[string]struct{}{}
	add := func(from, to string) {
		if from == "" || to == "" || from == to {
			return
		}
		for _, rel := range changedGoFiles(wd, from, to) {
			mod, pkg := goPackageForFile(wd, rel)
			if mod == "" || pkg == "" {
				continue
			}
			if modules[mod] == nil {
				modules[mod] = map[string]struct{}{}
			}
			modules[mod][pkg] = struct{}{}
		}
	}
	add(baseRev, resultRev)
	add(baseRev, headRev)
	if len(modules) == 0 {
		return nil
	}
	modNames := make([]string, 0, len(modules))
	for mod := range modules {
		modNames = append(modNames, mod)
	}
	sort.Strings(modNames)
	var script strings.Builder
	script.WriteString("export GOTOOLCHAIN=local")
	for _, mod := range modNames {
		pkgs := make([]string, 0, len(modules[mod]))
		for pkg := range modules[mod] {
			pkgs = append(pkgs, pkg)
		}
		sort.Strings(pkgs)
		script.WriteString(" && (cd ")
		script.WriteString(shellSingleQuote(mod))
		script.WriteString(" && go build")
		for _, pkg := range pkgs {
			script.WriteString(" ")
			script.WriteString(pkg)
		}
		script.WriteString(")")
	}
	return []string{"sh", "-c", script.String()}
}

func changedGoFiles(wd, from, to string) []string {
	out, err := internalgit.Command(context.Background(), wd, "diff", "--name-only", "--diff-filter=ACMRT", from, to).Output()
	if err != nil {
		return nil
	}
	var files []string
	for _, line := range strings.Split(string(out), "\n") {
		rel := strings.TrimSpace(line)
		if rel == "" || !strings.HasSuffix(rel, ".go") {
			continue
		}
		files = append(files, rel)
	}
	return files
}

func goPackageForFile(wd, rel string) (string, string) {
	dir := filepath.Dir(filepath.ToSlash(rel))
	if dir == "." {
		dir = ""
	}
	cur := dir
	for {
		modPath := filepath.Join(wd, cur, "go.mod")
		if st, err := os.Stat(modPath); err == nil && !st.IsDir() {
			pkg := "."
			if cur != dir {
				sub, err := filepath.Rel(cur, dir)
				if err != nil || sub == ".." || strings.HasPrefix(sub, ".."+string(filepath.Separator)) {
					return "", ""
				}
				if sub != "." {
					pkg = "./" + filepath.ToSlash(sub)
				}
			}
			mod := cur
			if mod == "" {
				mod = "."
			}
			return filepath.ToSlash(mod), pkg
		}
		if cur == "" {
			return "", ""
		}
		parent := filepath.Dir(cur)
		if parent == cur || parent == "." {
			cur = ""
			continue
		}
		cur = parent
	}
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
