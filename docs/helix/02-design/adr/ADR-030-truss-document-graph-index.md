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
# ADR-030: Truss as the Document Graph Index, Embedded as a Go Module

**Status:** Proposed, revised 2026-12-12.
**Date:** 2026-12-12

## Problem

FEAT-030 needs a graph of governed documents with typed links, requirement
citations, and links between projects. The owner asked that Truss
(`DocumentDrivenDX/truss`) power it, and that the user install nothing: no
Python, no `uv`, no database. The vision says DDx is "not a database", and the
plain CLI must work with no database.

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

## Decision

1. **Derived index.** The index holds nothing the files do not. No CLI command
   reads or starts it. Git stays the source of truth. This is the one allowed
   exception to "not a database" (vision).
2. **Go owns everything but the Truss copy of the graph.** Go parses, resolves
   links across projects, keeps one immutable snapshot with the graph in memory
   and one traversal, serves a separate read-only loopback listener, and guards
   access (SD-026).
3. **Truss is a Go module inside the `ddx` binary.** No child process, no
   interpreter, no install step. DDx depends on one interface with two
   operations: replace a project's snapshot, and read the neighbours of a node
   (SD-026 §Store Interface). The in-memory fake and the Truss adapter implement
   it. Persistence, batching, cleanup after interruption, and PostgreSQL
   ownership are on the Truss side.
4. **A private PostgreSQL arrives inside the binary.** The server tree for the
   build's OS and architecture, a Unix socket in a private directory, no TCP, no
   external DSN, nothing for the user to do. Signing, Linux compatibility, size,
   and licence notices are proven first (SD-026 slice 0). Windows has none.
5. **Truss is optional and visible.** The page header says whether Truss is
   loading, ready, unavailable (with the reason), or off. Every first-version
   answer, including closure and requirement citations, works from memory.
6. **ddx publishes one set snapshot; Truss is a copy.** Readers use Truss only
   when it holds the set they are reading; otherwise memory. So Truss needs no
   atomicity across projects, and a slow load blocks nothing.
7. **ddx deletes nothing on failure.** Any Truss error means "unavailable". The
   one directory ddx gives Truss is under `$XDG_STATE_HOME/ddx/doc-index/`, never
   in `ddxroot.Path` (which prefers an in-repo `.ddx/`) or a checkout.

## What DDx needs from the Truss module

Requirements on Truss, to be agreed with its maintainers.

1. A Go package that opens on a directory, replaces one project's nodes and edges,
   returns a node's incoming or outgoing edges, and closes (CONTRACT-016 on the
   Go host). Edges may cross projects, and projects are replaced in any order.
2. Neighbour reads that work on the catalog used. CONTRACT-016 limits them to
   association edges, and 0.0.58 refused every one in the trial.
3. Speed: a Stemma-sized project (300 nodes, 1,603 edges) replaced within 10 s
   (today's load is 35 to 40 s) and a neighbour read within 1 ms.
4. The PostgreSQL lifecycle: atomic unpacking per digest; one owning process per
   cluster, a second refused; the server ends when its owner ends, even if
   killed; a new directory, rebuilt from the next replace, when the PostgreSQL
   major version or catalog is incompatible (the index is derived, so no
   `pg_upgrade`); no deletion on refusal.
5. A build with no Rust toolchain or cgo in a DDx build, for example Weft as WASM
   under a pure-Go runtime. Release targets are cross-built for Linux and Windows
   and built on macOS runners for macOS (`release.yml`).
6. An exported API and a stable version pin.

## Why We Chose This

### What Truss adds over an in-memory Go graph

For a few hundred documents, nothing the first version needs: memory answers
every question in milliseconds. Truss is included because the owner requires it.
What it can add later is edge history with actor and time, queries as data, and a
common substrate with the rest of the family. Meanwhile the memory answers check
its answers.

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

- The `ddx` binary grows by the PostgreSQL server tree (37 MB unpacked in the
  Python wheel; compressed size measured in slice 0). Every user pays it.
- DDx gains Truss and its dependencies. Truss is experimental and tested on Linux
  and macOS.
- The graph is held twice, in memory and in PostgreSQL, and each refresh rewrites
  the Truss copy.

**Good:** one key space across projects; the CLI and the browser's answers do not
depend on Truss; no user setup.

**Drift signals:** a CLI command that reads the index; a second traversal or
graph model; persistence or recovery code in `docbrowser`; Truss files inside a
repository; a DDx build step that needs Rust.

## Assumptions

- Truss delivers the needs above. Until it does, the browser answers from memory.

## Validation

**Result:** partly tested. Truss 0.0.58 through its Python host accepted the real
nodes and edges, including links across projects, refused every neighbour read,
and loaded Stemma in 35 to 40 s (SD-026 §Trial). The Go module, embedding, and
packaging are untested.
