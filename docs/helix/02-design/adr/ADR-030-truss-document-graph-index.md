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

**Status:** Proposed, revised 2026-12-12 after review and owner answers.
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
2. **Go owns everything but graph storage.** Go parses documents, resolves links
   across projects, keeps an immutable snapshot, serves a separate read-only
   loopback listener, and guards access (SD-026). Truss stores edges and
   answers neighborhood questions.
3. **Truss is a Go module inside the `ddx` binary.** No child process, no
   interpreter, no install step. DDx depends on one Go interface,
   `docbrowser/graphstore` (SD-026 §Store interface), implemented by a fake and
   by an adapter over the Truss module. Work starts against the fake.
4. **A private PostgreSQL arrives inside the binary.** The Truss module carries
   the tested PostgreSQL 18.6 server tree for the build's OS and architecture.
   On first use DDx unpacks it, checks its digest, runs `initdb`, and starts the
   server on a Unix socket in a private `0700` directory: no TCP, no external DSN,
   no password prompt, nothing for the user to do. It stops with the browser.
   Without Truss's local runtime, there is no database and the browser runs on
   the Go reader. Windows has none.
5. **Truss is optional and visible.** The page header always says whether Truss
   is ready, starting, unavailable (with the reason), or off. When it is not
   ready the Go reader shows documents and direct links, including links across
   projects, with a notice. Closure and requirement citation pages need Truss.
6. **One complete snapshot per refresh, across every loaded project.** Records
   carry the set-snapshot id; one final write publishes it; readers use only the
   id they were told. Old snapshots are deleted through Truss groups.
7. **Never delete on refusal.** A start refusal (directory leased, an existing
   `postmaster.pid`, version mismatch, running as root) means "Truss
   unavailable". DDx keeps the files and never removes a data directory. State
   lives in `$XDG_STATE_HOME/ddx/doc-index/` and the unpacked server in
   `$XDG_DATA_HOME/ddx/postgres/`, never in `ddxroot.Path` (which prefers an
   in-repo `.ddx/`) and never inside a checkout.

## What DDx needs from the Truss module

These are requirements on Truss, to be agreed with its maintainers; none is
decided here.

1. A public Go API for the graph interface (CONTRACT-016): group writes
   (`put_object`, `put_edge`, `delete_object`, `delete_edge`), `object` and
   `edge` reads by key, and `edges.neighborhood`, on `truss-host/0.2`.
2. Catalog install and accept from Go (today only `installation.inspect`).
3. A local PostgreSQL package with the lifecycle of Python's `LocalPostgres`
   (private socket directory, directory lease, refusal on an existing
   `postmaster.pid`, never deletes), carrying the server binaries.
4. A build that does not need a Rust toolchain or cgo in a DDx build. DDx
   releases are cross-compiled with `GOOS`/`GOARCH` from one runner (`release.yml`).
   The route named in ADR-010's reversal conditions, Weft as WASM under a pure-Go
   runtime, would satisfy this; prebuilt per-platform static libraries would
   still need a C toolchain.
5. An exported API (no internal packages) and a stable version pin.

The adapter is small: DDx supplies catalog data and Truss supplies everything
else. The interface in SD-026 is the whole surface DDx uses.

## Why We Chose This

### What Truss adds over an in-memory Go graph

For a few hundred documents, little today. Stemma is 190 documents, 300 nodes,
and 1,713 edges; an in-memory graph answers every first-version question in
milliseconds. Text search and stale state are not Truss capabilities and stay in
Go.

What a store gives and a snapshot does not: edge history with actor and time,
one key space across projects, queries as data rather than Go code, and a common
substrate with the rest of the family. The in-memory snapshot remains the source
for the fallback and the check on Truss's answers.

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

- The `ddx` binary grows by the PostgreSQL server tree. The Python wheel's
  installed tree measures 37 MB (17 MB `bin`); the compressed embedded size is
  not measured. Every user pays it, browser or not.
- First use runs `initdb`: seconds to a minute, shown as "starting".
- DDx gains Truss, `pgx`, and (by Truss's route) Weft as dependencies. Truss is
  experimental and tested on Linux and macOS.
- PostgreSQL 18.6 is the tested server. `initdb` refuses to run as root, which
  reports "unavailable".
- Group writers are serialized and a group takes at most 1,000 operations; an
  edge put is two operations.
- A refresh rewrites the whole snapshot. Fine at this size; the trial measures it.

**Good:** typed catalog and enforced keys; one key space across projects; the CLI
and the Go reader are unchanged; no user setup.

**Drift signals:** a CLI command that reads the index; graph logic growing in the
adapter; a second document parser; Truss files inside a repository; a DDx build
step that needs Rust.

## Assumptions

- Truss delivers the needs above. Until it does, the browser runs on the fake and
  the Go reader.
- A Stemma snapshot loads in 60 s or less and a 200-node closure takes 200 ms or
  less. If not: plain relationships, a different batch size, or Go only.

## Validation

**Result:** not tested. A trial of the data model and queries is running through
Truss's Python host on another machine (SD-026 §Trial); it does not test the Go
module, embedding, or PostgreSQL packaging. Switching from the fake to Truss
needs the trial result and the Truss module.
