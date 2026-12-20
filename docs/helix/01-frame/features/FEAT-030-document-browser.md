---
ddx:
  id: FEAT-030
  authoring:
    home: repo
  depends_on:
    - helix.prd
    - FEAT-007
    - FEAT-012
---
# Feature Specification: FEAT-030 — Document Browser

**ID:** FEAT-030
**Status:** Proposed, revised 2026-12-12. No tracker work is filed.
**Priority:** P1
**Owner:** DDx Team

**Covered PRD Subsystem(s)**: Document browser
**Covered PRD Requirements**: FR-19, FR-20, FR-21, FR-22, FR-23
**Cross-Subsystem Rationale**: The browser reads the artifact graph (FEAT-007)
and git history (FEAT-012). It does not extend `ddx server`; it runs its own
read-only listener. Design: [SD-026](../../02-design/solution-designs/SD-026-document-browser.md);
decision: [ADR-030](../../02-design/adr/ADR-030-truss-document-graph-index.md).

## Overview

A local, read-only, local-first browser for the governed documents of a few
checkouts, for one person, with links between the checkouts. It answers what a
document depends on, what depends on it, what cites a requirement, what is stale,
what changed, and where a phrase appears. It targets projects whose documents
carry a `ddx:` header, such as HELIX and Stemma projects. Git is the source of
truth. The page keeps a full copy of the projects in PGlite, in browser storage,
and reads from it, also when the server is stopped. The local `ddx` process syncs
that copy, synced from Truss; the user installs nothing.

## Ideal Future State

A developer starts one command, opens a project, and moves through its documents
as a connected record: upstream authority, downstream designs and tests, the
requirement a link points at, and the documents of a neighboring project that
refer to it. Broken, duplicate, and unresolved links are shown
in place. The plain CLI works the same with no browser and no Truss.

## Problem Statement

`ddx doc` answers some of these questions in a terminal. The server has document
and graph pages, but several GraphQL resolvers panic, the parser ignores typed
`ddx.links`, requirements are not nodes, the document page can write files, and
the server exposes write and dispatch routes and starts a Tailscale listener by
default.

Measured on pinned corpora (HELIX v0.28.0 `docs/helix/`; Stemma 0.0.29
`docs/stemma/`):

| Fact | HELIX | Stemma |
|---|---|---|
| Documents with a `ddx:` header | 66 (336 in the whole repo; 29 ids repeat across fixtures, examples, and a nested tool) | 190 |
| Size | 0.67 MB, largest 31 KB | 2.1 MB, largest 257 KB |
| Declared links | 82 (`depends_on`, `ddx.links`) | 565 |
| Links to an id no document defines | 8 (`FEAT-004` to `FEAT-002`) | 0 |
| Review stamps | 25 documents | none |
| Documents with dependencies and no stamp (`ddx doc stale` calls these stale) | 22 | 185 |
| Typed `ddx.links` | 5 documents | 1 |
| Reach of the root | `helix.prd`: 33 direct, 42 transitive dependents | `stemma.prd`: 79 direct, 183 transitive |
| Requirements (`FR-n`, heading or list definitions) | 45 | 110 (8 ids defined in more than one document) |

Between the projects: no document in either declares a link to the other (0 of
HELIX's 82 and 0 of Stemma's 564), 12 Stemma documents mention HELIX in prose,
and 16 bare ids (`FEAT-003`, `SD-002`, `CONTRACT-001`, and others) are defined in
both, two of them targets of HELIX's dangling links (SD-026 §Projects and
Cross-Project Links). Links between projects are required from the first
version, so they are specified and tested on a fixture pair; the real corpora
have none to resolve.

Consequences: Stemma has no stamps, so "stale" is mostly "unstamped" and must be
shown as that. Requirement ids repeat across documents, so a requirement belongs
to the document that defines it.

## Questions

| # | Question | Real example |
|---|---|---|
| Q1 | What does this depend on, and what depends on it? | Which Stemma documents rest on `SD-009` (upstream closure 45)? What is affected by `helix.prd` (42 transitive)? |
| Q2 | What is stale? | Stamped documents whose upstream hash differs, and separately the unstamped ones |
| Q3 | What cites this requirement? | `FR-61`, defined in `stemma.prd`, is cited by 21 documents |
| Q4 | What changed? | Documents changed since a revision, and their dependents that did not change |
| Q5 | Where does this phrase appear? | "provenance" appears in 15 of Stemma's 190 documents |
| Q6 | What is broken? | The eight dangling HELIX links; duplicate ids; a reference to a project that is not loaded |
| Q7 | What in another project refers to this, or does this refer to? | `helix:FEAT-004` written in a Stemma document opens that HELIX document at its scanned commit |

## Requirements

1. **Browse (FR-19).** The browser must list a project's documents and open one
   rendered, with its frontmatter as structured text. It must offer no operation
   that writes, stamps, moves, or deletes a file or bead.
2. **Typed links (FR-19).** A document page must show what it depends on and what
   depends on it, each with its origin (`depends_on`, `inputs`, a `ddx.links`
   kind, or a body link). Direct links, including links across projects, must
   work from the synced copy.
3. **Links across projects (FR-19).** A project has a name; a reference of the
   form `<project>:<id>` in `depends_on`, `inputs`, or `ddx.links` names a
   document in that project. A bare id is looked up in its own project only. The
   page shows the target project, commit, and whether it was uncommitted. One
   refresh attempts to scan every listed project and publishes one snapshot
   using the latest readable scan for each. A project's documents are those
   under the roots its configuration declares (`.ddx/graphs` roots and
   `.helix.yml` flow roots), never the whole
   repository. An unresolved reference is shown, with "did you mean
   `project:id`" when another loaded project defines the id; it is never linked
   by guess. A refresh that finds nothing changed writes nothing and starts no
   new generation, so saved copies keep their cursors and answer unchanged.
4. **Requirement links (FR-19).** A requirement page must show where it is defined
   and which documents cite it. A requirement is identified by its defining
   document. A table row is a reference, not a definition. A reference that
   cannot be resolved to one definition is listed and not linked. Sections are
   not citation targets in this version.
5. **Stale (FR-20).** The browser must show three states: stamped and matching,
   stamped and behind, unstamped. Unstamped is never shown as fresh. A stamp over
   an upstream in another project is shown as not checked.
6. **Changes (FR-20).** For a chosen revision the browser must list changed
   documents, including deleted and moved ones, using that revision's tree, and
   the dependents that did not change. The revision belongs to one project; other
   projects are taken as scanned. It is resolved to a commit id before use.
7. **Search (FR-20).** A text query over every loaded project must return
   matching documents with a snippet and its heading. Matching is case-insensitive substring.
8. **Integrity (FR-23).** Links to an undefined id, duplicate ids (all files
   listed), unresolved references, and files outside the project root must be
   shown as issues, never dropped or guessed. A reference to a project that is
   not loaded is shown as "project `x` is not loaded"; to a loaded project that
   lacks the id, as "not found in `x`".
9. **Local copy and sync (FR-21).** The page must keep a full copy of every
   loaded project in browser storage and answer browsing, links, citations,
   stale, and search from it, including with the server stopped. The first
   version copies all projects as one generation each time; change-by-change
   sync comes later. Each sync applies a complete generation atomically. On a
   failed sync or refused storage leaves the last readable copy intact. A new
   page discards a copy made in an incompatible format and downloads it after sign-in.
   A refresh removes projects the user no longer lists. A listed project that
   cannot be read keeps its last good scan and shows an issue while other
   projects update. A reference to a missing, unloaded, or
   duplicated id is not a link in the copy; it is listed as an issue.
   Changes since a revision, history, diff, and refresh need the server.
10. **Freshness and source (FR-21).** The page must always show, per project, the
    commit, whether it was uncommitted, and when it was scanned; whether the
    copy is synced, offline, or not signed in; and whether Truss is serving or
    why not. The user installs nothing. No command except `ddx doc browse` may start
    or read the index; `ddx doc` output must be the same with or without it. DDx must not
    keep index files in a repository.
11. **Exposure (FR-22).** The listener must bind loopback only at a fixed address,
    have no Tailscale path, serve only an allowlist of routes, require a one-use
    launch token exchanged for a token held in page memory and sent as a header
    (no cookie), check `Host` and `Origin`, treat every document as untrusted
    (sanitized, CSP, no remote loads), and read only inside the project's roots
    (and images its documents reference inside the project) after resolving
    symlinks. A person must be able to clear the local copy, and the product
    must say that it is readable from the browser profile without signing in.

Non-functional, for HELIX and Stemma together (about 260 documents, 3 MB): first
copy searchable within 10 seconds; a refresh in the page within 3 seconds; an
existing copy open within 2 seconds; a page or search within 200 ms. The Truss
store runs only on Linux (amd64, arm64) and Apple-silicon Macs as a non-root
user, so `ddx doc browse` does not run on Intel Macs, Windows, or as root.

## User Stories

### US-250: Maintainer Follows a Document to Its Authority and Dependents
I open `FEAT-006` and see its upstream documents and the designs and tests that
depend on it, with link origins. *Acceptance*: both sets are listed; a document
with none says so.

### US-251: Reviewer Finds What Cites a Requirement
I open `FR-61` of `stemma.prd` and see its definition and the documents that cite
it. *Acceptance*: the citing set equals an independent text scan of the fixture.

### US-252: Maintainer Sees What Changed and What It Touches
I choose a revision and see the changed documents, including a deleted one, and
the unchanged dependents. *Acceptance*: results come from that revision's tree.

### US-253: Maintainer Sees Broken and Duplicate Links
The issue list shows each dangling link and each duplicate id with all paths.

### US-255: Author Follows a Link into Another Project
A Stemma document lists `helix:FEAT-004` in `depends_on`. I open it and land on
that HELIX document with its commit shown. *Acceptance*: with HELIX not loaded,
the link shows "project `helix` is not loaded"; a bare `FEAT-004` in a document
that does not define it never links into another project.

### US-254: Developer Opens a Hostile Repository Safely
A document with script, handler, `javascript:`, and remote-image payloads renders
as inert text; no write route exists; a symlink out of the root is not read.

## Edge Cases and Error Handling

- Malformed frontmatter: listed as an issue; the scan continues.
- A rename keeps the id and changes the path; a changed id breaks links to the old id.
- A document over 2 MiB is listed and not rendered.
- Uncommitted edits are shown, flagged as uncommitted.
- Truss cannot start or load (unsupported platform, incompatible version,
  running as root): `ddx doc browse` stops with the reason and files are left
  alone; no port reservation is left behind.
- The library is larger than Truss's old 16 MiB single-Replace ceiling: on
  Truss 0.2.0, `ddx doc browse` publishes through bounded `Graph.ApplyBatch`
  calls (up to 2 MiB / 2,048 operations per batch; `ddx` defaults to 512 KiB /
  128 operations per batch and halves on `too_large` or `work_limit` refusals),
  so libraries well over 16 MiB open without hitting a whole-library cap. Each
  individual record must still fit within 1 MiB (including Truss's rendered
  copy-item limit); an oversized record fails cleanly before writing.
- The port is taken: `ddx doc browse` stops and says so.
- An update in one tab keeps the current copy readable in another. Clearing
  from either tab removes the copy and offline app for the whole origin.
- If the browser refuses storage or runs out of space, the page explains the
  failure and the last saved copy stays readable.
- A project fails to scan, or changes twice while being scanned: the page
  shows the failure and keeps its last good copy, even after a ddx restart.
  Other projects advance. If all scans fail the previous snapshot stays.
- A project declares no document root: it does not load, and the message names
  the two configuration files.
- A cross-project target moved to another commit: the next refresh shows the new
  commit; a snapshot never mixes the two.

## Success Metrics

Learning indicators: a maintainer answers Q1 to Q7 on Stemma and HELIX from the browser;
a copy synced from Truss matches the pinned wire format exactly.

## Constraints and Assumptions

- On 2026-12-12 the owner accepted an unencrypted document copy on disk in
  the browser profile. The page discloses that anyone who can use the profile
  can read it and asks before the first download. Downloads and refresh still
  need sign-in. Offline reading shows the age of the saved copy.
- Git is authoritative; the index holds nothing the files do not.
- Truss is experimental and supports PostgreSQL 18.6. Its graph interface runs
  in its Python host today; its Go interface is reviewed, not built. DDx syncs
  with its own store until that module meets ADR-030. The owner requires no
  user install, and decided that links between projects are in the first
  version.

## Dependencies

FEAT-007 (parser, stale rule), FEAT-012 (history), the Truss Go module
(optional at run time; ADR-030), PGlite.

## Out of Scope

Editing, stamping, or any write to a project (edits that sync back come later); beads, runs, workers, and node pages; live
updating; qualified body links and requirement citations across projects;
external PostgreSQL; remote or multi-user access;
per-commit history backfill; ranked or semantic search; user-written graph
queries; MCP; non-markdown artifact pages; sections as citation targets (later).
