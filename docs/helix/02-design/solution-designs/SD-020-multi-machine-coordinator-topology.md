---
ddx:
  authoring:
    home: repo
  id: SD-020
  depends_on:
    - FEAT-002
    - FEAT-006
    - API-001
    - SD-019
---
# Solution Design: Multi-Machine Land Coordinator Topology

**Status:** Superseded (2026-12-03)

Superseded by [AR-2026-12-03-feature-trim](../../06-iterate/alignment-reviews/AR-2026-12-03-feature-trim.md). Multi-machine landing is not in the active product. The text below is history.

## Purpose

Define the operator-visible contract for running `ddx-server` on multiple
machines against the same project. Each machine runs its own land coordinator;
a shared git remote is the serialization point that prevents conflicting
landings without any machine-to-machine coordination protocol.

> **Single-node vs multi-machine:** By default, `ddx try` / `ddx work` operate
> in single-node mode (FEAT-010 default): `Land()` performs only a local
> worktree-merge and holds no network I/O. The fetch → merge → push lifecycle
> described throughout this design is specific to multi-machine coordinator mode
> and applies only when multiple machines share a git remote as a serialization
> point. Single-node drain never calls `git fetch` or `git push` as part of
> `Land()` or the queue loop.

## Scope

- One land coordinator per machine × project
- Push-to-origin as the distributed serialization point
- Conflict, divergence, and recovery paths
- Operator setup and daily commands

Out of scope:

- Cross-machine `beads.jsonl` replication (see ddx-e2f497c3 for framing)
- Cross-machine worker supervision or bead-claim visibility through the git
  land coordinator. Remote worker control is now specified separately by
  ADR-028 / FEAT-029 as the managed-node control plane; it does not change this
  document's git-remote landing contract.
- Cross-machine observability aggregation through the land coordinator
  (read federation is FEAT-026; managed-node derived views are FEAT-029)
- Cross-machine beads.jsonl concurrency (see ddx-2791dc4f)

## Topology Model

Each machine that participates in work work runs one `ddx-server`
process. That server hosts one land coordinator goroutine per registered
project. The coordinator owns the fetch → (fast-forward or merge) → push
sequence for all landings on that machine. When the target has not advanced
since the worker started, Land() fast-forwards via `update-ref`. When the
target has advanced (because a sibling worker on either machine landed
first), Land() creates a `--no-ff` merge commit so the worker's original
commit is never rewritten and replay fidelity is preserved.

```
  eitri                           bragi
  ┌──────────────────┐            ┌──────────────────┐
  │  ddx-server      │            │  ddx-server      │
  │  land coordinator│            │  land coordinator│
  │  (project: ddx)  │            │  (project: ddx)  │
  └────────┬─────────┘            └────────┬─────────┘
           │ git push --ff-only             │ git push --ff-only
           └──────────────┐  ┌─────────────┘
                          ▼  ▼
                     origin (shared remote)
                     single source of truth
                     for target branch
```

Both coordinators are autonomous. Neither knows about the other. The remote
serializes them through the atomicity of `git push`.

## Setup

Each machine needs:

1. A local clone of the project with `origin` pointing at the shared remote.
2. `ddx server` running (or enabled as a user service per FEAT-002 and SD-019).
3. The machine's `ddx-server` registered with the project root so the land
   coordinator starts.

No additional configuration is required. Machines do not need to reach each
other; they only need write access to the shared `origin`.

## Project Identity (ddx-d30bc1a0)

Per `ddx-d30bc1a0`, each machine resolves project-scoped DDx state through
`ddxroot.Path()`, shorthand here for `ddxroot.Path(ctx, projectRoot)`, per
`ddx-06cbaa90` (presence-based DDx root resolution and per-project worktree
registry). For multi-machine coordination, participating clones SHOULD share
the same remote identity so convention-mode resolution converges on the same
`<host>/<owner>/<repo>` project key. The no-remote local fallback is
intentionally machine-local and is not a cross-machine identity contract.

That means each machine's coordinator reads and writes its own local
`ddxroot.Path()/beads.jsonl`, `ddxroot.Path()/executions/<attempt-id>/`, and
`ddxroot.Path()/worktrees.json`; the shared git remote coordinates landing, not
the project-state directory itself.

## Happy Path

1. Worker on machine A claims a bead (bead is marked claimed in local
   `ddxroot.Path()/beads.jsonl`; not yet visible on machine B).
2. Worker executes the bead in an isolated worktree.
3. Land coordinator on machine A: `git fetch origin`, compare local target
   tip to the worker's BaseRev. When equal, fast-forward the local branch
   via `update-ref` (no new commit). When advanced, merge via `--no-ff` in
   a temp worktree to produce a merge commit whose parents are
   `[currentTip, ResultRev]`. Then `git push --ff-only origin <target>`.
4. Push succeeds. Origin advances. Machine A closes the bead.
5. Machine B's coordinator will see the new tip on its next pre-claim fetch.

Each landed commit (or merge commit) carries the `Ddx-Attempt-Id` and
`Ddx-Worker-Id` trailers so post-hoc attribution is unambiguous across
machines. The worker's own commit always keeps its original parent (the
BaseRev the worker saw), so a later replay observes the same inputs the
worker saw at execution time.

## Conflict Path (Concurrent Push)

Two machines race: both complete a bead and attempt to push at roughly the
same time.

- **Winner** (push accepted): origin advances, bead is closed, history is
  linear.
- **Loser** (push rejected with non-fast-forward): the coordinator detects the
  rejection, preserves the iteration under `refs/ddx/iterations/<attempt-id>`,
  sets result status `land_conflict`, and unclaims the bead. The loser **never
  force-pushes**.

The unclaimed bead is now ready for retry from the new origin tip. Machine B's
worker (or machine A's next loop pass) will pick it up, fetch the updated base,
and run it again from scratch.

This is identical to the single-machine land-conflict path described in
FEAT-006 and API-001; push rejection from a remote is handled the same way as
a local fast-forward conflict.

## Divergence Path (Force-Push or Manual Ref Rewrite)

If someone force-pushes to the target branch on origin from outside DDx, the
affected machine's coordinator will detect a non-ff divergence on its next
`git fetch` before the merge step. The coordinator fails the submission with
a clear error and stops.

**DDx does NOT auto-force-push to recover.** Operator must reconcile manually:

```bash
git fetch origin
git log --oneline HEAD..origin/<branch>   # see what diverged
git reset --hard origin/<branch>          # realign local to origin
```

After realignment, `ddx-server` can be restarted (or the coordinator
re-enabled) and the work resumes from the current origin tip.

## Operator Commands

**See what other machines have landed:**

```bash
git fetch origin && git log --oneline HEAD..origin/<branch>
```

**Check active workers on each machine:**

```bash
# run on each machine individually
ddx server workers list
```

**Inspect a preserved conflict iteration:**

```bash
git show refs/ddx/iterations/<attempt-id>
```

**After manual divergence recovery:**

```bash
git fetch origin && git reset --hard origin/<branch>
# then restart ddx-server or re-enable the coordinator
```

## Bead Visibility Across Machines

Each machine's bead store (`ddxroot.Path()/beads.jsonl`) is local. A bead
claimed on machine A is not visible as claimed on machine B unless both
machines share or replicate `ddxroot.Path()/beads.jsonl` through external
means. This design does **not** address that
synchronization. In practice:

- For single-operator workflows, one machine drives the bead queue and the
  other machines run read-only or are idle.
- For peer-mesh workflows where multiple machines claim beads concurrently,
  bead-store concurrency must be solved first (ddx-2791dc4f) before
  multi-machine claiming is safe.

## Registry and Tombstoning

Each machine maintains its own project registry and handles its own coordinator
lifecycle. Registry deduplication and cleanup per machine follows ddx-23395b6a.
There is no cross-machine registry sync in this design.

## Relationship to SD-019

SD-019 defines the single-machine, multi-project topology: one `ddx-server`
process hosting multiple project coordinators on one host. SD-020 extends that
to multiple hosts: each host runs the SD-019 topology independently, and the
origin remote provides the only coordination point between hosts.

## Invariants

1. A coordinator **never force-pushes** to origin.
2. A coordinator always fetches from origin before its merge step.
3. A push rejection always results in preserve-under-ref + unclaim, never a
   retry with force.
4. The origin target branch is the single source of truth. Local branch state
   is always subordinate to origin after a fetch.
5. A worker's result commit is **never rewritten**. The coordinator uses
   merge commits (not rebase) when the target has advanced, so replay of the
   worker's commit sees the same parent and same inputs the worker saw at
   execution time.

## Validation

This design should be covered by integration tests that verify:

- two concurrent coordinators targeting the same origin: one lands, the other
  preserves and unclaims without force-pushing
- a coordinator that detects origin divergence (non-ff) stops and surfaces a
  clear operator-facing error
- the losing coordinator's preserved ref contains the exact iteration commit
  and the bead returns to `open` status

State paths in this document use `ddxroot.Path()` (shorthand for `ddxroot.Path(ctx, projectRoot)`) per `ddx-06cbaa90` (presence-based DDx root resolution and per-project worktree registry). The shared-remote model assumes each machine's local bead store lives at its own `ddxroot.Path()/beads.jsonl`, resolved from the same `git remote get-url origin` identity.


<!-- HELIX v0.26.0 required sections. The body above remains the record. -->

## Requirements Mapping

The requirements this design serves are the feature ids in the frontmatter and the behavior named in the body.

## Solution Approaches

The approach is the design already written above. This heading does not add a second design.

## Domain Model

The nouns and relationships are the ones already named in the body.

## System Decomposition

The parts are the components already named in the body.

## Traceability

Trace this design through its `depends_on` ids and the feature spec those ids name.
