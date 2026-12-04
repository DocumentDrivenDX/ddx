---
ddx:
  authoring:
    home: repo
  id: AR-2026-12-03-feature-trim
  status: reviewed
  depends_on:
    - product-vision
    - helix.prd
    - AR-2026-07-13-vision-vs-reality
    - IP-2026-07-13-phase0-stop-self-harm
    - IP-2026-07-13-phase1-lower-altitude
    - IP-2026-07-13-phase2-doc-truth
    - IP-2026-07-13-phase3-server-rebuild
---
# AR-2026-12-03: Feature Set vs What Works

## Review Scope

**Date:** 2026-12-03
**Scope:** Product vision → PRD → feature specs → the July recovery plans → the CLI and server that exist on `easel/conger` at `a2c59a7022` (last commit 2026-11-09).
**Question:** Which features are functional and useful enough to keep, and which should leave the active product so the implementation can be cleaned up?
**Method:** Authority first (vision 2.3.0, PRD 4.3.0, all 28 live feature specs), then the four 2026-07-13 phase plans, then the registered CLI, GraphQL resolvers, frontend routes, and non-test line counts. This pass did not re-mine attempt metrics and did not edit code.

## Intent and evidence

The desired behavior is the local CLI in vision 2.4.0 and PRD 4.4.0. HELIX
v0.26.0, released 2026-12-03, is the artifact standard. The in-repo helix
skill matches that release. The plugin lock is still 0.7.1, because the
cached plugin was not installed. This review's scope cut remains in force.
Required headings now cover the vision, PRD, features, registry, parking
lot, architecture, ADRs, designs, contracts, test plans, spikes, plans, and
metrics. Command catalogs remain inside feature bodies.

## Findings

| Finding | Classification | Evidence | Impact | Suggested next step |
|---------|----------------|----------|--------|----------------------|
| Active product is the local CLI | ALIGNED | Vision 2.4.0, PRD 4.4.0, feature registry | Scope cut is now the authority | Cleanup in §5 waits for the operator |
| Specs lacked v0.26 traceability | DIVERGENT | Feature template requires subsystem, `FR-n`, and cross-subsystem rationale | Specs could not be reconciled to the PRD | Done in this standards pass |
| Design and plan records lacked v0.26 headings | INCOMPLETE | ADR, solution, technical, contract, test-plan, and implementation-plan templates | A validator would reject the corpus | Done. New headings point at the existing record. They do not add decisions |
| Architecture still described a required server | DIVERGENT | `docs/helix/02-design/architecture.md` | The architecture contradicted PRD 4.4.0 | Done. The opening is the CLI, git, and Fizeau. Later server text is historical |
| Feature bodies still name exact commands | INCOMPLETE | HELIX `no_surface_leak` is blocking; PRD Open Questions | Feature specs still carry CLI surface | Move that surface to Contract artifacts only if the operator asks |
| July plans are not the schedule | STALE_PLAN | Phase frontmatters are `superseded` | Old work items must not be filed | None |
| Facade resolvers still ship | DIVERGENT | `resolver.go` panics; queued mutations | The UI can advertise work that does not run | §5 cleanup, after authorization |

## Scope limits or assumptions

Command catalogs already inside feature specs stay there until a Contract
exists. Deferred requirement bodies stay on disk and are not acceptance
criteria. The feature registry records that disposition.

## Open decisions

- Authorize the §5 cleanup, or leave the code until a later pass.
- Extract exact CLI surface into Contract artifacts, or leave it in the feature specs.

## 1. Where we are

The vision is still the right product. DDx is the local platform between Fizeau and a workflow tool: artifact library, bead tracker, and bounded execution (`ddx run`, `ddx try`, `ddx work`), with git as the store. HELIX owns methodology. Fizeau owns the agent session.

PRD 4.4.0 and the feature registry now describe that product. The long feature bodies still contain the older platform: server, website, online registry, multi-node dashboard, federation, managed nodes, evaluation UX, non-local storage, and a separate coordination feature. Those specs are demoted or deferred. None is stamped Complete.

The July 13 recovery program did not finish. Phase 0, Phase 1, Phase 2, and Phase 3 are `status: superseded` and none has an exit note. The structures those plans named as the cleanup are still missing: there is no `cli/internal/taskexec`, no `cli/internal/failclass`, and no `cli/internal/blob`. `ExecutionCleanupManager` is still the worktree owner. `cli/internal/agent/provider_failure.go` is still a text classifier. Since 2026-07-13 the branch has accumulated 10,596 commits, almost all execute-bead tracker noise, and the structural targets are unchanged. The last commit is 2026-11-09. The plans are stale as a schedule. The boundary they state (Fizeau owns the session, DDx owns the bead attempt) is still the authority.

Implementation mass, non-test Go lines:

| Area | Lines | Role in the vision |
|---|---:|---|
| `cli/internal/server` | 89,855 | Browse and remote access. Demoted. Mostly a second product. |
| `cli/internal/agent` | 56,820 | The execution loop, under a name the spec already calls legacy. |
| `cli/cmd` | 24,744 | The operator surface, including commands the spec retired and namespaces the spec requires that do not exist. |
| `cli/internal/bead` | 13,327 | The work-item store. This is the product. |
| `cli/internal/federation` | 1,470 | Hub-spoke fan-out. FEAT-026 is deferred. |

The useful core is beads, documents, and `run` / `try` / `work`. The server, the multi-node UI, federation, and the evaluation mutations are where the product pretends to do work it does not do.

## 2. Gap classification

| Layer | Class | Finding |
|---|---|---|
| Vision 2.4.0 | ALIGNED | Coherent. The six pain points and the Fizeau / DDx / HELIX table are the trim rule. |
| PRD 4.4.0 | ALIGNED | The active product is the CLI. Server, website, and UI are demoted. Success metrics are still unmeasured. |
| Feature corpus | INCOMPLETE | Headers match the PRD. Long bodies still describe withdrawn surfaces. Status text is not Complete. |
| Phase 0–3 plans | STALE_PLAN | No exit notes. Entry conditions (host quiescence, pinned CONTRACT-003 conformance, MET-003 pairs) were never recorded as met. Do not resume the four-phase program as written. |
| Bead tracker | INCOMPLETE | CRUD, deps, queue, evidence, and `ddx metrics` readers exist and are the right design. Claim liveness, lock ownership, and perf were the July defects; this pass did not re-prove they are fixed. |
| Execution loop | DIVERGENT | `run` / `try` / `work` exist and are the product. The unified `ddx runs` substrate does not (`newRunsCommand` is absent). Supervision is still the 57k-line `internal/agent` package, not the spec's `taskexec` boundary. |
| Server and UI | DIVERGENT | Real worker start/stop for kind `work` exists. Beside it, published resolvers panic or return `queued` and write a JSON file. The UI has 34 routes, including federation and per-node dashboards, ahead of single-node truth. |
| Recovery measurement | BLOCKED | Phase 0's plateau metric and Phase 1's 100-pair non-inferiority study have no exit evidence. Cleanup must not wait on that study. |

### Facades still shipped

These are the surfaces an operator can invoke that do not perform the advertised work. Paths are current at this review.

- `cli/internal/server/graphql/resolver.go:196-287` panics on `beadDepTree`, `docDeps`, `docDependents`, `docHistory`, `docDiff`, `doc`, `search`, `health`, `ready`, `metricsSummary`, `metricsCost`, `metricsCycleTime`, and `metricsRework`. The CLI equivalents of several of these exist.
- `resolver_feat008.go:67-71` answers `workerDispatch` kinds `realign-specs` and `run-checks` with state `queued` and no dispatcher call.
- `resolver_feat008.go:187-201` answers `comparisonDispatch` by writing `.ddx` JSON with state `queued`. Nothing executes the arms.
- `resolver_artifacts_mutation.go:47-64` answers `artifactRegenerate` the same way: a queued record, no generation. The PRD names this the first server write surface.

`ddx work` kind `work` does call `DispatchWorker`. The damage is the neighboring mutations that look identical and do nothing.

### Spec / command contradictions

- FEAT-001 marks `ddx update` removed. `command_factory.go:631` still registers it, and `command_factory_commands.go:106-129` implements "update shipped skills and installed plugins."
- FEAT-001 withdraws `ddx runs`, `ddx tries`, and `ddx work workers`. No command constructor for those namespaces exists, and none should be added.
- FEAT-009 requires a fetched registry and `ddx plugin uninstall` / `upgrade`. The spec's own status line says the registry is a hardcoded list and those subcommands are absent.
- FEAT-012's epic-branch contract (`ddx/epics`, epic landing gates) is still unimplemented. The useful git behavior (history, checkpoints, tracker commits) does not need it.
- FEAT-016 is stamped Not Started. `ddx metrics summary|cost|cycle-time|rework` is a real reader over `cli/internal/processmetrics`. The GraphQL copies of those queries panic.
- FEAT-026 is stamped Frame. `cli/internal/federation` already fans out and forwards.
- FEAT-018 is stamped Not Started while plugins install and skills resolve.

## 3. Feature disposition

The trim rule is the vision's own boundary. A feature stays when a single operator can use it today to keep artifacts, beads, and bounded attempts coherent, and when deleting it would remove that capability. A feature goes when it is a second product, a facade, or a scale-out design (many machines, non-local databases, hub-and-spoke) that the local tool does not need.

### Keep and clean

These match the vision and have a working command or package. Cleaning means shrinking them to the behavior below, not rewriting them.

| Spec | What stays | What leaves this spec |
|---|---|---|
| FEAT-004 Beads | CRUD, deps, ready/blocked, claim, evidence, import/export, JSONL store | Axon / non-local backends (that is FEAT-028). Perf and lock work stays as cleanup, not as a new feature. |
| FEAT-005 Artifacts | Sidecar identity, check-in/check-out | Server-side `artifactRegenerate` until it actually runs a Fizeau session. |
| FEAT-006 / FEAT-010 Execution | `ddx run`, `ddx try`, `ddx work` as the only execution verbs. Fizeau runs the session. DDx claims, isolates, gates, lands, records. | Text classifiers, the second and third cleanup reapers, and any command namespace that has no store. Build `ddx runs` only after one on-disk record exists. Until then, stop specifying it. |
| FEAT-007 Doc graph | `ddx doc` graph, stale, deps, history, diff | GraphQL resolvers that panic. CLI is the contract. |
| FEAT-011 Skills | The one `ddx` skill and `ddx skills check` | Extra skill trees and workflow shapes compiled into Go. |
| FEAT-012 Git | Auto-commit of managed files, doc history, checkpoints | The epic-branch contract. Delete those requirements from the spec. |
| FEAT-015 Install | `ddx init`, `ddx upgrade` for the binary, project-local plugin install | Machine-wide opinions and a second install path. |
| FEAT-022 Evidence caps | The size invariants and their lint | Nothing. This stays as the pattern for every other invariant. |
| FEAT-023 Sync | `ddx sync` for the managed-file allowlist | Any sync of `.ddx/executions/`. |
| FEAT-027 Prose | `ddx doc prose` on governing docs | A general writing product. |
| FEAT-001 CLI | The commands that belong to the rows above, plus `doctor`, `config`, `status`, `log`, `jq` | `ddx update` (fold into `upgrade` / `plugin` / `init --force` as the spec already says). Phantom `runs` / `tries` namespaces. |

FEAT-014 (usage and cost) stays only as fields DDx stores from Fizeau's public result and shows on a run. DDx does not price models, pick routes, or escalate power from substrings. `cli/internal/escalation` is cleanup, not a feature.

FEAT-016's CLI (`ddx metrics`) stays as a read-only report over beads and session records. The spec stamp is wrong and should say that this reader exists. The GraphQL copies should be removed until they call the same reader. No new metric product.

### Demote

Useful later. Not part of making the core trustworthy. Leave the specs, mark them deferred, and do not add behavior.

| Spec | Why it waits |
|---|---|
| FEAT-002 Server | A read API over the local store is a reasonable P1. Worker supervision, MCP expansion, and "100% of state over HTTP" are not. Phase 3's own resting state was "the server stays an observer." Take that resting state. |
| FEAT-008 Web UI | Browse beads, docs, and runs for one project after the server tells the truth. The current 34-route SPA, with mocked Playwright gates, is ahead of the API. |
| FEAT-003 Website | Promotion. It does not gate the CLI. P0 in the PRD is the wrong priority. |
| FEAT-009 Registry | Keep `ddx plugin install` for a known plugin (HELIX) from a local path or a single known source. Delete the online multi-registry requirements until a second real package exists. |
| FEAT-018 Plugin API stability | Document the install layout that already works. A compatibility promise is pointless while the surface is still moving. |
| FEAT-020 Node registry | Keep a single-machine project list only if the demoted server needs it. The coordinator story is FEAT-021's dependency, and FEAT-021 is cut. |

### Cut from the active set

These are not required by the vision's six pain points. Their code is either a facade, a frame-only design with premature implementation, or a scale-out bet.

| Spec | Evidence | Cut means |
|---|---|---|
| FEAT-013 Multi-agent coordination | Status Framing. The real requirement is safe concurrent claims, which is FEAT-004 / FEAT-010. | Retire the spec. Do not write a new coordination subsystem. |
| FEAT-019 Evaluation UX | Compare / replay / benchmark skills already exist. `comparisonDispatch` persists `queued` and returns. | Delete the mutation, the record directory, and the UI drill-down. Keep the skills as compositions of `ddx run`. |
| FEAT-021 Multi-node dashboard | Routes under `src/routes/nodes/[nodeId]/...` and a federation page. Depends on a server that is not yet honest about one node. | Remove the node URL grammar from the active PRD. Single-project pages, if any UI remains, live under FEAT-008. |
| FEAT-026 Federation | Spec is Frame. Package already does handshake, fan-out, and write forwarding (`cli/internal/federation`). | Stop. Delete or quarantine the package and `src/routes/federation/`. A second machine is not the current user. |
| FEAT-028 Storage abstractions | Motivating backends are Unity Catalog and Lakebase. `cli/internal/blob` does not exist. Local files are the vision ("Not a database"). | Retire the feature. Local atomic writes are an implementation rule, not a product. |
| FEAT-029 Managed nodes | Status Frame. No node-agent package. ADR-028 is the design. | Retire with federation. |

FEAT-012's epic requirements are cut content inside a kept spec, not a separate feature. Same for FEAT-001's `ddx runs` / `ddx tries` / `ddx work workers` requirements until a store exists.

## 4. Content migration ledger

Nothing was deleted from a feature spec in this pass. The destination of each cut is this report plus a later PRD amendment. Follow-up is the evolve pass in §6. Tracker IDs are intentionally absent: this review did not file beads.

| Source | Content unit | Classification | Destination | Content to add | Template fit | Destination risks | Follow-up |
|---|---|---|---|---|---|---|---|
| `docs/helix/01-frame/prd.md` Summary and P0 list | Server, website, online registry, 100% HTTP coverage, and delivery metrics as Must Have | split | PRD non-goals and a Deferred section; this report §3 | P0 is workspace, artifacts, beads, `run`/`try`/`work`, git sync, one skill. Server read API, website, and plugin install of a known package are P1 or deferred. | PRD Goals / Non-Goals. Blocking check: a P0 item needs a working command. | A P0 row with no command fails the PRD's own "concrete contracts live in features" rule if the feature is also cut. | Evolve the PRD. Do not start deleting Go until that amendment is accepted. |
| `prd.md` (omission) and FEAT-022, FEAT-023 | Evidence caps; `ddx sync` | keep | Stay in their feature specs. Add one sentence each to the PRD capability list. | "FEAT-022 caps evidence size. FEAT-023 syncs the managed-file allowlist." | PRD Summary list. | None if the sentences stay at capability level. | Same PRD amend. |
| FEAT-026, FEAT-029, ADR-007, ADR-028, ADR-029 | Hub-spoke federation and managed-node control | move | `docs/helix/06-iterate/` deferred note, or a single `docs/helix/01-frame/deferred/` stub that says "not in the active product." Specs stay on disk so the design is not lost. | One paragraph: local-first, one machine, no hub. Revisit only after `ddx try` / `ddx work` land work without DDx-caused failure. | Feature status `Deferred`, not `Frame`. Frame reads as "next to build." | Leaving them `Frame` will cause another implementation pass. ADR-029's unimplemented lease must be marked deferred with them. | Evolve status lines. Quarantine `cli/internal/federation` only after the status change. |
| FEAT-028 | Five storage interfaces and non-local backends | delete | Non-goals of the PRD ("files in git"). Atomic local writes stay an unwritten implementation rule inside FEAT-004 / FEAT-010, not a feature. | PRD non-goal already says DDx is not a storage backend. Point FEAT-028 at that sentence and stamp Deferred. | PRD Non-Goals. | A future server deploy will re-open this. That is acceptable. | Do not create `cli/internal/blob` to satisfy the spec. |
| FEAT-019, SD-023 | Comparison, grade, replay, and benchmark as product UX | split | Skills (`compare-prompts`, `replay-bead`, `benchmark-suite`) keep the workflow. Go mutation and UI views go. | FEAT-019 status: Deferred. The skills are the feature. | Skill docs, not a FEAT. | SD-023 still reads as an engine to build. Stamp it superseded by the skills. | Delete `ComparisonDispatch` in the cleanup pass. |
| FEAT-021, SD-019, SD-020, SD-021 | Node URL grammar and multi-machine topology | move | Deferred with FEAT-026. FEAT-008, if kept at all, is one project. | "Bookmarkable URLs are `/projects/:id/...` on one machine, and only after the read API is real." | FEAT-008 overview, after demotion. | FEAT-008 is 1,000+ lines and will fight the shrink. Amend the overview first; do not edit the requirement body in the same commit as code deletion. | UI route deletion is cleanup, after the spec amendment. |
| FEAT-013, SD-013 | Multi-agent and multi-machine coordination as its own feature | delete | FEAT-004 claim rules and FEAT-010 worktree isolation already own the real requirement. | One sentence in FEAT-010: concurrent workers are safe when claims and locks hold. No separate feature. | FEAT-010 overview. | FEAT-013's "supervisor side channel" is HELIX, and copying it into FEAT-010 would violate the platform boundary. | Retire FEAT-013. Do not port its requirements wholesale. |
| FEAT-001 requirements 21a–21c and FEAT-010 "one substrate" | `ddx runs`, `ddx tries`, `ddx work workers` | decision-needed | Either a short design that names the one directory layout, or a deletion of the requirements. | Recommended content: delete the namespaces from the active spec until one record layout exists. Evidence stays in `.ddx/executions/<attempt-id>/`. | FEAT-010 layer table. | Deleting the requirement without deleting UI routes that link to `runs/:runId` leaves the UI specifying a store the CLI denies. Cut both together. | Operator confirms the recommendation before the evolve edit. |
| FEAT-012 epic-branch requirements | `ddx/epics` naming, epic merge gates | delete | Nowhere. Epics are a workflow concern. | Remove those acceptance criteria from FEAT-012. | FEAT-012 requirements. | Status line already admits zero implementation. | Spec edit only. |
| FEAT-009 registry fetch, cache, uninstall, upgrade | Online library platform | split | Keep project-local `ddx plugin install` on FEAT-015. | FEAT-009 status Deferred. FEAT-015 owns install. | FEAT-015. | `ddx update` still implements a parallel updater. Cleanup must delete that command in the same window as the spec edit. | Command deletion is the cleanup pass. |
| Phase 0–3 plans | Four-phase recovery program as the active plan | move | This report §5. Plans remain historical. | "The boundary decision stands. The work breakdown does not. No exit note was ever appended." | Alignment review, not a new implementation plan. | Someone will file the old WBs again if the plans still read as active. Their status should become `superseded` in the evolve pass. | Evolve the four plan frontmatters. |

## 5. What cleanup is, after the cut

Cleanup is deletion and concentration, in this order. It is not a new feature and it is not Phase 1's typed-boundary program.

1. **Stop advertising work that does not run.** Remove the panicking resolvers, `realign-specs`, `run-checks`, `comparisonDispatch`, and the queued `artifactRegenerate` from the schema and the UI together.
2. **Delete the cut packages' call sites.** Federation fan-out, managed-node designs' UI routes, and the evaluation record writer. Quarantine is acceptable if deletion is large; a dead package left registered in the server is not.
3. **Make the CLI match FEAT-001's kept rows.** Remove `ddx update` or make it a thin alias with a deprecation error. Do not add `ddx runs` in this pass.
4. **Give execution one owner.** New work goes through one package that claims, runs Fizeau, gates, and lands. `provider_failure.go`-style substring tables and extra reapers get deleted as that owner absorbs their only real jobs (record the Fizeau outcome, reap DDx worktrees). This is the July altitude decision, applied by deletion. It does not wait on a 100-pair study.
5. **Leave the bead store's format alone.** It is the part that already matches the vision.

Out of scope for that cleanup: website copy, prose style, a new metrics design, plugin schema versioning, and any non-local database.

## 6. Follow-up

Every non-aligned gap above is covered by one of these. None is filed.

| Gap | Class | Next action |
|---|---|---|
| PRD P0 wider than the working product; five specs unnamed | DIVERGENT | Done in PRD 4.4.0 (2026-12-03). |
| FEAT-013, 019, 021, 026, 028, 029 still look buildable | DIVERGENT | Done. Those specs, plus FEAT-009 and FEAT-018, are Deferred. FEAT-002, FEAT-003, FEAT-008, and FEAT-020 are Demoted. SD-013, SD-019, SD-020, SD-021, SD-023, ADR-007, ADR-028, and ADR-029 are Superseded. |
| Phase 0–3 still look runnable | STALE_PLAN | Done. The four plan frontmatters are `superseded`. The Fizeau/DDx boundary text remains. |
| `ddx runs` required but unbuilt | decision-needed | Done with the recommended cut. Vision 2.4.0, PRD 4.4.0, FEAT-001, and FEAT-010 withdraw the namespaces. Evidence stays in `.ddx/executions/<attempt-id>/`. |
| Facades and premature packages | DIVERGENT | Open. One cleanup implementation plan, sequenced as §5. The PRD amendment does not authorize it. |
| Execution supervision still text-scraped | DIVERGENT | Open. Item 4 of §5. The scope amendment now names the contract to match. |
| July metrics (plateau, MET-003) | BLOCKED | Still blocked. Do not block the cleanup on them. MET-001 and MET-002 now have the v0.26 headings. No last-verified date was invented. |
| Artifact headings behind HELIX v0.26.0 | INCOMPLETE | Done for the governed corpus. The in-repo helix skill matches v0.26.0. Plugin lock 0.7.1 was not bumped. User stories remain inside feature specs. Exact CLI catalogs remain there too. |

**Next HELIX action:** the cleanup in §5, after the operator accepts this scope cut. That pass deletes facade commands and resolvers. It does not add features. This review did not file tracker work.
