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
**Status:** Proposed, revised 2026-12-12 after review. No tracker work is filed.
**Priority:** P1
**Owner:** DDx Team

**Covered PRD Subsystem(s)**: Document browser
**Covered PRD Requirements**: FR-19, FR-20, FR-21, FR-22, FR-23
**Cross-Subsystem Rationale**: The browser reads the artifact graph (FEAT-007)
and git history (FEAT-012). It does not extend `ddx server`; it runs its own
read-only listener. Design: [SD-026](../../02-design/solution-designs/SD-026-document-browser.md);
decision: [ADR-030](../../02-design/adr/ADR-030-truss-document-graph-index.md).

## Overview

A local, read-only browser for the governed documents of a few checkouts, for
one person. It answers what a document depends on, what depends on it, what
cites a requirement, what is stale, what changed, and where a phrase appears. It
targets projects whose documents carry a `ddx:` header, such as HELIX and Stemma
projects. Git is the source of truth. Truss, when installed, serves graph
queries; the browser says plainly when it runs without it.

## Ideal Future State

A developer starts one command, opens a project, and moves through its documents
as a connected record: upstream authority, downstream designs and tests, the
requirement a link points at. Broken, duplicate, and unresolved links are shown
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
| Q6 | What is broken? | The eight dangling HELIX links; duplicate ids |

## Requirements

1. **Browse (FR-19).** The browser must list a project's documents and open one
   rendered, with its frontmatter as structured text. It must offer no operation
   that writes, stamps, moves, or deletes a file or bead.
2. **Typed links (FR-19).** A document page must show what it depends on and what
   depends on it, each with its origin (`depends_on`, `inputs`, a `ddx.links`
   kind, or a body link). Direct links must work without Truss.
3. **Requirement links (FR-19).** A requirement page must show where it is defined
   and which documents cite it. A requirement is identified by its defining
   document. A table row is a reference, not a definition. A reference that
   cannot be resolved to one definition is listed and not linked. This needs
   Truss; without it the page says so.
4. **Stale (FR-20).** The browser must show three states: stamped and matching,
   stamped and behind, unstamped. Unstamped is never shown as fresh.
5. **Changes (FR-20).** For a chosen revision the browser must list changed
   documents, including deleted and moved ones, using that revision's tree, and
   the dependents that did not change. The revision is resolved to a commit id
   before use.
6. **Search (FR-20).** A text query must return matching documents with a
   snippet and its heading. Matching is case-insensitive substring.
7. **Integrity (FR-23).** Links to an undefined id, duplicate ids (all files
   listed), unresolved references, and files outside the project root must be
   shown as issues, never dropped or guessed. A link to an id not defined in the
   project is shown as "not found here; may be in another project, which is not
   loaded".
8. **Refresh and snapshot (FR-21).** The index must be derived from the checkout.
   A manual refresh must produce one complete snapshot; every response states
   its snapshot id and commit; no response mixes two snapshots. A failed refresh
   must keep the previous snapshot.
9. **Truss status (FR-21).** The page must always show whether Truss is ready,
   starting, not installed, unavailable (with the reason), or off, and must show
   documents from the Go reader when it is not ready. No CLI command may start or
   read the index; `ddx doc` output must be the same with or without it. DDx
   must not delete index files and must not keep them in a repository.
10. **Exposure (FR-22).** The listener must bind loopback only, have no Tailscale
    path, serve only an allowlist of read routes, require a one-use token
    exchanged for a cookie, check `Host` and `Origin`, treat every document as
    untrusted (sanitized, CSP, no remote loads), and read only inside the opened
    project root after resolving symlinks.

Non-functional: Stemma-sized corpora (about 200 documents, 2 MB) first snapshot
in under 60 seconds with Truss and under 2 seconds without; a page in under
200 ms. Truss needs Linux or macOS; Windows runs without it.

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

### US-254: Developer Opens a Hostile Repository Safely
A document with script, handler, `javascript:`, and remote-image payloads renders
as inert text; no write route exists; a symlink out of the root is not read.

## Edge Cases and Error Handling

- Malformed frontmatter: listed as an issue; the scan continues.
- A rename keeps the id and changes the path; a changed id breaks links to the old id.
- A document over 2 MiB is listed and not rendered.
- Uncommitted edits are shown, flagged as uncommitted.
- Truss start refused (another process holds the directory, a `postmaster.pid`
  exists, wrong version): reported as unavailable; files are left alone.
- A refresh that fails halfway leaves the previous snapshot in place.

## Success Metrics

Learning indicators: a maintainer answers Q1 to Q6 on Stemma from the browser;
the Truss answers and the Go reader agree on direct links.

## Constraints and Assumptions

- Git is authoritative; the index holds nothing the files do not.
- Truss is experimental, supports PostgreSQL 18.6, and exposes its graph
  interface to Python only. A one-time local install is assumed acceptable;
  links between separate projects are assumed not needed on day one. Both are
  owner questions (SD-026) and both are easy to reverse.

## Dependencies

FEAT-007 (parser, stale rule), FEAT-012 (history), Truss `umf-truss==0.0.58`
(optional).

## Out of Scope

Editing, stamping, or any write; beads, runs, workers, and node pages; live
updating; cross-project links; external PostgreSQL; remote or multi-user access;
per-commit history backfill; ranked or semantic search; user-written graph
queries; MCP; non-markdown artifact pages; section-level citation targets.
