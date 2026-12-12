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
    - ADR-026
---
# ADR-030: Truss as the Document Graph Index, Reached Through a Python Sidecar

**Status:** Proposed (2026-12-12). The owner chose Truss; this ADR records how,
what it costs, and what the trial must confirm before the build starts.
**Date:** 2026-12-12

## Problem

FEAT-030 needs a graph of governed documents with finer nodes than a file
(requirements, sections), typed edges, broken and duplicate links, history, and
room for more than one project. The owner asked that Truss
(`DocumentDrivenDX/truss`, v0.0.58), the PostgreSQL graph engine in the same
product family, power it. The vision says DDx is "not a database", FEAT-028 is
deferred, and the plain CLI must work with no database. Truss's graph interface
(its ADR-011, CONTRACT-016) is Python-only today and DDx is Go.

## Decision

**D1. A derived index, never a store.** The document browser reads a Truss
graph that DDx builds from the files in the checkout. The index holds nothing
the files do not hold. It can be deleted and rebuilt, and no CLI command reads
it. Git remains the source of truth. This is the one exception to "not a
database" in the vision (2.5.0).

**D2. Access through a sidecar.** `ddx server` starts one child process, the
**docindex sidecar**, a small Python program kept in this repository
(`tools/docindex-sidecar/`) that imports `umf-truss` at a pinned version. Go and
the sidecar speak line-delimited JSON over the child's stdin and stdout: one
request per line, one response per line, with a request id. The Go side owns
parsing documents, mapping them to graph changes, and the HTTP and GraphQL
surface. The sidecar only applies changes and answers graph reads.

**D3. Who runs PostgreSQL.** The sidecar starts a private PostgreSQL 18 through
`truss.LocalPostgres` (the pgserver wheel), on a Unix socket only, with its data
directory under the DDx per-project data root (`ddxroot`), never inside the
repository. An operator may instead give a DSN for their own PostgreSQL 18.6 or
later with `--doc-index-dsn`; DDx then installs nothing into that server beyond
the Truss schema it already owns. DDx never listens on TCP for the index and
stops the private server when the sidecar exits.

**D4. An interface in Go, two implementations.** The server depends on a Go
interface (`DocIndex`) for the questions in FEAT-030. One implementation wraps
`internal/docgraph` in memory and is always available. The other talks to the
sidecar. A single conformance test runs both. When the sidecar is missing,
fails to start, or is not installed, the server uses the in-memory
implementation for the questions it can answer and marks the others
unavailable. The CLI uses `docgraph` directly and never sees the interface.

**D5. Edges are association relationships.** Documents, requirements, and
sections are UMF records keyed by a string `id`. Each edge kind is a UMF
relationship with an association record keyed by a deterministic string, so an
edge can be put, deleted, listed, and journaled by key. This is provisional:
Truss refuses association relationships in its query and traversal today, so
transitive closure is done by repeated neighborhood reads in the sidecar. The
trial measures that against plain relationships queried by Weft. If plain
relationships win, only the sidecar and the catalog change.

**D6. The index is rebuild-only on any doubt.** On a Truss version change, a
catalog digest change, an unreadable data directory, an unknown installation
state, or a recorded revision that is not an ancestor of HEAD, DDx discards the
data directory and rebuilds. It never migrates or repairs an index.

**D7. Loopback by default.** The browser's endpoints bind to loopback. The
Tailscale listener (ADR-006) is not started for the browser unless the operator
passes an explicit flag. Detail is in SD-026 §Safety.

## Why We Chose This

### What Truss adds over the in-memory Go graph

For a few hundred documents, almost nothing today. `internal/docgraph` builds
the graph in memory and answers dependencies, dependents, and staleness in
milliseconds for 190 documents and 2.1 MB. The finer node set for Stemma
(190 documents, 110 requirements, about 2,100 sections) is roughly 2,400 nodes
and 4,000 edges, which also fits in memory trivially.

| Capability | In-memory Go | With Truss | Worth it today? |
|---|---|---|---|
| Dependencies, dependents, stale, broken links | Done, milliseconds | Same answers, plus a network hop | No |
| Requirement and section nodes | Easy: more structs | Typed catalog; engine-enforced keys and endpoints; enforcement report | Marginal |
| Text search | Substring scan, under 10 ms for 2 MB | No full-text capability found in the interfaces read (trial confirms) | No. Search stays in Go |
| History of the graph (when did this link appear) | Rebuild the graph at each revision from git | Per-edge journal with actor and time; `history.revisions`, `feed.read_after` | Partly. The journal only starts at first load unless history is backfilled commit by commit, which git already holds |
| Cross-project links and one query space | A merge layer in Go over several graphs | One store, one key space | Prospective. No `ddx.id` link crosses projects in HELIX or Stemma today |
| New questions as queries | New Go code each time | Weft relationship queries | Not yet. Queries refuse association edges today |
| Shared substrate for other tools (HELIX, Batten, agents) | None | The same engine and catalog language the rest of the family uses | Strategic, not a browser need |
| Startup and persistence | Rebuild per start, tens of milliseconds expected | Persistent; but a rebuild-or-update step on start | No |

The reasons to proceed are the owner's decision, alignment with the UMF and
Truss substrate the family is standardizing on, and the capabilities that start
to pay once the corpus or the question set grows: edge history, cross-project
resolution, and queries as data. The costs are real and listed under
Consequences. Because of D4 the in-memory implementation remains as fallback and
as the oracle that checks the Truss one.

### Over a Go host (cgo over Weft's C library)

Truss ships a Go host (`hosts/go`, pgx plus `weft-ffi`). Today it implements
only `installation.inspect`; the graph operations of CONTRACT-016 exist for the
Python host and are "later steps" for Go. Using it would also need a Rust
toolchain to build `libweft_ffi.a` and cgo in every DDx build, which breaks the
cgo-free cross-compile for Windows, macOS, and Linux. Rejected for now. When the
Go host carries the graph operations, the sidecar can be replaced behind D4
without touching the server or the UI.

### Over the Rust `truss` CLI, one process per call

Same gap: the CLI exposes the host operations that exist, which do not yet
include the graph interface. One process per call also costs a connection and a
savepoint each time. Rejected.

### Over direct SQL from Go into the `truss` schema

Truss writes go through installed routines and group operations that carry
receipts, the journal, and the closure checks (ADR-011 D8). Direct SQL would
bypass all three and tie DDx to the layout. Rejected.

### Over not using Truss at all

The owner has decided against this, and D4 keeps it available as the fallback.
It would be the better engineering choice for the browser alone at this scale;
that is stated here so the choice is made knowingly.

## Consequences

**Cost, stated plainly**

- A Python 3.11+ runtime and the `umf-truss` package (with `psycopg` and, for the
  private server, the pgserver wheel) are needed for the index. The pgserver
  wheels are GitHub release assets, not on PyPI, in the version we read. The
  sidecar is installed by a pinned `uv` environment under the DDx data root;
  `ddx doctor` reports it missing without failing.
- PostgreSQL 18.6 or a later 18.x is the only qualified server. The private
  server adds a disk footprint and a process to supervise.
- Truss is marked experimental, tested on Linux and macOS only. Windows gets the
  in-memory fallback.
- `truss.graph` is not exported from the `truss` package yet. The sidecar imports
  an internal module. DDx needs Truss to export a stable graph API before the
  sidecar ships. This is an upstream dependency (open choice 3 in SD-026).
- Group writers are serialized per installation and a second writer is refused
  `busy`. The sidecar is the only writer and queues internally.
- A group is limited to 1,024 operations in the owned profile. A 10,000-node
  load runs in batches.
- Catalog changes need an accepted catalog revision, which is a provisioning
  step. Adding a node or edge kind later is a rebuild (D6), not a migration.

**Good**

- The graph model is declared once as UMF and validated by the engine.
- History, cross-project resolution, and queries are available without a
  second system when they are wanted.
- The server keeps working, with fewer answers, when the index does not.

**Drift signals to watch**

- A CLI command that reads the index. Anything in the index that is not
  derivable from files. Graph logic added to the sidecar instead of Go. A
  second implementation of the document parser.

## Assumptions

- The first load fits the budget in FEAT-030 (60 seconds for the target
  corpus). Invalidated by the trial; then batch size, a bulk path, or D5
  change.
- Neighborhood reads are fast enough for transitive closure of 200 nodes under
  200 ms. Invalidated by the trial; then plain relationships and Weft queries
  (D5).
- Truss will export a graph API for Python. Invalidated if it will not; then
  pin the internal module and accept the break risk, or revisit.

## Validation

**Result:** not tested. The throwaway trial (SD-026 §Trial) loads the HELIX and
Stemma documents into a disposable PostgreSQL 18.6 and runs the six questions.
It has not run: the build host was reassigned, so the commands and the
extracted node and edge data are handed over (SD-026 §Trial). The build does not
start until the trial results are recorded in SD-026 and meet or revise the
budgets above.

## Concern Impact

- **Security**: a local server over private repositories. Loopback default,
  tsnet opt-in, Host check, sanitized rendering, no write. SD-026 §Safety.
- **Operability**: one more child process and a data directory. SD-026 §Index
  lifecycle.
- **Platform**: the index is Linux and macOS only.
