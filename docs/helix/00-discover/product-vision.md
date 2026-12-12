---
ddx:
  id: product-vision
  authoring:
    home: repo
  depends_on:
    - REF-005
    - REF-006
    - REF-007
    - REF-008
    - REF-009
---
# Product Vision: DDx

**Version:** 2.5.0
**Date:** 2026-12-12
**Status:** Active

Standards: HELIX v0.26.0 product-vision template. The sections below are the
required shape. The lineage, physics, and platform boundary that follow are
the DDx-specific vision those sections summarize.

## Mission Statement

DDx gives developers and workflow tools a local, git-backed place to keep the
artifacts, work items, and attempt evidence that agent sessions would
otherwise leave scattered.

## Positioning

For a developer directing coding agents who loses intent across sessions,
DDx is a local development platform that keeps artifacts, beads, and bounded
attempts in the repository. Unlike ad-hoc agent chats, DDx makes the artifact
and the bead the record the next session starts from.

## Vision

When DDx succeeds, a team keeps intent in versioned artifacts, breaks work
into beads, and runs each bead in a fresh context through Fizeau. The session
does not close the bead. Repository evidence does.

**North Star**: A developer can explain, track, and re-run a unit of agent
work from the repository alone.

## User Experience

A developer runs `ddx init` in a repository, writes a bead with acceptance
criteria, and runs `ddx try` on that bead. DDx prepares an isolated worktree,
asks Fizeau to run the session, and leaves the attempt's prompt, manifest,
and result under `.ddx/executions/<attempt-id>/`. The developer inspects that
bundle, the diff, and `ddx bead ready` to decide what happens next. No server
is required for that session.

## Target Market

| Attribute | Description |
|-----------|-------------|
| Who | A developer directing coding agents on a local git repository |
| Pain | Intent, work items, and attempt evidence scatter across chats and tools |
| Current Solution | Ad-hoc prompts, a general issue tracker, and whatever logs the agent tool keeps |
| Why They Switch | The next session cannot see the last session's contract or evidence |

## Key Value Propositions

| Value Proposition | Customer Benefit |
|-------------------|------------------|
| Artifacts in git | Intent stays reviewable and reusable across sessions |
| Beads with a dependency queue | Work has an explicit contract and a ready set |
| Bounded attempts | Each bead starts from the contract, not a long transcript |
| One Fizeau boundary | The developer does not rebuild harness plumbing per tool |

## Success Definition

These are learning indicators, not delivery gates.

| Metric | Target |
|--------|--------|
| Primary KPI | A finished attempt leaves a local evidence bundle the developer can inspect |
| Supporting metric | The developer can see the ready queue without a server |

## Why Now

Agentic tools compressed implementation time, and the scarce resource is
coherence across sessions. Teams are rebuilding the same local tracker,
evidence folder, and prompt library. Waiting keeps that rebuild per project.

## Lineage

DDx synthesizes three traditions, each grounded in prior art:

1. **Software factories** — model- and pattern-driven industrialization of software construction. DDx's framing of documents, templates, and tooling as the production line traces directly to Greenfield, Short, Cook, and Kent's 2004 *Software Factories* ([REF-007](references/REF-007-software-factories.md)).
2. **Spec-driven development** — executable specifications, not code, as the durable artifact AI agents consume. DDx inherits this stance from contemporary spec-first toolchains, notably GitHub Spec Kit ([REF-005](references/REF-005-github-spec-kit.md)) and AWS Kiro ([REF-006](references/REF-006-aws-kiro.md)).
3. **Continual improvement** — PDCA, ITIL continual improvement, and lean
   build-measure-learn loops all share the same control pattern: plan from
   current evidence, act, check the result, and adjust the operating model before the
   next cycle. DDx adapts that pattern to document-driven software work.
4. **Bounded-context agent execution** — quality decays as a single context
   window fills, well before the hard token limit. DDx's Ralph-loop /
   `ddx work` design responds to the empirical findings of *Lost in the
   Middle* ([REF-008](references/REF-008-lost-in-the-middle.md)) and Chroma's
   *Context Rot* ([REF-009](references/REF-009-context-rot.md)) by running each
   bead in a fresh, narrowly-scoped context against an explicit contract.

## Core Thesis

> Software is leverage. Fifty years of practice has shown that there are physics of software that must be respected to produce and maintain systems at scale. The agentic era allows every team to produce systems at scale and makes this even more important.
>
> Generative AI brings its own physics. DDx exists at the seam where these two meet — the fulcrum that lets software's lever do work. Without it, shipping software with agents quietly degrades into prompt-and-pray. The six principles below are the load-bearing claims on both sides.

## The Productivity Shift

Agentic AI compresses what used to be person-weeks of engineering into hours. The bottleneck moves: writing code is no longer the binding constraint — keeping intent, artifacts, and evidence coherent across many parallel agent invocations is. Teams that hit this new ceiling keep hitting the same six pain points, and every team independently rebuilds the same infrastructure to climb past them. DDx ships that infrastructure once.

Each pain point below maps to a specific DDx capability — the list is bounded by what the platform actually addresses, not an open-ended catalog.

1. **Context assembly is manual.** Composing the right persona + pattern + spec + prior evidence into agent context is ad hoc and slow. *(DDx: artifact library + composition.)*
2. **Documents drift silently.** When an upstream document changes, dependent artifacts go stale with no detection or reconciliation. *(DDx: artifact graph + staleness + reconciliation beads.)*
3. **Work tracking is reinvented.** Every workflow tool reimplements issue storage, dependency DAGs, and ready/waiting queues. *(DDx: bead tracker + JSONL interchange.)*
4. **Agent runs leave no shared trace.** Each tool grows its own dispatch, logging, and evidence shape; nothing carries between invocations. *(Fizeau: one agent-runtime contract and session evidence; DDx: bead-attempt and repository evidence on a unified on-disk substrate.)*
5. **Cost of agentic work is invisible.** Token spend is a first-order constraint with no shared signal on the cheapest power band that reliably closes beads. *(DDx: power-aware retry evidence + token awareness.)*
6. **Skills and plugins don't compose.** Each project reinvents its agent instructions, skills, and supporting mechanics from scratch. *(DDx: single `ddx` skill + project-local plugin install.)*

### Physics of Software

1. **Abstraction is the lever.** Multi-level artifact stacks (vision → spec → test → code) with maintained relationships are how intent propagates without being lost. True for human teams; load-bearing for agents because they don't carry tacit knowledge between invocations.
2. **Software is iteration over tracked work.** Repeated trials over an explicit work substrate — beads, queues, dependency DAGs — is how software gets built. Pre-existed agents; agents make the substrate non-optional.
3. **Methodology is plural.** Different teams, projects, and problem domains demand different workflows — waterfall, agile, kanban, HELIX, ad-hoc. No tool that bakes one in survives the rest. DDx provides primitives (artifacts, runs, beads) that any methodology composes.

### Physics of Generative AI

4. **LLMs are stochastic, unreliable, and costly.** Cost-aware ladders, ensemble verification, and 'cheapest model that works' are the operating shape of agentic work, not optimizations. Quality degrades as the context window fills.
5. **Evidence provides memory.** Agents carry no state between invocations and outputs aren't bit-reproducible. The only thing that survives a run is what we captured as it happened. That captured evidence is the substrate for evaluation, trust, debugging, and learning — without it, every other principle degrades to anecdote.
6. **Context rot is real; bounded context execution is the response.** LLM output quality decays as a single context window fills — well before the hard token limit. Long-running agent sessions accumulate transcript, tool noise, and failed attempts that compete with the original instructions; the agent at hour one is not the agent at minute one. The structural fix is **bounded context execution** — also known as the **Ralph loop**: every unit of work runs in a fresh, narrowly-scoped context against an explicit contract (a bead with acceptance criteria), with persistent state landing on disk as evidence rather than carried forward as transcript. DDx implements this with `ddx try` (single bounded attempt in an isolated worktree) and `ddx work` (queue drain that re-enters the loop with a fresh context per bead). See `website/content/docs/concepts/bounded-context-execution.md` for the full treatment.

### The Intersection — DDx's Reason to Exist

6. **Human-AI collaboration is the fulcrum.** Abstraction levers intent across the artifact stack, but only collaboration converts leverage into shipped software. Humans supply intent and accountability; AI supplies volume and execution. DDx is the toolkit at the seam — handoffs in both directions, at every level.

## Platform and Workflow

DDx sits between the Fizeau agent runtime and workflow tools across explicit
boundaries:

| Layer | Project | Owns |
|-------|---------|------|
| Agent runtime | **Fizeau** | Claude Code, Codex, Gemini, and native invocation; session/tool loop; routing and provider fallback; subprocess tree; progress/events; native session logs and usage; cancellation and harness-specific continuation |
| Platform | **DDx** (this repo) | Document library, bead tracker and claims, attempt/worktree/base revision, Fizeau request construction, repository gates, landing/preservation, durable DDx evidence, personas, templates, git sync |
| Workflow | **HELIX** | Phases, gates, supervisory dispatch, bounded actions, methodology |

The authority chain is workflow intent → DDx bead attempt → Fizeau session →
Fizeau terminal outcome → DDx repository gates and landing → workflow result.
Fizeau decides how a requested session runs. DDx decides whether repository
evidence makes the bead attempt successful and whether to launch a new bead
attempt. HELIX and other workflow tools decide why and when those platform
primitives are composed. A Fizeau session success never closes a bead by
itself.

## Operator Loop

DDx is not a workflow methodology, but it does define the operating loop that
DDx-powered workflows use:

```text
Plan -> Execute -> Measure -> Adapt
```

- **Plan** turns intent and current evidence into updated specs, acceptance
  criteria, measurement expectations, and a bead DAG.
- **Execute** runs bounded work through `ddx run`, `ddx try`, and `ddx work`.
- **Measure** inspects tests, reviews, run records, costs, stale-doc signals,
  failed-attempt evidence, and production feedback.
- **Adapt** updates specs, refines beads, changes templates or workflow rules,
  closes the loop, or stops.

This is the platform-level control loop. It is close to PDCA and ITIL
continual improvement, but DDx makes two software-specific moves explicit:
specs are the planning surface, and execution evidence is the measurement
surface. HELIX is one opinionated implementation of the loop; other
methodologies can use the same DDx substrate.

## Mission

Make artifacts the unit of software development. Provide the shared
infrastructure that developers and workflow tools use to maintain, compose, and
deliver the artifacts agents produce and consume to build software.

## What DDx Provides

- **Artifact library** — structured, versioned, agent-discoverable artifacts in
  the repository. Documents, diagrams, wireframes, prompts, images, and other
  media; generators checked into git with source-hash-driven regeneration.
  Personas, patterns, templates, MCP server registry. Artifacts may be produced
  or consumed by humans and agents alike; DDx manages identity and provenance
  across all four combinations.
- **Multi-media artifact graph** — artifact identity, relationships, and content
  hashing across document and non-document media. Any file with a sidecar
  `.ddx.yaml` is a first-class artifact.
- **Document browser** — a read-only, local view of the artifact
  graph for governed document sets such as HELIX and Stemma projects, and the
  links between them: what a document depends on, what cites it, what is stale,
  what changed, and where a phrase appears. Git stays the source of truth (FEAT-030).
- **Bead tracker** — work items with a dependency DAG, ready/waiting queues,
  and JSONL interchange. Beads are the unit of work agents execute.
- **Three-layer run architecture** — `ddx run` (one Fizeau session request and
  DDx consumer record), `ddx try` (bead attempt in isolated worktree), `ddx
  work` (queue drain). Fizeau owns the complete agent session runtime; DDx owns
  worktree lifecycle, repository gates, evidence bundling, landing, and drain.
- **Project-local install** — `ddx init` and `ddx plugin install <name>` only
  touch `<projectRoot>`. No home-directory state, no machine-wide opinions.
- **Single `ddx` skill** — DDx ships one consolidated skill, not a fleet. One
  surface for agents to learn.

## What DDx Is Not

- **Not a workflow methodology.** No phases, no gates, no prescribed artifact
  types. DDx defines the Plan -> Execute -> Measure -> Adapt operating loop;
  workflow tools such as HELIX decide the phase model and gates.
- **Not a database.** Files in Git. No proprietary backend. One exception is
  allowed: a local index that is derived from the files, can be deleted and
  rebuilt at any time, and is never read by the CLI to decide anything
  (ADR-030). It is a private PostgreSQL carried in the binary and a copy in the
  browser (PGlite), with nothing for the user to install. It exists to power the read-only document browser
  (FEAT-030).
- **Not an editor or IDE.** Editing happens wherever the user works.
- **Not an agent runtime or direct harness adapter.** DDx consumes the Fizeau
  execution contract. Concrete harnesses plug into Fizeau; DDx never invokes or
  parses Claude Code, Codex, Gemini, or another harness directly.
- **Not a multi-machine control plane.** Federation, managed nodes, and a
  multi-node dashboard are outside the active product.
- **Not a non-local database.** Attempt evidence and beads stay in files in
  the git checkout. Object stores and hosted entity backends are outside the
  active product.
- **Not an evaluation product.** Comparison, replay, and benchmark are skill
  compositions over `ddx run`. DDx does not ship them as a server workflow.

## Key Differentiators

### vs. Ad-Hoc Agentic Coding

Code-as-record produces point changes without coupling awareness, structured
intent, or reusable context. DDx makes documents the record for intent and
architecture; code remains the record for implementation.

### vs. Code-Only Agent Tools

Without an abstraction hierarchy, functionality accumulates in non-orthogonal
interfaces and agents cannot reason about cross-cutting impact. DDx gives every
change a defined place and a known impact boundary.

### vs. Traditional Documentation-Driven Development

Prior DDD failed because documents went stale. DDx counters that with
relationships, content hashing, beads as reconciliation tasks, and adversarial
review.

## Design Philosophy

### Platform vs Workflow Boundary

The hardest discipline is keeping platform code free of methodology opinions.
The boundary is concrete. Fizeau remains below both columns: it owns the full
agent session, while DDx and workflow tools consume its public immediate-error
or final-event outcome.

| DDx (Platform) | Workflow Tool (e.g., HELIX) |
|----------------|------------------------------|
| Document storage, versioning, sync | Artifact types and templates |
| Bead CRUD, dependency DAG, ready queue | Phase definitions, gates, ratchets |
| Fizeau request construction, opaque session-evidence references, DDx attempt records | Methodology prompts, role/quorum compositions, supervisory loops |
| Persona binding mechanism | Which personas fulfill which roles |
| Worktree/attempt/queue runtime, repository gates, landing | When to run it, what to do with bead results |

If a feature request would push opinions into the CLI, it belongs in a plugin.

### Multi-Directional Iteration

The artifact hierarchy is a set of lenses, not a pipeline. Vision changes
propagate down; implementation discoveries feed up; spec refinements ripple
both ways. DDx's primitives (beads, document relationships, content hashing)
support all three directions equally.

### Cost-Tiered Execution

Closed-bead throughput per dollar is the optimization target. Implementation
starts at an appropriate abstract `MinPower`; review requests a stronger floor;
deterministic checks remain authoritative. DDx expresses work facts and may
raise `MinPower`; Fizeau routes by capability, health, and policy rather than DDx
hardcoding providers or concrete harnesses. DDx never directs Fizeau to a
harness/provider/model; explicit operator pins may only pass through verbatim
and DDx never originates, ranks, loosens, rewrites, or infers them.

### Task Execution Lifecycle

The lifecycle is made of the `run`, `try`, and `work` layers.

DDx owns the named task execution layers:

| Layer | CLI | Owns |
|-------|-----|------|
| 1 | `ddx run` | One Fizeau request/terminal-outcome record plus opaque Fizeau artifact references; no concrete harness invocation |
| 2 | `ddx try <bead>` | Bead attempt in isolated worktree; merge or preserve result |
| 3 | `ddx work` | Mechanical queue drain; no-progress detection and stop conditions |

`ddx try` wraps `ddx run`. `ddx work` iterates `ddx try`. Attempt evidence
lives in `.ddx/executions/<attempt-id>/`. A cross-layer `.ddx/runs/` store
and the `ddx runs` / `ddx tries` command namespaces are outside the active
product. Fizeau owns invocation,
session/tool-loop behavior, progress, usage, cancellation, continuation,
provider fallback, and process-tree control via CONTRACT-003. DDx owns request
construction, worktree lifecycle, repository gates, durable DDx evidence,
landing/preservation, and the decision to start another bead attempt.

### Human-Agent Control Slider

DDx supports a continuum from full autonomy (drain the queue overnight) to
human-driven (agent assists, human commits). The same primitives serve both;
the workflow layer chooses where to sit.

## Strategic Fit

**Why us:** DDx grew out of daily agent-driven development. The problems we
solve are the problems we hit shipping software with agents.

**Why now:** Document quality is the bottleneck. Every team is independently
rebuilding the same document infrastructure. No shared layer exists.

**North Star:** Every developer working with AI agents uses DDx, or tools built
on DDx, to manage the documents that drive those agents.

## Principles

See `docs/helix/01-frame/principles.md`. The load-bearing ones:

Operating principles are the choices DDx makes in response to the physics above.

1. **Platform, not methodology** — DDx provides primitives; workflow tools provide opinions.
2. **Project-local by default** — install touches the project, not the machine.
3. **Artifacts are the product (documents primary, other media supported)** — code is output; artifacts are what you maintain.
4. **Bead-driven work** — beads are the unit of work; the queue is the interface.
5. **Cost-awareed throughput** — optimize closed beads per dollar, not raw capability.
6. **Git-native, file-first** — plain files, standard git, no lock-in.
7. **Agent-agnostic through Fizeau** — DDx consumes one Fizeau contract;
   capable harnesses plug into Fizeau rather than DDx.
