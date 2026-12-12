---
ddx:
  id: AR-2026-12-11-queue-alignment
  authoring:
    home: repo
  depends_on:
    - product-vision
    - helix.prd
    - feature-registry
    - AR-2026-12-03-feature-trim
---
# Alignment Review — December queue and feature trim

**Date:** 2026-12-11
**Scope:** Fresh `origin/main` at `da1e52ad49`, 27 open or proposed beads, 10 open GitHub issues, 17 open pull requests, and trim §5.1.
**Primary authority:** Vision 2.4.0, PRD 4.4.0, the feature registry, and AR-2026-12-03.
**Method:** In-repo HELIX skill in align mode, with its missing catalog supplied by the published HELIX v0.26.0 release.

## Intent and evidence

DDx is a local, Git-backed operator tool for artifacts, beads, and bounded execution. DDx owns claim, isolation, gates, landing, and evidence. Fizeau owns provider execution. The server and browser are demoted. The operator explicitly retains the working document and graph read APIs for the next browser design.

## Findings

| Finding | Classification | Evidence | Impact | Suggested next step |
|---|---|---|---|---|
| Server stubs fail explicitly | INCOMPLETE | `e5a66ddb69` replaced old panics and queued writes with disabled responses, but SDL still exposes them | Clients still discover unsupported fields | Remove unsupported non-document fields and UI entry points |
| Document graph reads work | ALIGNED | `resolver_documents.go`, `resolver_graph.go`, `DocStale`, and `internal/docgraph` | Browser has a read foundation | Retain working read paths. Design candidates: `doc`, `docDeps`, `docDependents`, `docHistory`, `docDiff`, `search`. These formerly panicking resolvers now return errors. |
| Attempt isolation and deadlines | ALIGNED for the reviewed paths | Slot-pool and wall-clock regression tests below; `3a80c02b1c` handles inode pressure, `476c20088f` attributes leftover processes, `e3c7628aca` rejects dangling unbuildable landings | Previously reported defects have landed evidence | Validate the remaining safety and performance gaps below |
| Execution ownership | DIVERGENT | `cli/internal/agent` retains the orchestration and cleanup machinery. Post-attempt triage calls a separate provider hook directly. | A completed attempt can still leave the worker occupied during classification | Bound and surface triage. Structural consolidation is §5.4. |
| Release | BLOCKED | [Release run 48708333274](https://github.com/DocumentDrivenDX/ddx/actions/runs/48708333274) failed Playwright browser installation on Ubuntu 26.04 and separate Go reaper tests | No alpha166 publication | `03deb6d490` and `da1e52ad49` pin Ubuntu 24.04. Verify them with the frontend fixes and `c2663bdd57` reaper fixture fix. |
| July recovery program | STALE_PLAN | Superseded phase plans and no exit evidence | The trim governs current work | Keep as historical evidence |
| Hot-path runtime headroom | INCOMPLETE | `684fe83ecf` measures the gate; 480-second cold result still needs evidence | Slow suites obstruct reliability fixes | Run one isolated cold gate and use timings to target any remaining bottleneck |

Since December 3, the changes also include the demo cast retry in `59d39660c3`, cross-mode tracker auto-commit coverage in `a202f794ec`, removal of stale MCP references in `a433cd4b6a`, and tracker archive and close-event maintenance. The vision, PRD, and registry scope remain the December 3 revisions.

## Tracker triage

Code and test names identify landed evidence. Runtime verification is pending where stated.

| Bead | Starting state | Disposition and evidence |
|---|---|---|
| ddx-019fcd4e | Proposed | Duplicate of ddx-20ba3464's repository identity acceptance criteria. |
| ddx-0a1b99dd | Proposed | Duplicate of ddx-32caf243. `TestAttemptWorkspaceReuseTelemetryUsesSamePayloadShapeForReuseAndColdStart` covers its separate shape check. |
| ddx-0db70a1c | Open | Still needed. Broad agent/config validation was interrupted. Run as part of the full gate. |
| ddx-0e429336 | Open | Already implemented. `TestReusableAttemptWorkspaceScrubsCrossBeadState` and `TestReusableAttemptWorkspaceFailsIntegrityCheckWhenScrubIncomplete`. |
| ddx-0e98c799 | Proposed | Already implemented in `4d3f979288`. `TestExecuteBeadDisabledWorkspaceReuseKeepsPerAttemptWorkspaces`. |
| ddx-1436e204 | Open | Already implemented. `TestAttemptWorkspaceReuseTelemetryRecordsHitsMissesAndSavingsPayload`. |
| ddx-1766b79f | Proposed | Duplicate of ddx-388ca2af's local-clone sequential reuse slice. |
| ddx-20ba3464 | Open | Still needed for explicit on-disk repository identity mismatch coverage. `TestReusableAttemptWorkspaceQuarantinesFailedIntegrityCheck` covers quarantine. |
| ddx-20e2148b | Open | Implemented on the task branch. `e1af6e34d1` shares Go cache paths across TestMain and nested runner homes. Focused tests pending. |
| ddx-23dbbcee | Open | Already implemented. `TestAttemptWorkspaceReuseCombinedTelemetryReusedEventName` and the equivalent payload-shape test. |
| ddx-28e969b1 | Open | Already implemented. `TestExecuteBeadReleasesHealthySlotInsteadOfDeleting` and `TestExecuteBeadPreservationBranchesDoNotReleaseReusableSlot`. |
| ddx-2a6ecafa | Open | Already implemented in `97a148e6c7`. `TestWorkInterrupt_InFlightAttemptUnclaimsBead` uses private fixture roots. |
| ddx-2afca9c9 | Open | Duplicate of ddx-a819bece's identical 480-second target. `684fe83ecf` supplies the timing guard. |
| ddx-2d30673f | Open | Already implemented. `TestAttemptWorkspaceReuseTelemetryHelpersDoNotLeakProcesses` plus success and failure double-count tests. |
| ddx-2d76a4bb | Open | Still needed. `runPostAttemptTriage` calls the hook with the loop context and no separate deadline. |
| ddx-31f745cd | Open | Outside current scope. July comparison study is superseded and requires paid agent execution. |
| ddx-32caf243 | Open | Already implemented. `TestAttemptWorkspaceReuseTelemetryRecordsHitsMissesAndSavingsPayload` covers hit, miss, and savings fields. |
| ddx-3452fd6d | Open | Outside current scope. Generic store backend relocation includes Axon and external providers, deferred under FEAT-028. Local claim safety still belongs to FEAT-004. |
| ddx-363e875f | Proposed | Duplicate of ddx-43b6b5fe, including the spec citations. |
| ddx-388ca2af | Open | Still needed. Slot pool and reusable cleanup exist. Verify end-to-end local clone reuse and Rust target preservation under the documented boundaries. |
| ddx-39b8b2fd | Open | Implemented on the task branch in `e3ee9fd2e6`. DDx is the default, and explicit manifest entries can require other skills. Focused tests pending. |
| ddx-43b6b5fe | Open | Still needed for the full gate and outstanding spec citations. `TestModeMatrix_BehavesIdenticallyAcrossModes` and `TestModeMatrix_AutoCommitRouting` are landed. |
| ddx-43ff3705 | Open | Still needed until the production probe and activation evidence are verified. `TestExecuteBeadLoopReleasesServerUnavailableWhenProbeHealthy` injects the probe, so it does not prove the production HTTP contract. |
| ddx-45ea2e36 | Open | Already implemented. `TestWorkAttemptWallClock_PopulatedRouteCannotEvadeDeadline`. |
| ddx-a150818f | Open | Already implemented in `59d39660c3`. Retries short captures and skips repeated near-empty casts before agg. |
| ddx-a819bece | Open | Still needed. Prove cold runtime at or below 480 seconds with the same 600-second gate. |
| ddx-ecd0bba0 | Proposed | Duplicate of ddx-2a6ecafa. Its broad test gate is part of the shared remaining validation. |

## GitHub issue triage

| Issue | Disposition and next action |
|---|---|
| [#62](https://github.com/DocumentDrivenDX/ddx/issues/62) | Already fixed on main in `0e11aa9f`, which removed the legacy launcher requirement. Verify HELIX install against the next release artifact. |
| [#60](https://github.com/DocumentDrivenDX/ddx/issues/60) | Retain as a boundary question. Fizeau should classify structured quota exhaustion. Confirm DDx consumes the resulting outcome without adding a Claude response parser. |
| [#24](https://github.com/DocumentDrivenDX/ddx/issues/24) | Stale README and withdrawn workflow flag. Current README uses `ddx init` and explicit plugin installation. |
| [#23](https://github.com/DocumentDrivenDX/ddx/issues/23) | Outside trimmed scope. Standalone patterns command is absent from FEAT-001's kept surface and the current README. |
| [#22](https://github.com/DocumentDrivenDX/ddx/issues/22) | Outside trimmed scope. Standalone templates command is absent from FEAT-001's kept surface and the current README. |
| [#20](https://github.com/DocumentDrivenDX/ddx/issues/20) | Superseded by current init and lazy plugin resolution. See `TestInitProject_LeavesPluginsForLazyResolution`. |
| [#14](https://github.com/DocumentDrivenDX/ddx/issues/14) | Source install delegates to `install.sh --from-build`. Verify it with an empty user install path on the supported host. |
| [#13](https://github.com/DocumentDrivenDX/ddx/issues/13) | Stale tap URL. Current README points to the canonical installer. |
| [#12](https://github.com/DocumentDrivenDX/ddx/issues/12) | Stale owner in the raw installer URL. The README uses DocumentDrivenDX. |
| [#11](https://github.com/DocumentDrivenDX/ddx/issues/11) | Current README orders install before use. Historical setup-guide URL needs no command change. |

## GitHub pull request triage

| PR | What it needs |
|---|---|
| [#59](https://github.com/DocumentDrivenDX/ddx/pull/59) | Superseded. Main pins x/tools 0.47.0, above this proposal’s 0.45.0. |
| [#58](https://github.com/DocumentDrivenDX/ddx/pull/58) | Superseded. Main pins x/text 0.40.0, above 0.37.0. |
| [#57](https://github.com/DocumentDrivenDX/ddx/pull/57) | Superseded. Main pins x/sys 0.47.0, above 0.44.0. |
| [#56](https://github.com/DocumentDrivenDX/ddx/pull/56) | Superseded. Main pins Tailscale 1.102.4, above 1.98.3. Its server role is demoted. |
| [#55](https://github.com/DocumentDrivenDX/ddx/pull/55) | Coordinate gqlparser with #54 and the regenerated §5.1 schema. |
| [#54](https://github.com/DocumentDrivenDX/ddx/pull/54) | Rebase the proposal mechanically against the current generated schema and validate generator output. |
| [#53](https://github.com/DocumentDrivenDX/ddx/pull/53) | Superseded. Main pins go-isatty 0.0.23, above 0.0.22. |
| [#51](https://github.com/DocumentDrivenDX/ddx/pull/51) | Reconcile routing references with the newer Fizeau authority and current document paths. |
| [#42](https://github.com/DocumentDrivenDX/ddx/pull/42) | Refresh frontend and website lockfile comparisons. Separate release blockers from routine updates. |
| [#41](https://github.com/DocumentDrivenDX/ddx/pull/41) | CI owner to review upload-artifact compatibility with #39. Workflow edits are outside this task. |
| [#39](https://github.com/DocumentDrivenDX/ddx/pull/39) | CI owner to review download-artifact compatibility with #41. |
| [#38](https://github.com/DocumentDrivenDX/ddx/pull/38) | Still applicable, routine dependency work. Main pins 1.18.0, and the PR proposes 1.19.0. Verify output with color disabled. |
| [#37](https://github.com/DocumentDrivenDX/ddx/pull/37) | Partly landed. Main has both checkout v4 and v6 references. CI owner should identify which v4 callers remain applicable. |
| [#35](https://github.com/DocumentDrivenDX/ddx/pull/35) | Already on main. Cobra is pinned to 1.10.2. |
| [#34](https://github.com/DocumentDrivenDX/ddx/pull/34) | Superseded. Main pins x/crypto 0.54.0, above 0.45.0. |
| [#27](https://github.com/DocumentDrivenDX/ddx/pull/27) | CI owner to verify current CodeQL pins, compatibility, and security job. |
| [#17](https://github.com/DocumentDrivenDX/ddx/pull/17) | CI owner to compare current setup-go pins and confirm Go 1.27 runner support. |

## Ranked remaining work

1. Finish the Playwright release repair, then run the Playwright and Go release gates on a build host.
2. Remove unsupported GraphQL fields and UI entry points in trim §5.1. Preserve the document browser design candidates above.
3. Close the attempt correctness gaps in ddx-20ba3464, ddx-2d76a4bb, and ddx-43ff3705.
4. Fix isolated runner home/cache behavior in ddx-20e2148b before running broad validation.
5. Verify reuse and runtime measurement for ddx-388ca2af, ddx-0db70a1c, and ddx-a819bece.
6. Finish the mode matrix citations and targeted doctor behavior in ddx-43b6b5fe and ddx-39b8b2fd.

## Scope limits

The July study, new storage/backend surfaces, and trim §5.2–4 remain outside this pass. §5.2 would remove or quarantine federation call sites, managed-node UI routes, and evaluation record writing. §5.3 would remove or deprecate the parallel update command. §5.4 would consolidate execution ownership and retire redundant cleanup reapers and provider text classifiers. Bragi's build capacity was reassigned, so heavy gates and GraphQL generation need another host.

## Implementation and release handoff

The task branch closes 18 beads and retains nine open. The HTTP health-only recovery and isolated runner homes are implemented locally and remain open pending Go execution. The slot and mode matrix parent beads remain open after undoing automatic closure on the task branch.

The checksum-verified alpha164 tracker binary followed the linked worktree to the primary bragi checkout. Its tracker-only commands committed to **local** main in `da1e52ad49..9faf7f95c7`. The tracker snapshot was brought into the task branch, and the two parent beads were reopened through DDx in a standalone clone. Local main still points to the unintended commits. Remote main was not updated.

The original tag run failed browser installation. A [later run on Ubuntu 24.04](https://github.com/DocumentDrivenDX/ddx/actions/runs/48711751660) passed Test Release and reached Playwright, where 240 tests passed, 10 skipped, and 17 failed. The seven committed frontend files cover status selectors, worker locator and fixture shape, dark contrast, detail-header overflow, and palette reopen behavior. The command palette fix uses the capture listener already installed in the document. The draft detail loader was rejected because GraphQL cannot return its unrequested hierarchy field, and `beadClose` has no cascade contract. The cascade assertion remains. Resolve that real capability gap with an explicit product decision before cutting a release. The original tag still points to the prior source.

The server palette no longer suggests `realign-specs` or `run-checks`. Schema withdrawal still needs `beadDepTree`, `health`, `ready`, `metricsSummary`, `metricsCost`, `metricsCycleTime`, `metricsRework`, `comparisonDispatch`, and `artifactRegenerate` removed from the schema, generated code, and resolver tests. Retain working worker dispatch and the document and graph surfaces listed above.

### Verification on a build host

The [stranded history follow-up](AR-2026-12-12-stranded-history.md) records subsequent implementations, the consolidated build-host commands, and pending validation. Bragi verification for this pass was limited to Go installation and version, formatting, patch inspection, diff checks, tracker outcome, and contrast calculation. Contrast measured 5.60:1 and 5.10:1 on the two reported surfaces.
