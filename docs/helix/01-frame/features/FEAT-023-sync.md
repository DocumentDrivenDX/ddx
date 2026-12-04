---
ddx:
  id: FEAT-023
  authoring:
    home: repo
  depends_on:
    - helix.prd
    - FEAT-001
    - FEAT-004
    - FEAT-010
---
# Feature Specification: Multi-Machine Sync

**ID:** FEAT-023
**Status:** In Progress (downgraded from Implemented for missing WB-1 verification evidence, not a code regression)
**Priority:** P1
**Owner:** DDx Team

**Covered PRD Subsystem(s)**: Managed-file sync
**Covered PRD Requirements**: FR-13
**Cross-Subsystem Rationale**: None — single subsystem.

**Restamp rationale (2026-08-24):** `cli/cmd/sync.go` and `cli/cmd/sync_test.go`
are real and cover every numbered acceptance criterion below (allowlist
enforcement, no destructive flags, stash-pop/double-push abort, doctor
surfacing). This document declares no `REQ-*` identifiers, though, so
spec-honesty's Complete-status coverage requirement falls back to one
Verification row per section heading — a mapping this document does not
carry. Downgraded per
`docs/helix/06-iterate/phase2-doc-truth-plan-2026-07-13.md` WB-2 rather than
left Complete without mechanical evidence.

## Overview

`ddx sync` is a first-class CLI command that synchronizes durable DDx-managed
files (`.ddx/beads.jsonl`, `.ddx/plugins/`) with `origin/main` in a single
canonical flow. Local `.ddx/executions/` evidence is never synchronized. The
command exists in both one-shot and watch (daemon)
modes and is constrained to never touch any path outside the DDx-managed
allowlist.

FEAT-023 is the designated home for origin-sync semantics that complement
FEAT-010's network-free drain boundary: `Land()` deliberately performs no
network I/O, and `ddx sync` is the operator-facing command that closes the
gap by fetching and pushing DDx-managed state on demand or on a watch interval.

Sync solves the multi-machine drift problem operators see when DDx is checked
out on more than one machine: workers churn `beads.jsonl` every few minutes
during work drains, the working tree is constantly dirty in tracked
paths, and manually pulling/stashing/popping/committing/pushing is friction
that gets skipped, causing tracker divergence.

## Problem Statement

**Current situation:** Operators with DDx on multiple machines manually run
the sequence `git fetch && git stash && git pull && git stash pop && git add
.ddx/beads.jsonl && git commit -m "tracker" && git push` (with execution
evidence variants) several times per session to keep tracker state aligned.
A 2026-04-29 dogfood session ran this flow ~6 times in ~3 hours.

**Pain points:**

- Manual sync is constant friction; missing a sync risks divergent tracker
  state between machines.
- No remote-only solution exists: cloud routines cannot touch a local
  working tree, and a server-side sync only helps if every endpoint is the
  server (DDx is per-project local).
- Operators forget to sync, then have to reconcile divergent
  `beads.jsonl` lines by hand.

**Desired outcome:** A single `ddx sync` keystroke (or zero, with
`--watch`) performs the canonical flow safely. Anything that cannot be
auto-resolved — stash-pop conflict, double push failure, divergent base —
aborts cleanly with a structured non-zero exit, writes a failure record,
and surfaces through `ddx doctor` so the operator notices without having
to remember to look.

## Scope

### In Scope

- `ddx sync` one-shot command running the canonical flow:
  1. `git fetch origin`
  2. Stash tracked dirty files in the DDx-managed allowlist (untracked
     additions are not stashed; merge does not touch them).
  3. `git merge origin/main` (no rebase — preserves execute-bead history
     per the project's standing merge policy).
  4. `git stash pop` if a stash was created.
  5. Commit DDx-managed dirty paths with structured messages:
     `.ddx/beads.jsonl` → `chore: tracker`;
     `.ddx/plugins/` → `chore: update ddx plugins`.
  6. `git push origin main`; on non-fast-forward, retry from step 1 once.
- `ddx sync --watch [--interval=15m]` running the same flow on an
  interval until interrupted. Local-only, foreground process; the operator
  is responsible for backgrounding.
- Strict allowlist enforcement: only `.ddx/beads.jsonl` and `.ddx/plugins/`
  are ever stashed, staged, or committed. `.ddx/executions/` is local attempt
  evidence outside the sync allowlist: visible or ignored evidence remains
  byte-identical on disk and absent from the index and history. Other unrelated
  dirty changes likewise survive untouched across the entire flow.
- No destructive flags: sync never invokes git with `--force`,
  `--no-verify`, `--hard`, or any other destructive option.
- Structured abort: when any step cannot be auto-resolved (stash-pop
  conflict, double push fail, fetch/merge failure), sync exits non-zero,
  writes `.ddx/sync-failure.json` containing timestamp and reason, and
  leaves the working tree in a state the operator can inspect.
- Doctor integration: `ddx doctor` reads `.ddx/sync-failure.json` (when
  present) and reports a `sync_aborted` diagnostic with timestamp, reason,
  and remediation steps.
- Cross-platform: works on macOS and Linux. No symlinks, no shell-isms;
  implemented in Go using the existing `cli/internal/git` shell-out
  helpers.

### Out of Scope

- Conflict resolution beyond stash-pop (the preserved-iteration problem
  is tracked separately in ddx-0097af14).
- Sync of paths outside the DDx-managed allowlist — by design, sync
  never touches user code.
- Multi-remote sync. v1 supports a single `origin` only.
- Server-loop integration: when ddx-server runs continuously per-project,
  it can call `ddx sync` as part of its loop. The hook is not part of v1
  but the command is designed to be re-entrant and safe for that use.

## Acceptance Criteria

1. `ddx sync` exists and runs the canonical flow described above.
2. `ddx sync --watch [--interval=15m]` runs the flow on the configured
   interval until killed.
3. Both modes refuse to touch paths outside the durable DDx-managed allowlist
   (`.ddx/beads.jsonl`, `.ddx/plugins/`). Tests inject visible and ignored
   `.ddx/executions/` evidence plus unrelated dirty changes and prove all of
   them survive byte-identical, unstaged, and uncommitted.
4. Both modes never invoke git with `--force`, `--no-verify`, or any
   destructive flag. Verified by tests asserting on the captured shell
   args.
5. Stash-pop conflict and double push failure abort with a structured
   non-zero exit and write `.ddx/sync-failure.json`. Covered by tests
   using a fake git runner.
6. `ddx doctor` surfaces a recent sync failure as a `sync_aborted`
   diagnostic when `.ddx/sync-failure.json` is present.
7. Tests run green on macOS and Linux.

## Verification

Real evidence exists but is not yet mapped per WB-1: `cd cli && go test
./cmd/... -run TestSync` and `-run TestDoctor_SyncFailure` exercise every
acceptance criterion above (`TestSync_UnrelatedDirtyFilesUntouched`,
`TestSyncNeverStagesOrCommitsExecutionEvidence`,
`TestSync_NoForceOrNoVerifyFlags`, `TestSync_StashPopConflictAborts`,
`TestSync_DoublePushFailAborts`, `TestDoctor_SyncFailureSurfaced`,
`TestSync_WatchExitsOnContextCancel`). Evidence gap: with no `REQ-*`
identifiers declared, the spec-honesty analyzer's fallback section-anchor
inventory (Overview, Problem Statement, Scope, In Scope, Out of Scope,
Acceptance Criteria, Implementation Notes) has no per-anchor Verification
row, and AC7's cross-platform claim ("green on macOS and Linux") has no
single deterministic command evidence beyond the CI matrix. Building that
full mapping is out of this bead's scope (WB-2 restamp, not WB-1 lint-tool
work, and not a requirement-body rewrite).

## Implementation Notes

The command lives in `cli/cmd/sync.go` with tests in `cli/cmd/sync_test.go`.
Git invocations route through a `syncGitRunner` function type so tests can
inject a fake without spawning real git processes. The allowlist is encoded
as a package-level `ddxManagedPaths` slice; every status check, stash, add,
and commit references that slice rather than building paths ad hoc.

`ddx doctor` integration is via `checkSyncFailure(failurePath)` which reads
the JSON record (if any) and returns a `DiagnosticIssue` with remediation
guidance.

## Requirements

### Functional Requirements by Area

The normative behavior is the body above this heading. Where that body and the PRD disagree, the PRD 4.4.0 status and the covered FR win.

### Non-Functional Requirements

- **Performance**: `ddx bead ready`, `ddx doc stale`, and `ddx doctor` finish using only the local checkout, with no network round trip.
- **Security**: The feature must not widen who can change project files beyond the existing local operator.
- **Scalability**: One repository on one machine.
- **Reliability**: A failed operation must leave the previous tracker and evidence records readable.

## Edge Cases and Error Handling

- **Missing project state**: The command reports that DDx is not initialized instead of writing a partial record.
- **Deferred or demoted surface**: Callers do not treat this spec as P0 acceptance criteria. See the status line.

## Constraints and Assumptions

- HELIX v0.26.0 is the artifact standard this header follows.
- Exact command syntax already in this document stays here until a Contract artifact takes it. PRD 4.4.0 Open Questions records that move.



<!-- HELIX v0.26.0 required sections. The body above remains the record. -->

## Out of Scope

Work outside the status and the requirements above is out of scope. Deferred and demoted behavior is not an acceptance criterion.
