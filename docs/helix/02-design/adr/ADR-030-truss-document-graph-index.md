---
ddx:
  authoring:
    home: repo
  id: ADR-030
  depends_on:
    - FEAT-030
    - FEAT-007
    - FEAT-028
    - ADR-006
---
# ADR-030: Truss as the Document Graph Index, Through One Pinned Python Child

**Status:** Proposed, revised 2026-12-12 after review. The owner chose Truss.
**Date:** 2026-12-12

## Problem

FEAT-030 needs a graph of governed documents with typed links and requirement
citations. The owner asked that Truss (`DocumentDrivenDX/truss`, 0.0.58)
power it. The vision says DDx is "not a database", and the plain CLI must work
with no database. Truss's graph interface (its ADR-011, CONTRACT-016) is
implemented in the Python host. The Go host implements only
`installation.inspect`, and its generic `RunOperation` speaks protocol 0.1 while
the graph operations are `truss-host/0.2`.

## Decision

1. **Derived index.** The index holds nothing the files do not. DDx never reads
   it to decide anything and no CLI command touches it. Git stays the source of
   truth. This is the one allowed exception to "not a database" (vision 2.5.0).
2. **Go owns everything but graph storage.** Go parses documents, keeps an
   immutable snapshot, serves a separate read-only loopback listener, and guards
   access (SD-026). Truss answers neighborhood, closure, and citation questions.
3. **One pinned Python child over stdio.** Go starts `umf-truss==0.0.58` from a
   user-installed environment outside any checkout and speaks line-delimited JSON.
   The child starts a private PostgreSQL 18.6 on a Unix socket through
   `truss.LocalPostgres`. No external DSN, no TCP, no auto-install.
4. **Truss is optional and visible.** The page header always says whether Truss
   is ready, starting, not installed, unavailable (with the reason), or off. When
   it is not ready the Go reader shows documents and direct links with a notice.
   There is no second graph engine: closure, citations, and requirement pages
   need Truss.
5. **One complete snapshot per refresh.** Records carry the snapshot id; one
   final write publishes it; readers use only the id they were told. Old
   snapshots are deleted through Truss groups.
6. **Never delete on refusal.** A start refusal (directory leased, an existing
   `postmaster.pid`, version mismatch) means "Truss unavailable". DDx keeps the
   files and never removes a data directory. State lives in
   `$XDG_STATE_HOME/ddx/doc-index/`, never in `ddxroot.Path` (which prefers an
   in-repo `.ddx/`) and never inside a checkout.

## Why We Chose This

### What Truss adds over an in-memory Go graph

For a few hundred documents, little today. Stemma is 190 documents, 300 nodes,
and 1,713 edges; an in-memory graph answers every first-version question in
milliseconds, and a throwaway mapping of either corpus ran in 0.1 to 0.3 s. Text
search and stale state are not Truss capabilities and stay in Go.

What would make Truss worth its cost is what a store gives and a snapshot does
not: edge history with actor and time, one key space across projects, queries as
data rather than Go code, and a common substrate with the rest of the family.
None is in the first version. The in-memory snapshot remains the source for the
fallback and the check on Truss's answers.

### Over a Python HTTP server

It needs the same Python, `uv`, Truss, Weft, and pgserver setup, and adds a
second network security boundary or a second copy of the guard logic. A stdio
child has no port.

### Over a Go host (cgo over Weft)

It needs a Rust toolchain and cgo in every DDx build, and its operations are not
there: only `installation.inspect`, protocol 0.1 against graph 0.2. Revisit when
Truss ships graph operations for Go; the child is behind one Go interface.

### Over direct SQL from Go

It bypasses Weft's compile and check, the installed routines, receipts, and the
journal, and ties DDx to the layout.

### Over an external PostgreSQL, per-file updates, and a watcher

All deferred. Each adds failure modes (shared databases, partial updates, missed
events) the first version does not need.

## Consequences

**Cost**

- Python 3.11+, `uv`, and a one-time pinned install of `umf-truss==0.0.58`
  (`umf-weft` 0.4.59, `psycopg` 3.3.7, and the `pgserver-pg18` 18.6.1 wheel from a
  GitHub release asset). DDx prints the commands and does not run them.
- PostgreSQL 18.6 is the tested server; later 18.x are admitted, not tested.
  Truss is experimental and tested on Linux and macOS.
- `truss.graph` is not exported from the `truss` package; the child imports it
  at the pinned version. Request a public export upstream.
- Group writers are serialized and a group takes at most 1,000 operations; an
  edge put is two operations.
- A refresh rewrites the whole snapshot. Fine at this size; the trial measures it.
- Cold start (database initialization) is slow and has its own limit, separate
  from the request timeout.

**Good:** typed catalog and enforced keys; a seam for history and cross-project
use later; the CLI and the Go reader are unchanged.

**Drift signals:** a CLI command that reads the index; graph logic growing in the
Python child; a second document parser; Truss files inside a repository.

## Assumptions

- A Stemma snapshot loads in 60 s or less and a 200-node closure takes 200 ms or
  less. If not: plain relationships, a different batch size, or Go only.
- A one-time local install is acceptable (owner question, assumed yes).
- Links between HELIX and Stemma are not needed on day one (owner question,
  assumed no).

## Validation

**Result:** not tested. The trial (SD-026 §Trial) has pinned inputs and exact
commands; it has not run because the build computer had no database capacity.
The build does not start until it is recorded.
