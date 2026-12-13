# Changelog

All notable changes to DDx are documented in this file.

## [Unreleased]

### Removed the DDx tracker

Projects that still use DDx's tracker can stay on the last published tracker
release, `v0.6.2-alpha164`. This release removes the tracker and its commands,
including its acceptance checks. It leaves existing settings, tracker files,
archives, and attachments on disk. Read committed records from Git history.
The release installs no tracking integration.

### Removed: DDx server and work loop

Before upgrading a host where the DDx background service is installed, run
`ddx server uninstall` with the old binary. After upgrading, follow the
[manual service removal steps](README.md#upgrading-from-a-release-with-the-server).
If the host has `.ddx/tsnet`, remove that node from the network.

The server, its web UI and the `worker`, `try`, `work` and `run` commands
were removed under ADR-031, along with `ddx doctor --apply` and
`ddx doctor --unjam`. Use `ddx doc browse` for documents and run agents directly.

### Removed DDx agent execution and reporting

DDx removed its agent runner, `exec`, `ac`, `metric`, `metrics`, `log`, `status`,
`sync`, `checkpoint`, `project`, `cleanup`, and `artifact regenerate`. Bead replay,
review, routing, metrics and `bead doctor --dangling` also went away. Run
agents and reviewers directly. Fizeau already runs agents, so this change
transfers no functionality to it. Use `ddx doc history`, `ddx doc diff` and
`ddx doc changed` for document history, and `ddx artifact check-in` and
`ddx artifact check-out` for external authoring.

Earlier settings, run records and worktrees remain on disk. To clean up by hand,
start in the main checkout and run `git worktree list --porcelain`. Check the
status of each old DDx worktree and save any changes you want to keep. When
an old worktree is clean and idle, remove it with `git worktree remove -- <path>`.
Use `git worktree prune --dry-run` to preview stale records for missing
directories before running `git worktree prune`.

Look for leftover scratch folders in the former `DDX_EXEC_WT_DIR` or
`executions.temp_worktree_root` location and its parent. The default was
the user cache under `ddx/exec-wt` (`~/Library/Caches/ddx/exec-wt` on macOS
and usually `~/.cache/ddx/exec-wt` on Linux), with a fallback under the system
temp directory at `ddx-exec-wt`. Inspect sibling `ddx-*` scratch directories
individually. Delete only confirmed idle scratch after checking for work you
want to keep. Historical run records may still be under `.ddx/executions` or
`.ddx/runs`.

`ddx doctor --fix` used to unset incorrect repo-local `core.bare`,
`core.worktree` and `core.hooksPath` values. Inspect those settings in the
affected repository:

```sh
git config --local --show-origin --get core.bare
git config --local --show-origin --get core.worktree
git config --local --show-origin --get-all core.hooksPath
```

If `core.bare=true` is wrong for a regular checkout, use
`git config --local --unset core.bare`. If `core.worktree` incorrectly
redirects the checkout, use `git config --local --unset core.worktree`.
If a stray local hooks override points to stale hooks, use
`git config --local --unset-all core.hooksPath`. Reinstall the intended hooks
with your project's hook installer. Keep deliberate settings.

### Fixed: demo recordings that exit before they produce frames

`scripts/demos/cast-guard.sh` retries an asciinema cast whose output events total under 64 bytes. The render step skips a cast that stays under that floor instead of failing the whole demos workflow.

### Fixed: scratch cleanup when free inodes are scarce

Before a claim, a temp root under the inode high-water mark reclaims `ddx-home-*`, `ddx-fixture-bin-*`, and `ddx-provider-shim-*` directories older than two minutes. Other scratch and registered worktrees keep the six-hour age. If the hard inode minimum is still not free, the worker reports `resource_exhausted` and does not claim.

### Fixed: a preserved land whose merge does not build

A dangling-success merge runs `go build` on the Go packages changed between the base and the result. A build failure drops the merge tip, records `post_land_build`, and does not close the bead.

### Fixed: leftover worktree processes whose cwd cannot be read

On Linux, execution cleanup attributes a process to a worktree from an open file under that worktree when cwd-based attribution is empty.

### Fixed: package timing headroom

`cli/tools/test-timing` reports package elapsed time and can exit non-zero when a package exceeds its timeout headroom. The former headroom check targeted the since-removed agent package.

### Fixed: docs that advertised `ddx mcp` commands

Docs and the command-doc lint no longer tell operators to run `ddx mcp list` or `ddx mcp install`.

### Added: `ddx artifact check-in` / `check-out` for external-tool artifacts

The HELIX artifact schema defines `authoring.home: external-tool` with a
`checked-out` / `checked-in` cycle, but nothing produced the `checked-in`
state. DDx now does.

`ddx artifact check-in <artifact-id>` reads `ddx.authoring.export` — the
committed original exported from the authoring tool — converts it to Markdown,
and replaces the artifact's body with the result, preserving the frontmatter.
It sets `ddx.authoring.state: checked-in` and writes
`ddx.authoring.export_sha256`, a new field that makes "the body matches the
external document" verifiable rather than asserted.

`ddx artifact check-out <artifact-id>` sets `ddx.authoring.state: checked-out`
and leaves the body and `export` alone: the previous check-in remains as the
last known copy, as the schema requires.

`.pptx` is the first supported export format, ported from the deterministic
Python reference extractor: slides in numeric order, runs joined without a
separator (PowerPoint splits words mid-run), `<a:br>` line breaks, tables,
image alt text and speaker notes. Conversion is byte-for-byte deterministic so
committed renderings diff meaningfully. `.docx`, `.pdf` and others plug in
behind the `internal/docconvert.Converter` interface.

### Fixed: pin Fizeau v0.17.3 for claude-tui Stop-hook flush-race wait

DDx now consumes `github.com/easel/fizeau v0.17.3`. That release waits briefly
for Claude Code's final `stop_reason=end_turn` after the Stop hook so a
completed claude-tui turn is not failed closed with "no assistant final
event". Incomplete transcripts still fail closed after the grace window.

### Fixed: CI Validation and Test Release gates

Typed provider-connectivity classification, managed-worker test enablement,
and cleanup/setup-grace fixtures now match the current contracts so CI
Validation can get past `go test`. Missing execution temp roots are treated as
empty instead of failing cleanup.

### Fixed: transcript-incomplete harness failures fall back instead of parking

`ddx work` now classifies Fizeau claude-tui transcript-incomplete failures
(`no assistant final event` and sibling harness-stream diagnostics) as
`provider_harness_unavailable`. Unpinned workers fall back to another route
instead of parking the bead as unknown. Fizeau v0.17.2+ (this pin: v0.17.3)
waits for a late `end_turn` after Stop so completed turns should not hit
that diagnostic.

### Fixed: golangci-lint staticcheck failures on main

Compile-time Fizeau contract assertions, cooldown-store inner calls, cost-status
normalization, and a few test constants now satisfy staticcheck QF1011/QF1008/
QF1001/S1008/SA9004 and ineffassign so CI Validation can get past lint.

### Added: Fizeau v0.16.1 point release

DDx now consumes `github.com/easel/fizeau v0.16.1`.

This refresh fixes the `claude-tui` harness against Claude Code 2.1.218's
two-choice Bypass Permissions consent screen: the screen now defaults its
cursor to "No, exit", so the previous single-Enter interstitial handler quit
Claude before the task was sent, surfacing downstream as a Stop-hook PTY
closure with zero tokens and no output. The harness now selects "Yes, I
accept" — only under explicit unrestricted authorization — after verifying
the highlight moved and the dialog cleared. Startup is also fail-loud instead
of silently blind-pasting when the consent flow can't be confidently
resolved, and Fizeau adds a `grok` harness for xAI's Grok Build CLI with
model discovery, weekly-pool quota tracking, and account evidence.

### Fixed: stale worker sidecars no longer poison worker listings

Server worker listings now ignore `.ddx/workers/agent-loop-*/status.json`
liveness sidecars that are not server `WorkerRecord` registry rows. Worker list
endpoints also reconcile stale server workers before returning results, so dead
registry entries are pruned during normal UI/MCP inspection instead of leaving
blank stale rows that can confuse queue monitors. The frontend CI path now runs
unit and functional Playwright suites separately so visual/video capture specs
do not dirty release checks, and the affected E2E helpers serialize DDx binary
builds to avoid Go build-cache races under high host load. Federation E2E now
allows enough time for the full offline/restart cycle on slower CI runners. The
fixture-backed graph-integrity E2E now also uses a longer per-test timeout so it
can finish on slower CI runners.

### Fixed: release and security workflow follow-through

Release checksums now tolerate archive sets without Windows zip artifacts, and
the optional security scans no longer make the workflow invalid when their
secrets are unset. The frontend dependency graph also overrides `devalue` to a
patched version so the high-severity Bun audit finding is cleared. Command test
fixtures now suppress background update checks so CI temp-directory cleanup is
not racing asynchronous network/cache work. Workerprobe integration tests also
isolate server state before constructing test servers, preventing CI's
state-pollution guard from seeing worker fixture projects. The D3 graph now
uses the dedicated solid graph-edge tokens for document edges and arrowheads, so
the frontend contrast guard passes without relying on stroke opacity. Persona
contract tests now use retrying temp-directory cleanup for the release-blocking
CI cleanup race observed in the `persona show` not-found case.

### Fixed: autonomous provider-connectivity recovery

`ddx work` now treats repeated provider-connectivity failures as retryable
route-health evidence instead of parking the bead for operator attention. Broad
queue workers also reopen legacy provider-connectivity operator-attention beads
automatically, so dependent trees are not blocked just because one route stayed
unreachable across attempts.

### Changed: release platforms for Fizeau v0.14.32

The release and CI cross-compile matrices now publish Linux and macOS binaries
while DDx is pinned to Fizeau v0.14.32. That Fizeau release currently does not
cross-compile for Windows because its discovery-cache lock code references
`syscall.Kill`.

### Added: Fizeau v0.14.32 point release

DDx now consumes `github.com/easel/fizeau v0.14.32`.

This refresh picks up Fizeau's latest routing health and benchmark harness
cleanup work, including the Harbor timeout subprocess cleanup path that prevents
stranded `fiz` harness descendants from accumulating after cancelled benchmark
runs.

### Added: startup housekeeping reapers and execution retention controls

`ddx work`, `ddx try`, and `ddx doctor --apply` now reap stale DDx runtime
state on startup instead of letting orphan worktrees, dead worker sidecars, and
old execution bundles accumulate indefinitely.

**What changed:**

- Stale execute-bead worktrees under the configured temp root are removed once
  they age past the startup reap window and no matching live attempt/process is
  found.
- Stale `.ddx/workers/agent-loop-*/` liveness sidecars are removed when the PID
  is dead or the last activity timestamp is older than the built-in 30 minute
  freshness window.
- Old in-tree execution evidence under `.ddx/executions/` now follows the
  configured retention policy: by default DDx archives bundles older than 90
  days into `.ddx/executions-archive/YYYY/MM/`; setting retention to `0`
  disables in-tree retention from config and the env override can force
  immediate delete semantics.
- `ddx init` now writes `.gitignore` rules for `.ddx/attachments/`,
  `.ddx/run-state.json`, `.ddx/run-state/`, and `.ddx/workers/` so per-run DDx
  scratch stops polluting `git status` in newly initialized projects.

**Knobs:**

- `DDX_WORKTREE_REAP_MAX_AGE` overrides the stale-worktree age threshold
  (default `72h`).
- `executions.retain_days` in `.ddx/config.yaml` controls in-tree execution
  retention (default `90`, explicit `0` disables config-driven pruning).
- `DDX_EXECUTION_RETAIN_DAYS` overrides the execution retention policy at
  runtime; `0` forces delete instead of archive.

### Added: Prose quality support user guide

DDx now includes user-facing prose-quality documentation at
[`docs/prose-quality.md`](docs/prose-quality.md). The guide explains the
changed-prose command surface, configuration knobs, example findings, and the
human-writing-support workflow. It also states explicitly that DDx prose
quality support is not an AI detector and not detector bypass.

### Added: Fizeau v0.10.13 point release

DDx now consumes `github.com/DocumentDrivenDX/fizeau v0.10.13`.

This release carries the sticky route and endpoint utilization evidence
surfaces that DDx agent routing and observability already consume, including
route status and session evidence plumbing. No DDx-side contract changes were
needed beyond the dependency pin refresh and test fixture updates for Fizeau's
canonical embedded `fiz` harness name.

### Added: MinPower/MaxPower passthrough contract (agent v0.9.25)

DDx now consumes the upstream `github.com/DocumentDrivenDX/agent` power-bounds
interface introduced in FEAT-006 / CONTRACT-003.

**What changed:**

- `cli/go.mod` pins `agent v0.9.25`, which exposes `MinPower`/`MaxPower` on
  `ServiceExecuteRequest`, `Power int` on `ModelInfo`, and per-candidate
  `Components.Power` in `routing_decision` events.
- `--min-power` / `--max-power` flags added to `ddx agent execute-bead` and
  `ddx agent work` (alias `ddx work`). Values are passed to
  `ServiceExecuteRequest.MinPower/MaxPower` unchanged; DDx does not interpret
  them — the agent owns model selection within the bounds.
- `result.ActualPower` is now populated from the `routing_decision` event's
  winning candidate `Components.Power` and appears in `result.json` artifacts.
- `ddx agent models` now prints each model's power number when non-zero.
- `GET /api/agent/models` already returns `ModelInfo` which includes `Power`;
  no server-side change was required.

**No profile aliases or DDx-side route decisions are added.** The power bounds
are an opaque passthrough envelope between DDx and the agent's routing layer.

### Breaking changes

#### Removed: `agent.routing.default_harness`

The `agent.routing.default_harness` field has been removed from `.ddx/config.yaml`
(bead ddx-87fb72c2). DDx now refuses to load any config that still carries it
and prints a migration pointer instead.

Why: `default_harness` was a silent fallback that competed with the top-level
`agent.harness` setting and the live route-resolution call graph. It produced
confusing routing decisions when the upstream service had no viable provider for
the requested profile. The endpoint-first redesign (epic ddx-fdd3ea36) makes
harness selection an explicit decision per dispatch — a config-level "default"
no longer fits.

Migration: delete the field. The top-level `agent.harness` is still honored as
a tie-break preference on the resolution path (NOT a default override). See
[docs/migrations/routing-config.md](docs/migrations/routing-config.md).

#### Removed: `agent.routing.profile_ladders` and `agent.routing.model_overrides`

These fields and the `--escalate` / `--override-model` CLI flags are removed
(bead ddx-3bd7396a). DDx refuses to load any config that still carries them.

Migration: delete the fields. The default work path issues exactly one
`ResolveRoute` call per bead; tier-ladder iteration is gone. See
[docs/migrations/routing-config.md](docs/migrations/routing-config.md).

### Fix: `latency_ms` in claude harness traces now reflects per-call duration

Previously every `llm.response` event in `.ddx/agent-logs/agent-claude-*.jsonl`
had `latency_ms == elapsed_ms` because the claude stream parser wrote the
cumulative wall-clock value into both fields. Per-call LLM latency was
therefore unrecoverable from captured traces.

The parser now tracks the time the most recent LLM request was sent (session
start, then reset on each `user`/tool_result event) and emits
`latency_ms = now - lastRequestSentAt` for each assistant turn. `elapsed_ms`
remains cumulative, so for any event past turn 1 the two values diverge.

Legacy traces produced before this commit have `latency_ms == elapsed_ms` and
should be ignored by latency-analysis tooling for runs predating the fix.

Regression coverage: `TestParseClaudeStreamLatencyIsPerCall` in
`cli/internal/agent/claude_stream_test.go` drives two assistant turns through
the parser with real sleeps and asserts (a) `latency_ms != elapsed_ms` for
turn 2, (b) the second-turn latency excludes the prior turn and tool window,
and (c) the sum of per-call latencies does not exceed the final event's
`elapsed_ms`.

### work: conflict-recovery for preserved iterations before discard

Bead ddx-0097af14. When a land attempt produces a merge conflict the executor
preserves the agent's commit under `refs/ddx/iterations/<bead>/<ts>-<tip>` and
the loop previously reopened the bead with status `land_conflict` — forcing a
full re-execution from scratch and discarding hours of agent work.

The loop now attempts to reuse the preserved commit before discarding it:

1. **3-way ort auto-merge (-X ours).** On `land_conflict` (and on
   `execution_failed` when the agent produced a commit before timing out), the
   loop runs `git merge --no-ff -s ort -X ours` to merge the preserved
   iteration onto the current target tip. Mechanical positional drift from
   parallel beads (the common case) resolves cleanly; the bead lands without
   operator intervention and closes normally. The merge commit preserves both
   the current-tip history and the preserved iteration as a parent, so replay
   fidelity is maintained.

2. **Focused conflict-resolve agent (optional).** If the ort auto-merge fails,
   the loop calls the optional `ConflictResolver` hook (a cheap-tier agent run
   tasked solely with resolving conflicts in the preserved files). On success
   the bead closes; on failure the hook signals whether a human is required
   (`isBlocking=true`) or the conflict may be retried.

3. **Structured park outcome.** Only after both (1) and (2) fail does the loop
   park the bead. The new status `land_conflict_unresolvable` (or
   `land_conflict_needs_human` when the focused agent returned BLOCKING)
   replaces the previous generic re-open so dashboards can distinguish
   machine-resolvable retries from conflicts that need human input. A structured
   `kind:land-conflict-unresolvable` (or `kind:land-conflict-needs-human`)
   bead event records `preserve_ref`, `base_rev`, `result_rev`, and the
   auto-merge error for operator forensics.

4. **Short 15-minute cooldown.** Unlike the 24h cap used for `push_failed`,
   `land_conflict_unresolvable` parks the bead for 15 minutes — land conflicts
   typically unblock themselves as sibling beads advance the base branch.

5. **Timeout-with-preserved-commit case.** The same recovery path fires for
   `execution_failed` when `ResultRev != BaseRev` and `PreserveRef` is set
   (i.e. the agent produced commits before the 3-hour hard timeout). Previously
   those runs were silently discarded.

**New constants:**
- `ExecuteBeadStatusLandConflictUnresolvable` = `"land_conflict_unresolvable"`
- `ExecuteBeadStatusLandConflictNeedsHuman` = `"land_conflict_needs_human"`
- `LandConflictCooldown` = 15 min

Regression coverage:

- `TestLandConflictAutoRecover_OrtResolvesCleanly` in
  `execute_bead_land_test.go` exercises the `landConflictAutoRecover` function
  against a real git repo with a content conflict, asserting ort -X ours
  produces a clean merge commit reachable from both the current tip and the
  preserved iteration.
- `TestExecuteBeadLoopLandConflict_AutoRecoverySucceeds_BeadCloses` (AC #6a):
  stub auto-recover returns a tip → loop closes the bead as success.
- `TestExecuteBeadLoopLandConflict_AutoRecoverFails_EscalatesResolver` (AC #6b):
  stub auto-recover fails → loop calls `ConflictResolver` → both fail → bead
  parks with `land_conflict_unresolvable` under the 15-min cooldown.
- `TestExecuteBeadLoopExecutionFailed_WithPreservedCommit_AttemptsRecovery`
  (AC #6c): `execution_failed` with `PreserveRef` and `ResultRev != BaseRev` →
  `conflictAutoRecoverFn` is called before discarding the run.
- `TestExecuteBeadLoopLandConflict_EmptyProjectRoot_SkipsRecovery`: empty
  `ProjectRoot` bypasses recovery and preserves pre-patch `land_conflict`
  behavior for callers without a project root.

### work: recoverable push races and a 24h cap on loop-set cooldowns

Bead ddx-a458af7c. Two related fixes:

1. **Push-race auto-recovery.** When a worker's commits land locally but `git
   push` is rejected because origin advanced (the common multi-worker /
   multi-operator case), the land coordinator now attempts one
   fetch + merge + retry-push pass before giving up. Previously the bead
   was parked for a year and required manual operator intervention even
   though the work was already done locally and the merge was trivial. On a
   clean auto-merge the land returns with `PushRecovered=true` and the bead
   closes normally; the operator never sees the race.

2. **`push_conflict` is a distinct, structured outcome.** When the
   auto-recovery merge hits a real conflict (overlapping changes that the
   loop cannot resolve), Land() reports `PushConflict=true` and the loop
   maps it to a new `push_conflict` execute-bead status — distinct from the
   generic `push_failed` (and from `execution_failed`). The loop appends a
   `kind:push-conflict` bead event carrying the conflict context (detail,
   `base_rev`, `result_rev`, `session_id`) so an operator can find and
   resolve it without combing logs.

3. **Loop-set cooldowns cap at 24h.** Previously several paths
   (`push_failed`, `declined_needs_decomposition`, `review-manual-required`)
   parked beads for 365 days, which effectively meant "never retry." That
   should be a deliberate operator decision via `ddx bead update --set
   work-retry-after=...`, not an automatic loop output. A new
   constant `MaxLoopCooldown = 24h` and helper `capLoopCooldown` now clamp
   every `SetExecutionCooldown` call the loop makes. Operators extending a
   cooldown manually beyond 24h still works — the cap only governs
   loop-driven cooldowns.

   Note that this also changes the `declined_needs_decomposition` cooldown
   shipped earlier in this Unreleased section (the 365-day park described
   above); under the new cap, decomposition-declined beads re-surface within
   24h instead of being parked for a year. Operators clearing the cooldown
   via `ddx bead cooldown clear <id>` (the recommended path) is unchanged.

Regression coverage:

- `TestLand_PushAutoRecovery_RaceWithRemoteResolved` and
  `TestLand_PushAutoRecovery_UnresolvableConflictReportsPushConflict` in
  `cli/internal/agent/execute_bead_land_test.go` exercise the new fetch +
  merge + retry-push recovery against real git repositories with
  side-clones advancing origin/main between local land and push.
- `TestExecuteBeadWorkerPushFailedCooldownCappedAt24h` and
  `TestExecuteBeadWorkerPushConflictParksAndEmitsEvent` in
  `cli/internal/agent/execute_bead_push_failed_test.go` pin the 24h cap and
  the structured `push-conflict` event contract.
- `TestExecuteBeadWorkerDeclinedNeedsDecompositionParksBead` was updated to
  assert the new 24h cap (previously asserted >180d).

### work: structured `declined_needs_decomposition` outcome

Adds a first-class outcome distinct from `no_changes` and `execution_failed`
for executors that conclude a bead is too large to deliver in one pass and
must first be split into sub-beads. Previously this case was conveyed via
free-form text in `no_changes_rationale`, and the loop kept re-attempting the
bead under a short cooldown — burning tokens to re-derive the same
recommendation across runs.

The new contract:

- `ExecuteBeadStatusDeclinedNeedsDecomposition` (`declined_needs_decomposition`)
  is a new value of the execute-bead status. Executors set it together with
  `DecompositionRecommendation []string` (recommended sub-bead titles) and
  optional `DecompositionRationale string` on `ExecuteBeadReport`.
- The work responds by appending a structured
  `decomposition-recommendation` event (JSON body carrying the rationale and
  recommended sub-beads) and parking the bead with a 365-day cooldown so
  subsequent loop iterations do not re-attempt it. The bead remains open;
  its status field is unchanged.
- A first-class CLI for the cooldown surface lands as `ddx bead cooldown
  show <id>` and `ddx bead cooldown clear <id>`. Operators should reach for
  these commands instead of editing the magic `work-retry-after`
  Extra key. The existing `ddx bead update --set/--unset
  work-retry-after=...` workflow continues to work as a power-user
  override but is deprecated for the decomposition case — clearing a
  cooldown via the new command is the intended path.

Migration: this is an additive contract. Executors that do not emit the new
status see no behaviour change. Existing cooldown workflows (no_changes
short cooldown, push_failed long park) are unchanged.

Regression coverage:
`TestExecuteBeadWorkerDeclinedNeedsDecompositionParksBead` in
`cli/internal/agent/execute_bead_loop_test.go`.

### Routing point release — ddx-agent v0.9.23

DDx now consumes the cumulative routing contract delivered upstream across
`github.com/DocumentDrivenDX/agent` v0.9.10..v0.9.24 (pinned at v0.9.23 in
`cli/go.mod`). Upstream shipped these capabilities incrementally across
multiple tags rather than as a single release, so this entry bundles the
combined contract DDx now relies on.

Consumed upstream capabilities (commit hash · upstream bead):

- **Cost-aware routing tiebreak** — `b85e90e` · [agent-0dafc7f0](~/Projects/agent/.ddx/beads.jsonl) (regression coverage tightened in `9c80eb1`). Adds cost as a routing dimension so equally-capable candidates resolve to the cheaper provider.
- **First-class routing profiles** — `b645280` · [agent-191a74f9](~/Projects/agent/.ddx/beads.jsonl). Ships the `default`, `local`, and `standard` profiles with zero-interaction defaults.
- **Routing reference docs** — `faafff2`, `db26108` · [agent-1f46cf22](~/Projects/agent/.ddx/beads.jsonl). Publishes the routing reference and clarifies the best-provider cost baseline.
- **Public route decision trace** — `0bc2bf4` · [agent-53f38d95](~/Projects/agent/.ddx/beads.jsonl). Exposes the candidate decision trace so callers can inspect why a route was chosen.
- **Supported-models allow-list** — `fd71e00` · [agent-bab52778](~/Projects/agent/.ddx/beads.jsonl). Gates exact pins by the harness allow-list so unsupported models fail fast.
- **Typed explicit-pin errors** — `5992c7b` · [agent-dfabb10b](~/Projects/agent/.ddx/beads.jsonl). Returns typed errors for explicit-pin routing failures instead of opaque strings.

The combined contract DDx consumes:

- **Zero-interaction defaults** via the `default` profile.
- **Profiles** (`default`, `local`, `standard`) selectable without bespoke config.
- **Override semantics** with explicit pins gated by the supported-models allow-list and surfaced through typed errors.
- **Public decision trace** for inspecting candidate selection.
- **Cost dimension** as a tiebreak in routing decisions.

This entry, together with the `cli/go.mod` pin at v0.9.23, satisfies AC #1 of
parent bead `ddx-fdd3ea36` — there is no single upstream release tag that
bundles the routing point release, so traceability lives here.
