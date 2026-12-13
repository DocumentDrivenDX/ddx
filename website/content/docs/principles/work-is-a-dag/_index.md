---
title: Work Is a DAG
weight: 5
---

# Work is a DAG

> Work is not a list. It is a directed acyclic graph.

## The principle

Tasks have prerequisites, blockers, and downstream consequences, and
pretending otherwise produces either false serial ordering (slow) or
chaotic parallelism (broken). A directed acyclic graph is the honest
data structure: each unit of work names what must exist before it
starts and what becomes possible once it finishes.

Explicit dependencies show which documents govern a change and which
documents need review after it. They also show where work can proceed
independently.

## Evidence

- **REF-022 — CPM/PERT (1957–1958).** Project work modeled as nodes
  (tasks) and edges (dependencies); the longest path through the graph
  is the critical path. Seventy years of project management practice
  has not produced a better abstraction.
- **REF-023 — Bazel.** Every build action is a node with declared
  inputs and outputs; the dependency graph is hermetic and
  content-addressed. Incremental rebuilds, remote caching, and
  reproducibility all fall out of the graph being explicit.
- **REF-024 — Dask.** Generalizes the pattern to runtime computation:
  arbitrary Python work as a task graph, scheduled across cores or
  clusters. Independent branches run in parallel; dependent ones wait.
- **RSCH-005.** Three independent fields converged on the same
  abstraction because the abstraction is correct.

See `docs/helix/00-discover/research/RSCH-005-work-is-a-dag.md`.

## Using DDx

List governing documents in `depends_on`. The document graph shows the relationships, and `ddx doc validate` catches cycles.
