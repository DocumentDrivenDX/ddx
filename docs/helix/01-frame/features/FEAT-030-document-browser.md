---
ddx:
  id: FEAT-030
  authoring:
    home: repo
  depends_on:
    - helix.prd
    - FEAT-007
    - FEAT-012
    - FEAT-002
    - FEAT-008
---
# Feature Specification: FEAT-030 — Document Browser

**ID:** FEAT-030
**Status:** Proposed (2026-12-12). Design review pending. No tracker work is filed.
**Priority:** P1
**Owner:** DDx Team

**Covered PRD Subsystem(s)**: Document browser
**Covered PRD Requirements**: FR-19, FR-20, FR-21, FR-22, FR-23
**Cross-Subsystem Rationale**: The browser reads the artifact graph (FEAT-007)
and git history (FEAT-012) and is served by the demoted server and UI shells
(FEAT-002, FEAT-008). The behavior below is stated once here; those specs point
to it. See [SD-026](../../02-design/solution-designs/SD-026-document-browser.md)
and [ADR-030](../../02-design/adr/ADR-030-truss-document-graph-index.md).

## Overview

A read-only, local browser for the governed documents of one project. It
answers the questions a person asks of a HELIX or Stemma document set: what
this depends on, what depends on it, what cites this requirement, what is
stale, what changed, and where a phrase appears. It is for projects whose
documents carry a `ddx:` header. Git stays the source of truth. The browser's
graph index is derived from the checkout and can be deleted and rebuilt.

## Ideal Future State

A developer opens a project and sees its documents as a connected record, not
a folder of files. From any document they reach its upstream authority, its
downstream designs and tests, and the exact requirement or section a link
points at. Broken and duplicate links are visible in the same view. Opening
the browser needs no setup beyond starting the server, and the plain CLI works
the same with no browser and no index.

## Problem Statement

**Current situation:** `ddx doc` answers some of these questions in a
terminal. The server has documents and graph pages, but the GraphQL resolvers
`doc`, `docDeps`, `docDependents`, `docHistory`, `docDiff`, and `search`
panic, the parser ignores typed `ddx.links`, requirements and sections are not
nodes, and the document page can write files.

**Evidence from two real projects (checked 2026-12-12):**

| Fact | HELIX `docs/helix/` | Stemma `docs/stemma/` |
|---|---|---|
| Documents with a `ddx:` header | 66 (336 in the whole repo, of which 29 ids repeat across fixtures, examples, and a nested tool project) | 190 |
| Size | 0.67 MB, largest 31 KB | 2.1 MB, largest 257 KB |
| Declared edges | 82 (`depends_on` and `ddx.links`) | 565 (`depends_on`) |
| Edges to an id that does not exist | 8, for example `FEAT-004` depends on `FEAT-002` | 0 |
| Documents with no edge in or out | 14 of 66 | 3 of 190 |
| Review stamps (`ddx.review`) | 25 | 0 |
| Typed `ddx.links` | 5 documents, kinds `informed_by`, `evaluates`, `supported_by`, `answers` | 1 |
| Reach of the root document | `helix.prd` has 32 direct and 41 transitive dependents | `stemma.prd` has 79 direct and 183 transitive dependents |
| Requirement ids (`FR-n`) in bodies | 6 defined, cited across `FEAT-006` to `FEAT-011` | 110 defined, 842 mentions; 8 ids are defined in more than one document |

Two consequences shape the design. Stemma has no review stamps, so `ddx doc
stale` finds nothing there and "what changed" has to come from git. Requirement
ids repeat across documents, so a requirement is identified by the document
that defines it.

## Users and Questions

| User | Need |
|---|---|
| Maintainer or author of a HELIX or Stemma project | Move through the document record and see the effect of a change |
| Reviewer of a document change | See what a changed document touches and what may now be stale |
| Agent (through the existing JSON and GraphQL surfaces) | The same answers as the page, read-only |

| # | Question | Real example |
|---|---|---|
| Q1 | What does this depend on, and what depends on it? | Which Stemma documents rest on `SD-009`, whose upstream closure is 45 documents? What breaks if `helix.prd` changes (41 dependents)? |
| Q2 | What is stale? | HELIX documents whose `review.deps` hash no longer matches an upstream (`ddx doc stale` today). Stemma has no stamps, so the answer is "unknown", and the page says so. |
| Q3 | What cites this requirement or section? | `FR-61`, defined in `stemma.prd`, is cited by 21 documents including `CONTRACT-002`, `CONTRACT-004`, and `FEAT-002`. |
| Q4 | What changed? | Documents changed since a revision, the diff of one document, and the dependents of a changed document that were not touched. |
| Q5 | Where does this phrase appear? | Find "provenance" across Stemma's 190 documents (15 contain it), with the section each sits in. |
| Q6 | What is broken? | The eight dangling HELIX links, and any duplicate `ddx.id`. |

## Functional Areas

1. **Browse**: list documents, open one, rendered read-only.
2. **Relationships**: dependencies, dependents, citations, as lists and a graph.
3. **Freshness and change**: stale report, history, diff, changed-since.
4. **Search**: text across the project.
5. **Integrity**: dangling links, duplicate ids, cross-project links.
6. **Index lifecycle**: build, update, discard, rebuild.
7. **Exposure**: bind address, access, untrusted content.

## Requirements

### Functional Requirements by Area

**Browse (FR-19)**

1. The browser lists every document in the project with its id, title, status,
   and path, and opens any one rendered as markdown. Frontmatter is shown as
   structured metadata, not as body text.
2. The browser must be read-only. It exposes no operation that writes, stamps,
   moves, or deletes a file or a bead.
3. Pages are addressed `/projects/:projectId/documents/<path>` and
   `/projects/:projectId/graph`. The node URL grammar is not used.

**Relationships (FR-19, FR-20)**

4. A document page shows, with links, what it depends on and what depends on
   it, each with the edge kind (`depends_on`, `inputs`, a `ddx.links` kind, or
   a body link).
5. The document model has three node kinds: document, requirement (`FR-n`
   defined by a document), and section (heading). Citations of a requirement
   are edges from the citing document or section. ADR-030 fixes ids.
6. A requirement page lists where it is defined and every document or section
   that cites it.
7. The graph view is scoped to one project and filterable by node and edge
   kind. It shows a bounded neighborhood, not the whole corpus, above a size
   limit set in the design.

**Freshness and change (FR-20)**

8. The stale report uses the same rule as `ddx doc stale`. Where no document
   in the project has a review stamp, the report says stamps are absent and
   does not claim freshness.
9. For one document the browser shows commit history and a diff against a
   chosen revision, read from git.
10. The browser lists documents changed since a revision and, for each, the
    dependents that were not changed.

**Search (FR-20)**

11. A text query returns documents and sections that contain it, with a
    snippet, in a stable order. Matching is case-insensitive substring. Ranking
    beyond that is out of scope.

**Integrity (FR-23)**

12. A link to an id that no document defines appears as a broken link on the
    source document and in a project issue list. It is never silently dropped
    and never resolved by guessing.
13. Two documents with one `ddx.id` are both listed, with the conflict named.
    Neither is chosen silently as "the" document for links to that id; links
    to it are marked ambiguous.
14. A link whose target is defined in another registered project is shown as a
    cross-project link. When the id exists in no registered project it is
    broken. Cross-project resolution is off until a second project is
    registered.

**Index lifecycle (FR-21)**

15. The index is derived from the checkout. Deleting it and starting the server
    rebuilds it with no loss of any answer.
16. The browser keeps up with edits to documents while the server runs, and
    each answer states the revision and time it reflects. When the index is
    behind the working tree the page says so.
17. If the index cannot start, the server stays up. The pages that need it show
    that the index is unavailable and fall back to the in-memory graph for
    dependencies, dependents, stale, and text search.
18. No `ddx` command other than the server starts or reads the index. Results
    of `ddx doc graph`, `stale`, `deps`, `dependents`, `history`, and `diff`
    are unchanged by its presence or absence.

**Exposure (FR-22)**

19. The browser's listener binds to the loopback interface by default. A
    non-loopback bind or a Tailscale listener requires an explicit flag, and
    the server prints that the documents of the project are then readable by
    anyone who can reach it.
20. Every document is untrusted content. Markdown and any embedded HTML are
    sanitized before display; scripts, event handlers, `javascript:` and
    `data:` URLs, and remote resources do not execute or load. Links to other
    documents resolve inside the project root only.
21. Requests with a `Host` header that is not the bound address are refused,
    so a web page on another origin cannot read documents through the
    listener.

### Non-Functional Requirements

- **Scale target**: 500 documents, 10 MB of markdown, 20,000 graph nodes
  (documents, requirements, sections). First build under 60 seconds, a
  one-document update visible in under 2 seconds, and a dependency query
  under 200 ms. The trial in SD-026 states the measured values.
- **No new default dependency**: a machine without Python or PostgreSQL still
  runs every CLI command and the server's in-memory fallback.
- **Platforms**: the index runs where Truss does (Linux and macOS). Windows
  runs the CLI and the in-memory fallback.

## User Stories

### US-250: Maintainer Follows a Document to Its Authority and Dependents
As a maintainer, I open `FEAT-006` and see its upstream documents and the
designs and tests that depend on it, so I know what to review after I change
it. *Acceptance*: the page lists both sets with edge kinds; a document with no
edges says so.

### US-251: Reviewer Finds What Cites a Requirement
As a reviewer, I open `FR-61` of `stemma.prd` and see each citing document and
section, so I can check each still says the same thing. *Acceptance*: the list
equals the documents whose body mentions `FR-61`, counted by an independent
text scan of the fixture.

### US-252: Maintainer Sees What Changed and What It Touches
As a maintainer, I choose a revision and see the changed documents and their
untouched dependents. *Acceptance*: the untouched dependents equal the
dependents in the graph at that revision minus the changed set.

### US-253: Maintainer Sees Broken and Duplicate Links
As a maintainer, I open the issue list and see every dangling link and
duplicate id with both paths. *Acceptance*: the HELIX fixture's known dangling
links appear; a duplicate id fixture lists both files.

### US-254: Developer Opens a Hostile Repository Safely
As a developer reviewing an unknown repository, I open its documents in the
browser and nothing in them can run code, load a remote resource, or write to
my checkout. *Acceptance*: a document containing script, event-handler, and
`javascript:` payloads renders as inert text, and no write operation exists.

## Edge Cases and Error Handling

- A document with malformed frontmatter is listed with a parse issue and no
  edges; it never stops the build.
- A document renamed or moved keeps its id; its path changes. A changed id
  removes the old node and creates a new one, and links to the old id become
  broken.
- A 257 KB document renders with its sections collapsed past a size limit; the
  parser and index still read all of it.
- Uncommitted edits are shown (the index follows the working tree) and are
  flagged as uncommitted. History and diff read committed state.
- A force-pushed or rewritten history invalidates revision answers; the index
  rebuilds when the recorded revision is not an ancestor of HEAD.
- The index data directory is full or unwritable: treated as "index
  unavailable" (requirement 17).

## Success Metrics

Learning indicators, not delivery gates:

- A maintainer answers Q1 to Q6 on the Stemma corpus from the browser with no
  shell command.
- The in-memory fallback and the index return the same set for Q1, Q2, Q5 and
  Q6 on both corpora (SD-026 conformance test).

## Constraints and Assumptions

- Git is the source of truth. The index is never read by a CLI command to
  decide anything and holds nothing the files do not.
- Truss is experimental, supports one PostgreSQL major (18.6 and later 18.x),
  and exposes its graph operations to Python only today. Assumption: that
  stays true until the build starts; ADR-030 records the consequence.
- The document set is small (hundreds). Scale beyond the target is not a goal.

## Dependencies

- FEAT-007 for the parser and staleness rule; FEAT-012 for history.
- FEAT-002 and FEAT-008 for the server and page shells.
- Truss (`umf-truss`) and PostgreSQL 18.6 or later for the index.
- The cleanup of panicking resolvers (AR-2026-12-03 §5 item 1) lands first, so
  this feature adds resolvers to a server that tells the truth.

## Out of Scope

- Editing, stamping, creating, or deleting documents or beads from the browser.
- Beads, runs, workers, personas, federation, and node pages (still demoted).
- Authentication beyond loopback and an explicit opt-in listener; any
  multi-user or remote-first deployment.
- Per-commit backfill of graph history; semantic or ranked search; arbitrary
  user-written graph queries; MCP expansion.
- Non-markdown artifacts (sidecar `.ddx.yaml`) as rendered pages. They appear
  as nodes with a download-free metadata view.
- An index for projects with no `ddx:` headers.
