---
ddx:
  id: helix.prd
  authoring:
    home: repo
  depends_on:
    - product-vision
kind: product
---
# Product Requirements Document: DDx

**Version:** 4.5.0
**Date:** 2026-12-12
**Status:** Active

Scope amendment: [AR-2026-12-03-feature-trim](../06-iterate/alignment-reviews/AR-2026-12-03-feature-trim.md).
The active product is the local CLI plus one read-only surface: the document
browser (FEAT-030, ADR-030, amendment 2026-12-12). Other demoted and deferred
specs below are not acceptance criteria for current work.

## Summary

DDx is a monorepo. The active product is one artifact:

1. **`ddx` CLI** — artifact library, artifact graph, bead tracker, `ddx run` /
   `ddx try` / `ddx work`, Fizeau request construction, persona composition,
   project-local plugin install, and git sync of managed files. Attempt
   evidence stays in `.ddx/executions/<attempt-id>/`.

`ddx-server` and `ddx.github.io` are demoted. They are not required for the
CLI to be useful, and current work does not extend them, with one exception:
the read-only document browser (FEAT-030) is active. It runs its own loopback
listener (`ddx doc browse`) and does not extend `ddx-server`.

DDx is the foundation layer. Workflow tools (HELIX, others) build on top. DDx
provides reusable local services and a platform-level operator loop. It does
not impose workflow phases, gates, or methodology-specific artifact ladders.

Concrete command contracts belong in the active feature specifications. The
PRD stays at the user- and capability-level.

### Active capabilities

- FEAT-001 defines the CLI surface: `init`, library and persona inspection,
  `doctor`, `upgrade`, `run`, `try`, and `work`. `ddx update` is not a
  command. `ddx runs`, `ddx tries`, and `ddx work workers` are not commands.
- FEAT-004 defines shared work-item storage on the local JSONL tracker.
- FEAT-005 defines artifact identity. A sidecar `.ddx.yaml` makes a
  non-markdown file a first-class artifact.
- FEAT-006 defines the Fizeau consumer boundary. DDx constructs one request
  per CONTRACT-003 and records the public terminal outcome. Fizeau owns
  invocation, routing, process trees, usage, cancellation, and continuation.
- FEAT-007 defines the artifact graph and staleness model through `ddx doc`.
  Network read endpoints are deferred with FEAT-002; the document browser
  (FEAT-030) has its own listener.
- FEAT-030 defines the read-only document browser for a few local projects and
  the links between them. Its graph index (Truss, embedded in the binary with a
  private PostgreSQL) is derived from the git checkout, is optional, needs no
  user install, and is read by no command except `ddx doc browse`.
- FEAT-010 defines `ddx run`, `ddx try`, and `ddx work`. Concurrent workers
  are safe when bead claims and cross-process locks hold. Fizeau's terminal
  outcome is an input. DDx decides bead-attempt success from repository
  gates, the result revision, and landing evidence.
- FEAT-011 defines the one agent-facing `ddx` skill.
- FEAT-012 defines git awareness for managed files: tracker auto-commit, history,
  checkpoints, and guidance on init. Epic branches are not a DDx contract.
- FEAT-014 defines storage of usage and cost that Fizeau reports on a run.
  DDx does not price models, choose routes, or raise power from substrings.
- FEAT-015 defines install: `ddx upgrade` for the binary, `ddx init` for the
  project, `ddx plugin install` for a known project-local plugin.
- FEAT-016 defines `ddx metrics` as a read-only report over beads and session
  records. There is no separate metrics service.
- FEAT-022 defines evidence-size caps, enforced by a lint.
- FEAT-023 defines `ddx sync` for the managed-file allowlist. Execution
  evidence is not synced.
- FEAT-027 defines `ddx doc prose` for governing artifacts.
- ~~FEAT-017~~: adversarial review is a skill composition over FEAT-006, not
  a standalone feature.

### Demoted

Specs stay. They are not P0, and current work does not add behavior.

- FEAT-002 — a later read API over the local store. Worker supervision and
  "every CLI fact over HTTP" are not in scope. The document browser (FEAT-030) does
  not use it.
- FEAT-003 — promotional website.
- FEAT-008 — a one-project browser, and only after FEAT-002 tells the truth.
  `artifactRegenerate` is not a write surface until it runs a real session.
  FEAT-030 reuses FEAT-008's markdown and graph components, read-only. Every
  FEAT-008 page stays demoted.
- FEAT-020 — a single-machine project list, and only if that read API exists.

### Deferred

The requirement bodies remain on disk as history. They are not acceptance
criteria. See the alignment review for the disposition of each.

- FEAT-009 — online multi-registry. Plugin install stays on FEAT-015.
- FEAT-013 — multi-agent coordination as its own feature. Claims and locks
  stay on FEAT-004 and FEAT-010.
- FEAT-018 — a plugin compatibility promise.
- FEAT-019 — evaluation UX in Go or the server. `compare-prompts`,
  `replay-bead`, and `benchmark-suite` remain skills.
- FEAT-021 — multi-node dashboard and `/nodes/:nodeId/...` routes.
- FEAT-026 — federation.
- FEAT-028 — non-local storage backends.
- FEAT-029 — managed-node remote control.

DDx's operator loop is:

```text
Plan -> Execute -> Measure -> Adapt
```

Planning updates governing specs, acceptance criteria, measurement
expectations, and the bead DAG. Execution drains bounded tasks through `ddx
run`, `ddx try`, and `ddx work`. Measurement reads tests, review verdicts,
run records, cost, stale-doc signals, failed-attempt evidence, and operational
feedback. Adaptation updates specs, refines beads, changes workflow assets, or
stops. This loop is DDx's operating model, not a workflow methodology: HELIX
and other plugins decide the phase model, gates, and supervisory policy.

### Execution Authority Chain

1. HELIX or another workflow supplies methodology intent; DDx does not embed
   that methodology.
2. DDx selects/claims a bead when applicable, pins the base revision, creates
   the attempt workspace, assembles the request, and calls Fizeau.
3. Fizeau owns the complete agent session and every concrete harness concern:
   invocation, tool loop, routing/fallback, child processes, events/logs,
   usage, cancellation, and harness-specific continuation.
4. Fizeau returns a public final session outcome and opaque artifact
   references. DDx does not infer terminal state by parsing harness output.
5. DDx runs repository gates, records durable DDx evidence, lands or preserves
   the result, decides bead-attempt success, and decides whether a new bead
   attempt may launch.

DDx never directs Fizeau to a harness, provider, or model. It may express
abstract power/effort/permission intent; explicit operator pins are forwarded
verbatim and are never originated, ranked, loosened, rewritten, or inferred by
DDx.

A successful Fizeau session is neither a successful bead attempt nor authority
to close a bead. Conversely, DDx never resumes, falls back, or repairs a
concrete harness session itself; those are Fizeau runtime operations.

## Problem and Goals

### Problem

AI-assisted development needs more than prompt files. Teams need a shared way
to manage declarative artifacts, reusable runtime evidence, and local
automation infrastructure without hardcoding workflow semantics into each tool.

The six recurring pain points teams hit at the new productivity ceiling are
named in `product-vision.md` ("The Productivity Shift"). The PRD groups them
into named problem clusters by the physics principle they violate (see
`product-vision.md`). Every pain point listed below maps to a DDx capability;
problems outside that mapping belong in workflow tools, not the platform.

**Abstraction** (Principle 1 — abstraction is the lever)
- **No structure**: Artifacts, prompts, personas, and patterns accumulate as
  ad hoc files with weak identity and no explicit relationships
- **No composition**: Assembling the right combination of persona + pattern +
  spec into agent context is manual and error-prone
- **No document integrity guarantees**: When an upstream document changes,
  dependent documents silently drift — no automatic staleness detection or
  reconciliation tasking
- **No transferability**: Framework knowledge is trapped in its author;
  onboarding new team members requires manual explanation

**Iteration over tracked work** (Principle 2 — software is iteration over tracked work)
- **No reusable work-item store**: Workflow tools reimplement issue storage,
  dependency tracking, and coordination instead of sharing a local substrate
- **No reusable execution evidence**: Metrics, checks, and similar operations
  fall back to bespoke scripts and logs with no shared history model

**Methodology plurality** (Principle 3 — methodology is plural)
- **No reusable agent execution boundary**: Each tool grows its own harness
  registry, logging, and output-capture behavior. Fizeau provides the shared
  runtime; DDx provides the workflow-agnostic request/terminal consumer and
  connects that session evidence to beads, worktrees, gates, and landing.
- **No reuse**: Every project reinvents its agent instructions and supporting
  mechanics from scratch; proven patterns stay trapped in individual repos

**LLM physics** (Principle 4 — LLMs are stochastic, unreliable, and costly)
- **No cost-aware enforcement**: Token cost is a first-order constraint, not an
  optimization. Without abstract capability-floor guidance and
  throughput-per-dollar evidence, teams overspend on routine work. DDx may use
  requested power and completed-work evidence to improve those floors; Fizeau
  alone selects models, and returned model identity remains per-run audit data

**Evidence and provenance** (Principle 5 — evidence provides memory)
- **No provenance for generated artifacts**: Generated files carry no record of
  which agent run, model, or prompt produced them — regeneration is ad hoc and
  lineage is lost
- **No measurement**: No standard way to track bead lifecycle metrics, token
  costs, or plugin-defined measures across projects
- **No feedback capture**: Lessons learned from agent interactions, project
  completions, and bead lifecycle stay informal — no structured way to capture,
  query, or act on what worked and what didn't

**Human-AI collaboration** (Principle 6 — human-AI collaboration is the fulcrum)
- **No composition for handoffs**: Assembling the right artifact context for a
  human-to-agent or agent-to-human handoff is manual and ad hoc — no DDx
  primitive covers that assembly
- **No discoverability**: Developers can't easily browse what documents,
  artifacts, or local runtime evidence are available
- **No network access**: Agents and tools can only read state from the local
  filesystem unless projects build their own HTTP or MCP layer

### Goals
1. **Manage multi-media artifact libraries** — provide structure, conventions,
   and CLI tooling so declarative project knowledge — documents, diagrams,
   wireframes, images, prompts, and other media — stays organized and
   agent-discoverable
2. **Provide reusable local runtime services** — expose beads, Fizeau-backed
   session requests, and DDx attempt history as workflow-agnostic primitives,
   without implementing a concrete harness runtime in DDx
3. **Enable document composition** — combine personas, patterns, specs, and
   templates into coherent agent context
4. **Provide agent-facing skills for DDx operations** — ship one `ddx` skill
   that guides agents through bead triage, Fizeau-backed execution, and
   plugin install
5. **Integrate with revision control** — auto-commit tracker changes when
   configured, leave other commits to the person, and expose document history on the CLI (FEAT-012)
6. **Keep concurrent local workers safe** — bead claims and cross-process
   locks cover overlapping `ddx try` / `ddx work` processes on one machine
   (FEAT-004, FEAT-010)
7. **Embed essential utilities** — bundle common developer tools (jq, etc.)
   so workflow tools have a consistent, cross-platform base without external
   runtime dependencies
8. **Maintain artifact graph integrity** — track relationships, detect
   staleness, and generate reconciliation tasks through `ddx doc` (FEAT-007)
9. **Report delivery metrics** — `ddx metrics` computes bead cost, cycle
   time, and rework from beads and session records (FEAT-016)
10. **Provide a task execution lifecycle** — `ddx run`, `ddx try`, and
    `ddx work` are the DDx-owned verbs. Attempt evidence is
    `.ddx/executions/<attempt-id>/`. Fizeau owns the session (FEAT-010)
11. **Record artifact provenance** — a generated artifact can name the run
    that produced it (FEAT-005, FEAT-007). Regeneration runs through `ddx run`
    or `ddx try`, not through a server mutation
12. **Support the DDx operator loop** — artifact graph and prose checks for
    planning, beads for decomposition, run/try/work for execution, and
    evidence, `ddx metrics`, and staleness for measurement and adaptation

### Secondary
1. **Keep artifacts honest** — detect drift between governing documents and
   lower-level artifacts or runtime evidence
2. **Read project state over the network** — a local read API for documents,
   beads, and attempt evidence, after the CLI contract above is true
   (FEAT-002). This is not a worker supervisor
3. **Promote the practice** — a website can explain DDx after the CLI does
   (FEAT-003)

### Success Metrics

| Metric | Target |
|--------|--------|
| Time to assemble agent context from the CLI | <30 seconds |
| `ddx bead ready` answers from the local tracker | the operator can use the queue without a server |
| A finished `ddx try` leaves `.ddx/executions/<attempt-id>/` with `prompt.md`, `manifest.json`, and `result.json` | present on every finalized attempt |

### Non-Goals

- A workflow methodology (that's HELIX and others, not DDx). DDx owns the
  platform-level Plan -> Execute -> Measure -> Adapt operating loop, but not
  workflow-specific phases or gates.
- Workflow-specific artifact ladders or stage progression (for example,
  `FEAT -> SD -> TD -> TP`) beyond storing IDs and relationships
- Workflow-specific bead validation (phase labels, spec-id enforcement — that's
  the workflow layer via hooks)
- Supervisory loop orchestration — DDx owns mechanical queue drain (`ddx
  work`); content-aware supervisory decisions (deciding what to do next based
  on agent or execution results — for example, "comparison failed → enqueue
  reconciliation beads") remain plugin/HELIX territory
- Cataloging run types beyond the `run`, `try`, and `work` layers — comparison, replay,
  benchmark, and similar workflow shapes are skill compositions; DDx does not
  enshrine them in Go core or specs
- An AI agent, agent framework, or concrete harness runtime. Fizeau is the
  harness-of-harnesses; DDx consumes its service contract.
- A standalone desktop GUI, and an embedded web UI beyond the read-only
  document browser (FEAT-030). Other FEAT-008 pages wait until a read API
  exists and matches the CLI. FEAT-008 is demoted
- A cloud/SaaS service
- Real-time collaboration
- A storage backend. Artifacts, beads, and attempt evidence are files in the
  git checkout. FEAT-028 is deferred. The document-browser index (ADR-030) is
  derived from those files, is never authoritative, and is not a backend
- Federation, managed nodes, and a multi-node dashboard (FEAT-021, FEAT-026,
  FEAT-029)
- An online plugin registry beyond `ddx plugin install` of a known package
  (FEAT-009)
- A plugin compatibility promise (FEAT-018)
- Evaluation, comparison, replay, or benchmark as Go or server features.
  Those workflows are skills
- Epic-branch landing (`ddx/epics/<epic-id>`) as a DDx git contract
- `ddx runs`, `ddx tries`, and `ddx work workers` until a later design names
  one record layout. The active evidence path is
  `.ddx/executions/<attempt-id>/`
- Serving every CLI-visible fact over HTTP or MCP
- Defining artifact types or templates — those come from plugins. DDx provides
  the infrastructure for storing and relating them.
- Operational metric definitions — plugins define what to measure; DDx
  provides the execution and collection infrastructure (FEAT-010)
- Optimization loop logic — DDx provides primitives (run, measure, compare);
  plugins define what to try next and when to converge
- Feedback collection features — beads already capture structured feedback;
  no separate feedback subsystem needed

## Users and Scope

### Primary: Developer Using AI Agents

**Role:** Professional developer directing AI agents and local automation
**Goals:** Keep project artifacts organized, compose context quickly, reuse
patterns across projects, inspect local execution evidence
**Pain:** Documents and evidence scattered everywhere, manual context assembly,
reinventing instructions and runtime tooling per project

### Secondary: Workflow Tool Author

**Role:** Developer building a methodology tool (like HELIX) on DDx primitives
**Goals:** Leverage DDx's document management, bead storage, Fizeau-backed
execution boundary, DDx attempt history, persona binding, and sync without
reimplementing them
**Pain:** No standard infrastructure to build on; every workflow tool reinvents
local state, execution, and document management

### Tertiary: Agent (Machine Consumer)

**Role:** AI agent consuming documents from the project filesystem and the
`ddx` CLI
**Goals:** Discover available documents and artifacts, read their contents,
understand their relationships, and inspect attempt evidence
**Pain:** No stable local commands for the library, the graph, or attempt
history; relies on humans to copy-paste context

### User Segments

| User | Context | Needs | Evidence | Confidence | Status |
|------|---------|-------|----------|------------|--------|
| Developer directing agents | Local git repo, one machine | Ready work, artifact context, attempt evidence | Daily use of this repository | high | assumed |
| Workflow-tool author | Builds a methodology plugin such as HELIX | Beads, execution boundary, sync | HELIX depends on this CLI | medium | assumed |
| Coding agent | Reads the repo and the `ddx` skill | Discover artifacts and evidence without pasted context | Skill and CLI are the current path | medium | assumed |

### User Needs

| Need | Importance | Evidence | Confidence | Status |
|------|------------|----------|------------|--------|
| See which bead is ready and what it requires | high | Queue use on this repo | high | assumed |
| Keep artifacts and their relationships in the repo | high | Doc graph and sidecar convention | medium | assumed |
| Run one bead in a fresh context and keep the evidence | high | `ddx try` / `ddx work` | high | assumed |
| Install a known workflow plugin into the project | medium | HELIX plugin install | medium | assumed |

## Requirements

### Must Have (P0)

**CLI experience**
The exact CLI contract lives in FEAT-001. At the PRD level, DDx must provide a
local operator surface that lets users:

- initialize and maintain a repo-local DDx workspace
- discover, inspect, and manage document-library content and declarative
  artifacts
- understand artifact relationships, dependency structure, and document
  freshness
- manage shared work items and their dependencies for higher-level tools
- request agent sessions through the single Fizeau consumer interface and
  inspect Fizeau's opaque session references alongside DDx-owned attempt,
  repository-gate, and landing evidence
- validate installation and configuration health
- install a known project-local plugin, including HELIX
- invoke DDx operations through the `ddx` skill
- query bead cost, cycle time, and rework with `ddx metrics`
- sync managed files with `ddx sync` without syncing `.ddx/executions/`

**Release infrastructure**
- CI that runs the CLI test suite on every push and PR
- Multi-platform release builds of the CLI with a changelog

### Should Have (P1)

**CLI experience**
The CLI feature spec should also define requirements for:

- assembling context from multiple DDx resources
- stronger document quality checks and health diagnostics
- `ddx doc prose` on governing artifacts (FEAT-027)

**Document browser**
- a read-only local browser for the artifact graph of a few projects, with
  dependency, citation, staleness, change, and text-search questions
  answered from a local-first copy in the browser, synced from git (FEAT-030)

The former P1 server and website requirements are demoted with FEAT-002,
FEAT-003, and FEAT-008, except as FEAT-030 uses them. They are not
requirements of this PRD version.

### Not in this version

Deferred specs in the summary are not P2 work. Do not schedule them from
this requirements section.

## Functional Requirements

Each `FR-n` belongs to one subsystem and one feature. Exact flags and
payloads stay in that feature's existing requirement body until a Contract
artifact owns them. Deferred features have no `FR-n`.

### Subsystem: Operator surface

- **FR-1** — A developer can initialize a repository, check its health, and reach the active capabilities from one local CLI. Owned by FEAT-001.

### Subsystem: Work items

- **FR-2** — The developer can create, query, relate, and claim beads in a local tracker. Owned by FEAT-004.

### Subsystem: Artifact identity

- **FR-3** — A file with DDx identity is an artifact, including a non-markdown file with a sidecar. Owned by FEAT-005.

### Subsystem: Fizeau consumer

- **FR-4** — DDx submits one session request to Fizeau and records the public terminal outcome. DDx does not invoke a concrete harness. Owned by FEAT-006.

### Subsystem: Artifact graph

- **FR-5** — The developer can see artifact relationships and which documents are stale. Owned by FEAT-007.

### Subsystem: Bounded execution

- **FR-6** — The developer can run one prompt, one bead attempt, or a mechanical queue drain, and each finished attempt leaves a local evidence bundle. Owned by FEAT-010.

### Subsystem: Agent skill

- **FR-7** — An agent can follow one project-local `ddx` skill for the active CLI. Owned by FEAT-011.

### Subsystem: Git integration

- **FR-8** — Managed document and tracker changes can be committed, and document history can be read. Epic branches are out of scope. Owned by FEAT-012.

### Subsystem: Usage record

- **FR-9** — An attempt stores the usage, cost, and duration Fizeau reports. Owned by FEAT-014.

### Subsystem: Install

- **FR-10** — The developer can upgrade the binary, bootstrap a project, and install a known project-local plugin. Owned by FEAT-015.

### Subsystem: Delivery report

- **FR-11** — The developer can read bead cost, cycle time, and rework from existing records. Owned by FEAT-016.

### Subsystem: Evidence limits

- **FR-12** — Attempt evidence is size-capped and the cap is checked by a lint. Owned by FEAT-022.

### Subsystem: Managed-file sync

- **FR-13** — The developer can sync the managed-file allowlist without syncing attempt evidence. Owned by FEAT-023.

### Subsystem: Prose check

- **FR-14** — The developer can run a deterministic prose check on governing documents. Owned by FEAT-027.

### Subsystem: Read API

- **FR-15** — A later local read API may expose documents, beads, and attempt evidence. It is demoted and is not P0, except the document browser's own listener (FR-19 through FR-23). Owned by FEAT-002.

### Subsystem: Promotion

- **FR-16** — A website may explain DDx after the CLI does. It is demoted and is not P0. Owned by FEAT-003.

### Subsystem: One-project browser

- **FR-17** — A browser of one project waits on an honest read API. It is demoted and is not P0, except FEAT-030's read-only reuse of its components (FR-19 through FR-23). Owned by FEAT-008.

### Subsystem: Project list

- **FR-18** — A single-machine project list exists only if the read API does. It is demoted and is not P0. Owned by FEAT-020.

### Subsystem: Document browser

- **FR-19** — A developer can open a read-only browser on one local project and, for any governed document, see it rendered with what it depends on, what depends on it, and the requirements it defines or cites (sections come later), including documents in other loaded projects that link to it. Owned by FEAT-030.
- **FR-20** — The developer can ask which documents are stale, what changed in a document, and which documents contain a phrase. Owned by FEAT-030.
- **FR-21** — The browser keeps a full local copy, derived from the git checkout and synced by the local `ddx` process, that stays readable with the server stopped. The page always says how fresh the copy is and whether Truss is serving it. No command but `ddx doc browse` needs the index, and every `ddx doc` result is the same with or without it. Owned by FEAT-030.
- **FR-22** — The browser binds to loopback only, serves an allowlist of routes, treats every document as untrusted content, reads only inside the opened project, writes nothing to it, and lets the person clear the local copy. Owned by FEAT-030.
- **FR-23** — Broken links, duplicate document ids, and unresolved references are shown as such, never hidden or guessed. A reference to another project is shown as not loaded when that project is not loaded, and as not found when it lacks the id. Owned by FEAT-030.

## Acceptance Test Sketches

| Requirement | Scenario | Input | Expected Output |
|-------------|----------|-------|-----------------|
| FR-1 | Check a repository | A git checkout with `.ddx/` | `ddx doctor` reports health without a server |
| FR-2 | List ready work | A tracker with one unblocked bead | That bead appears in the ready set |
| FR-3 | Identify a sidecar artifact | A file plus its `.ddx.yaml` | The file is treated as an artifact |
| FR-4 | Run a session | One prompt and a power bound | Fizeau is invoked; DDx stores the public outcome |
| FR-5 | Find drift | An upstream artifact newer than a dependent | `ddx doc stale` names the dependent |
| FR-6 | Try one bead | A bead id | The attempt writes `.ddx/executions/<attempt-id>/` with prompt, manifest, and result |
| FR-7 | Open the skill | A project after init | The `ddx` skill is present under the project skill paths |
| FR-8 | Read document history | A tracked markdown artifact | History for that file is available |
| FR-9 | Inspect an attempt | A finished attempt whose Fizeau result included usage | The stored attempt record includes that usage |
| FR-10 | Install a plugin | A known plugin name and a project | The plugin lands under the project, not the home directory |
| FR-11 | Read cost | Beads and session records on disk | `ddx metrics` prints cost and rework from those records |
| FR-12 | Oversize evidence | An attempt bundle over the cap | The evidence lint fails |
| FR-13 | Sync managed files | A checkout with local bead edits | Sync updates the allowlist and does not upload `.ddx/executions/` |
| FR-14 | Check prose | A changed governing document | `ddx doc prose --changed` reports findings |

| FR-19 | Open a document | A project with a document that has two dependents | The page shows the rendered body, the dependency list, and both dependents |
| FR-19 | Ask what cites a requirement | A requirement cited by three documents | The browser lists those three |
| FR-20 | Ask what is stale | One stamped document behind its upstream and one never stamped | The first is listed as behind, the second as unstamped |
| FR-21 | Run without Truss | Truss unavailable (refused to start, or `--no-truss`) | `ddx doc graph` output is identical; the browser syncs without it and says why |
| FR-22 | Hostile document | A document with a script tag and a `javascript:` link | Nothing runs; the page shows inert text |
| FR-23 | Duplicate id | Two files with one `ddx.id` | The browser lists both and names the conflict |

FR-15 through FR-18 are demoted and have no P0 sketch.

## Technical Context

- **Language/Runtime**: Go for the CLI
- **Key Libraries**: Cobra. The embedded UI, when present, is SvelteKit
- **Data/Storage**: Files in the git checkout. Beads in `.ddx/beads.jsonl`. Attempt evidence in `.ddx/executions/<attempt-id>/`. The document browser keeps derived, rebuildable copies in browser storage and outside the repository (ADR-030)
- **APIs**: Fizeau CONTRACT-003 is the session boundary. No DDx network API is P0. The document browser has its own read-only loopback listener, P1 (FEAT-030)
- **Platform Targets**: macOS, Linux, and Windows for the CLI. The document-browser index needs Truss and its private PostgreSQL, carried in the binary and tested on Linux and macOS only; on Windows and Intel Macs the CLI is unchanged and the browser runs without Truss

Stack choices are recorded in ADR-001 and ADR-002.

## Open Questions

- [ ] Should the command catalogs inside feature specs move into Contract artifacts so those specs stop defining exact CLI surface? Blocks the HELIX v0.26 `no_surface_leak` check. Ask the operator.
- [ ] Is the cleanup in AR-2026-12-03 §5 authorized? Blocks code deletion. Ask the operator.

## Constraints

- **Technical:** Git-native. File-based. No external services required. Go for the CLI.
- **Scope:** DDx manages documents and bead attempts, not agent sessions. Fizeau
  owns the agent runtime; workflow tools own methodology enforcement.
- **Platform:** macOS, Linux, Windows for the CLI.
- **License:** MIT, open source.
- **Agent safety:** DDx defaults to safe agent permissions. Permissive modes
  (`unrestricted`) require explicit opt-in via config or CLI flag. Normal
  users should never accidentally run agents with bypassed safety rails.
  See FEAT-006 Agent Permission Model.

## Risks

| Risk | Probability | Impact | Mitigation |
|------|------------|--------|-----------|
| Documents go stale and get ignored | High | High | Reconciliation beads auto-generated on upstream changes; adversarial review agents check consistency; `ddx doctor` checks freshness |
| DDx/plugin boundary is fuzzy | Medium | High | Feedback stays in beads. `ddx metrics` reads existing stores. Plugins own methodology. FEAT-018's compatibility promise is deferred. |
| Framework requires its author to explain it | High | High | `ddx init` writes agent guidance. The `ddx` skill is the operator surface. |
| Agent testing and validation is unsolved industry-wide | Medium | High | DDx gives agents a bead contract and attempt evidence. Comparison workflows stay in skills. |
| The document browser adds Truss and an embedded PostgreSQL to the binary, and the Truss Go module is not finished | High | Medium | The index is optional, needs no user install, and is never started by the CLI. The browser reads its own copy, synced through a two-operation Go interface that ddx implements first. Packaging is proven first (SD-026 slice 0); the Truss adapter waits for the module (slice 7). |
| The feature corpus pulls work back into deferred surfaces | High | High | Deferred and demoted specs are not acceptance criteria. Cleanup follows AR-2026-12-03 §5 and does not start from this PRD alone. |
| Too much structure discourages adoption | Medium | Medium | The active CLI is the whole product. |

## Success Criteria

- [ ] Users can set up DDx in a repository and manage project knowledge without
      relying on ad hoc file conventions
- [ ] Workflow tools can rely on DDx for shared work-item state instead of
      reimplementing local tracker storage
- [ ] Workflow tools can rely on DDx for one Fizeau-backed execution boundary
      and reusable DDx attempt evidence without DDx invoking or parsing a
      concrete harness
- [ ] At least one workflow tool (HELIX) builds on DDx beads and the
      Fizeau-backed execution boundary
- [ ] `ddx plugin install` installs a known project-local plugin
- [ ] `ddx sync` updates the managed-file allowlist and does not sync
      `.ddx/executions/`
- [ ] CI for the CLI is green on every merge to main
- [ ] Upstream document changes surface through `ddx doc stale`
- [ ] `ddx metrics` reports bead cost and rework from existing data
- [ ] A new checkout can run `ddx doctor` and read the `ddx` skill without a
      server

## Follow-up

This amendment is the evolve pass named by AR-2026-12-03 §6. The next action
is one implementation cleanup, sequenced as that review's §5. It depends on
this PRD version. This document does not authorize that cleanup.
