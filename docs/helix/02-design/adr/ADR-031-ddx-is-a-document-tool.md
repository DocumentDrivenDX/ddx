---
ddx:
  id: ADR-031
  authoring:
    home: repo
  depends_on:
    - product-vision
    - helix.prd
  status: accepted
---
# ADR-031: DDx Is a Document Tool

**Status:** Accepted
**Date:** 2026-12-12
**Decided by:** the owner

## Problem

DDx grew a work loop, a server with web pages, a work-item tracker and code that
commits, merges and repairs git. These are most of the code and most of the
trouble. They are not what DDx is used for.

- In the agent transcripts kept on the owner's machine, mostly from September to
  December 2026, about half of 607 DDx commands are `ddx doc` and the rest mostly
  `ddx bead`. None is a real run of `try`, `work`, `run` or `server`.
- The work loop succeeded in 10% of 6,017 recorded attempts in this repository.
  No success is recorded anywhere since August 2026.
- 37,165 of 42,242 commits in this repository only record DDx's own state.
- Landing work overwrote uncommitted changes, wiped the tracker file once, and
  corrupted git settings (AR-2026-07-13, tracker items `ddx-15c7a79a`,
  `ddx-2257460f`, `ddx-c47e6f0f`).

## Decision

The owner gave five answers on 12 December 2026.

1. **The work loop is deleted.** `ddx try` and `ddx work` are not moved into
   Fizeau or anywhere else.
2. **`ddx server` and its web pages are deleted.** The document browser
   (`ddx doc browse`, FEAT-030) is the only web page that stays.
3. **The tracker is deleted entirely.** In the owner's words: "Yes retire it but
   don't bake in any dependency on issues or other bead systems. Delete it
   entirely." DDx has no tracker, names no replacement, and reads no tracker
   data.
4. **Run records leave the checkout.** The 2.2 GB under `.ddx/executions`,
   `.ddx/runs` and `.ddx/plugin-dispatches` is removed from the tree. Git history
   is not rewritten.
5. **`exec`, `metric`, `ac`, `log` and `status` are deleted** as well.

Two things follow from the owner's original request, "drop the git machinery"
and "lift the fizeau wrapper out":

- DDx writes nothing to git. It reads git to show a document's history, its
  differences and what changed. `ddx doc history`, `ddx doc diff` and
  `ddx doc changed` stay.
- DDx starts no agent and does not link Fizeau. `ddx run` goes with the loop.
  Running an agent is Fizeau's job.

## What stays

The document library, the document graph, validation, audit and prose checks, the
document browser, personas, skills, plugins, and `init`, `install`, `update`,
`upgrade` and `doctor`.

## Consequences

- A project that uses `ddx bead` loses the commands when it upgrades. Its files
  stay: no DDx version deletes, converts or rewrites `.ddx/beads.jsonl`, its
  archive or its attachments. A project that still needs the commands stays on
  the last release that has them.
- Anyone who installed the DDx background service must remove it with the old
  version before upgrading.
- DDx offers no unattended work, queue or record of agent runs.
- Settings for removed features are ignored and kept on disk, so that old
  projects still load.
- The code is removed in several pull requests. Until each one merges, the
  commands are still in the binary but are no longer supported. The order is in
  `docs/helix/02-design/plan-2026-12-12-ddx-scope.md`.
- A specification becomes a short "withdrawn" stub in the pull request that
  deletes its code, and not before. Its id is never reused. ADR-004, 005, 006,
  007, 021, 022, 023, 024, 026, 028 and 029 are replaced by this decision at that
  point. ADR-002 is amended to cover only the document browser page.

## Reading an old run record

Run records left the checkout in December 2026. Commit `834e35dfb3` on `main` has all
that were still tracked. Reading them needs a full clone, not a shallow one.

```sh
git ls-tree --name-only 834e35dfb3 .ddx/executions/
git show 834e35dfb3:.ddx/executions/<attempt-id>/result.json
```

Records removed before that, on 10 May 2026, are in `d367772b9c`. To find a record in neither,
use `git log --all -- '.ddx/executions/<attempt-id>/*'`. Files that were never committed
exist only on the machine that made them.

## Alternatives

| Option | Why not |
| --- | --- |
| Move the loop into Fizeau | It moves the part that fails most, and ties a single-call tool to tracker and git rules |
| Keep a smaller tracker, or wrap another one | The owner wants no tracker and no dependency on one |
| Keep the server as a read-only interface | No user was found. The commands already print JSON |
| Rewrite history to shrink clones | It breaks every clone and every recorded commit id |

## How we know it is done

`ddx` creates no commits, branches, tags, worktrees or git settings. It links no
agent, GraphQL or Tailscale package. Its only listener is `ddx doc browse`. No
command, setting or generated file mentions a tracker.
