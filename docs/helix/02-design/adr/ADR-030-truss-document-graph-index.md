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

Truss today (0.0.58, read 2026-12-12):

- The graph interface (ADR-011, CONTRACT-016) runs in the Python host only.
- A Go host exists in `hosts/go` (ADR-010 D4, CONTRACT-015, slice 1). It runs on
  a caller's `pgx` transaction, speaks `truss-host/0.1`, and implements only
  `installation.inspect`. Graph operations are `truss-host/0.2`.
- It reaches Weft through cgo over a static `libweft_ffi.a` built from a Weft
  checkout.
- It supplies no PostgreSQL. The local PostgreSQL (`LocalPostgres`) is Python and
  comes from the `pgserver-pg18` wheel.
- Its ROADMAP lists the graph interface on the Go host as a later step.
- Its PGlite prototype (`packages/browser`) is marked not distributable and holds
  no relationships. Change-feed CONTRACT-006 is a draft, partly proposals.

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
4. **One interface, two operations:** replace the generation, and read what
   follows a position (SD-026 §Sync). The server needs no neighbour read.
5. **ddx's own store first, Truss when ready.** An in-memory implementation ships
   first. The Truss adapter replaces it when Truss meets the needs below; nothing
   in the page changes.
6. **Truss is a library inside `ddx`.** It starts and stops its private
   PostgreSQL as a subprocess, on a Unix socket, with no TCP and no external DSN;
   the user never installs or runs anything. Signing, Linux compatibility, size,
   licence notices, and recovery after `ddx` is killed are proven first (SD-026
   slice 0). Windows and Intel Macs have no server build and keep ddx's own
   store.
7. **A separate loopback listener at a fixed address,** so browser storage has one
   origin; sign-in by a header token held in memory (SD-026 §Listener).
8. **ddx deletes nothing on failure.** Any Truss error means "unavailable" and
   ddx's own store serves.

## What DDx needs from the Truss module

Requirements on Truss, to be agreed with its maintainers.

1. A Go package that opens on a directory, replaces all projects' records as one
   generation or not at all (one call, or one transaction spanning per-project
   replaces), returns the changes after a position or says to reset, and closes.
   Records may refer across projects. Replace writes only differences (there is no
   bulk load). `Links` and `Walk` go unused: the page queries its own copy.
2. A change feed (CONTRACT-006) with an explicit epoch and retention-gap answer.
3. Speed: HELIX and Stemma together (417 nodes, 1,750 edges) replaced within 2 s
   and changes answered within 0.5 s. Plausible for few changes; not shown for a
   first full load (the trial took 35 to 40 s).
4. The PostgreSQL lifecycle: atomic unpacking per digest; a server left running
   is picked up by the next open and stopped by the last close; a new directory, rebuilt from the next replace, when the PostgreSQL
   major version or catalog is incompatible (the index is derived, so no
   `pg_upgrade`); no deletion on refusal.
5. A build with no Rust toolchain or cgo in a DDx build, for example Weft as WASM
   under a pure-Go runtime. Release targets are cross-built for Linux and Windows
   and built on macOS runners for macOS (`release.yml`).
6. An exported API and a stable version pin.
7. Later, if ddx is to drop its own page apply code: a distributable browser
   client that holds relationships.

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

Smaller binary, but it needs network and a download step the user can see.
Kept as the fallback if the embedded size is refused (SD-026 §Open Choices).

### Over an external PostgreSQL, per-file updates, and a watcher

All deferred. Each adds failure modes the first version does not need.

## Consequences

**Cost**

- The `ddx` binary grows by PGlite (about 5.4 MB gzipped) and, with Truss, by the
  PostgreSQL server tree (37 MB unpacked in the Python wheel; compressed size
  measured in slice 0). Every user pays it.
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

**Result:** partly tested. Truss 0.0.58 through its Python host accepted the real
nodes and edges and loaded Stemma in 35 to 40 s; its refused neighbour reads are
a Truss fault (SD-026 §Trial). PGlite 0.6.3
under Node loaded both projects in 0.12 s (§Size and Speed). The Go module,
packaging, sync, and PGlite in a browser are untested.
