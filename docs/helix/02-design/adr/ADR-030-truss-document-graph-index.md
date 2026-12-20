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
# ADR-030: Truss as the Document Graph Index, Synced to a Local-First Browser Copy

**Status:** Proposed, revised 2026-12-12.
**Date:** 2026-12-12

## Problem

FEAT-030 needs a graph of governed documents with typed links, requirement
citations, and links between projects. The owner asked that Truss
(`DocumentDrivenDX/truss`) power it, that the user install nothing (no Python, no
`uv`, no database), and that the browser sync with Truss and keep a full copy in
browser storage with PGlite, local-first. The vision says DDx is "not a
database", and the plain CLI must work with no database.

Truss today (0.0.58) has the graph interface in its Python host only, and its
PGlite prototype is not distributable. Its Go interface is reviewed but not built
(CONTRACT-015, branch `easel/truss-go-embed` at `592be1d2`):

- Package `truss`, on a caller's `pgx` transaction: `Replace` of the complete set
  of projects, and `Changes`, one streamed answer with its position at the end. No
  node, link, or walk reads.
- Optional package `local`: a private PostgreSQL as a child process, the
  installation, and the catalog. Several processes may join one store.
- Weft runs as WebAssembly in Go (0.32 MB compressed), with no C toolchain.
  PostgreSQL builds ship as a Go module from `DocumentDrivenDX/pgserver`, 4.3 to
  5.0 MB compressed, for macOS arm64 and Linux arm64 and amd64.

## Decision

1. **Derived index.** The index holds nothing the files do not. No command except
   `ddx doc browse` reads or starts it. Git stays the source of truth. This is the
   one allowed exception to "not a database" (vision); it covers the browser
   copy.
2. **The page reads its own copy.** PGlite in browser storage holds every loaded
   project; browsing, links, citations, stale, and search are queries over it,
   with the server running or not. Refresh, changes since a revision, history,
   and diff need the server. The first version is read-only.
3. **The server's job is sync.** Go parses, resolves links across projects, and
   publishes all projects as one generation. The page takes the whole generation;
   changes after a position come later (slice 4).
4. **One interface, two operations:** replace the complete set, and stream what
   follows a position, or "not ready" or "start over" (SD-026 §Sync). A position
   from before a restart starts over; another old one may get changes. The server
   needs no neighbour read.
5. **Truss is the store.** The in-memory experiment ended when the Truss adapter
   proved the contract above: an emptied library is replaceable through explicit
   scope removal, positions survive a restart within their run, and nothing in
   the page changes.
6. **Truss is a library inside `ddx`.** It starts and stops its private
   PostgreSQL as a subprocess, on a Unix socket, with no TCP and no external DSN;
   the user never installs or runs anything. Signing, Linux compatibility,
   and recovery after `ddx` is killed are proven first (SD-026
   slice 0). A platform without a server build fails at open and the command
   reports it; ddx keeps no second store.
7. **A separate loopback listener at a fixed address,** so browser storage has one
   origin; sign-in by a header token held in memory (SD-026 §Listener).
8. **ddx deletes nothing on failure.** A Truss error surfaces to the terminal or
   the page as one error; the last published graph stays until a successful
   replacement, and files are left alone.

## What DDx needs from the Truss module

The reviewed interface covers replace, changes, the lifecycle, and a build without
C. ddx commits the catalog bundle and keeps one store per workspace. Still needed:

1. The module itself.
2. HELIX and Stemma together replaced within 2 s and changes answered within
   0.5 s; a full first load in that time is unproven.
3. Proof off Linux amd64 (slice 0).

## Why We Chose This

### What Truss adds

For a few hundred documents, ddx's own sync does the job. Truss is included
because the owner requires it. It adds a durable change feed with positions that
survive a restart, edge history, and a common substrate with the family.

### Over a pinned Python child

The owner rejected it: it needs Python, `uv`, Truss, Weft, and pgserver on each
computer.

### Over a Python HTTP server or direct SQL from Go

The first needs the same install and adds a second network boundary. Direct SQL
bypasses Weft's compile and check, the installed routines, receipts, and the
journal.

### Over fetching PostgreSQL on first use

It needs network and a download step the user can see, to save about 5 MB.

### Over an external PostgreSQL, per-file updates, and a watcher

All deferred. Each adds failure modes the first version does not need.

## Consequences

**Cost**

- The `ddx` binary grows by PGlite (about 5.4 MB gzipped) and, with Truss, by the
  server (about 5 MB) and Weft (0.32 MB). Every user pays it. PostgreSQL security
  updates reach users when ddx raises the version and releases; its licence
  notice ships.
- The full text of private documents sits unencrypted in the browser profile
  (SD-026 §Safety).
- The graph is held in the files, the store, and the browser.
- DDx gains PGlite and, later, Truss. Truss is experimental and tested on Linux
  and macOS.

**Good:** the browser works with the server stopped; no per-view server calls;
one key space across projects; the CLI is unchanged; no user setup.

**Drift signals:** a CLI command that reads the index; a graph query in Go; a
page read that calls the server; a write route on the listener; Truss files
inside a repository; a DDx build step that needs Rust.

## Assumptions

- Truss delivers the needs above. Until it does, ddx's own store syncs the page.
- PGlite on IndexedDB meets the targets of SD-026 §Size and Speed.

## Validation

**Result:** Truss 0.2.0 Go `Graph.ApplyBatch` (CONTRACT-016) replaced
`Graph.Replace` on 2026-12-20, lifting the 16 MiB whole-library ceiling. Because
`graph_apply_batch` permits only one batch per SQL transaction (`second_write`),
the adapter uses two real Truss 0.2.0 `local.Store` slots (`slot-a`, `slot-b`)
selected by an fsynced atomic `active` pointer (guarded by a cross-process
`slots.lock` flock, fail-closed `pointerUncertain` reconciliation that never
deletes or mutates either slot until the on-disk pointer is durably synced,
restored if needed, and re-read, plus `removeSlotIfInactive` and timeout-safe
abandoned-slot cleanup), keeping single-batch warm updates (up to 256 ops /
2 MiB) in place without an epoch swap and staging multi-batch refreshes outside
reader locks with a corpus-scaled HTTP write budget (`max(45s, items * 25ms)`)
that dynamically includes restart-retained scopes. Cold first-start and warm
multi-batch HTTP refresh (300 edited docs) measurements on invented corpora
stayed under the unchanged 1,200 MB simultaneous Go + PostgreSQL PSS cap at both
25,000 documents (397.5 MB cold, 822.6 MB warm; 2m10s warm refresh) and 100,000
documents (875.5 MB cold, 1,178.8 MB warm — 21.2 MB margin measured with no
concurrent full `/api/sync`; 9m23s warm refresh, 37.1 MB serialized Truss wire
JSON); see SD-026 §Size and Speed. Truss 0.0.58's earlier Python host trial took
35–40 s on Stemma, and PGlite 0.6.3 under Node loaded HELIX and Stemma in
0.12 s. Full browser-side PGlite copy at 25k–100k documents remains separate
future work.
