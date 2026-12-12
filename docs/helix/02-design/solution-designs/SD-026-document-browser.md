---
ddx:
  authoring:
    home: repo
  id: SD-026
  depends_on:
    - FEAT-030
    - FEAT-007
    - FEAT-012
    - ADR-030
    - ADR-006
---
# Solution Design: Document Browser

**Status:** Proposed (2026-12-12). Awaiting review. Slice 0 (the trial) has not
run; its results are recorded in §Trial and gate the build.

## Scope

Feature scope: FEAT-030 (this record is SD-026-document-browser). Design for FEAT-030: a read-only, one-project browser over a rebuildable graph
index powered by Truss (ADR-030). It covers the graph model, data flow, how Go
reaches Truss, where the UI lives, exposure and safety, and the ordered build
slices. The user questions and their real examples are in FEAT-030 and are not
repeated here. The decision to use Truss, its cost, and the options compared
are in ADR-030.

## Requirements Mapping

| Requirement | Where designed |
|---|---|
| FR-19 browse, relationships | §Domain Model, §UI, slices 1, 4, 7 |
| FR-20 stale, change, search | §Questions to queries, slices 5, 6 |
| FR-21 rebuildable index, CLI unaffected | §Data flow, §Index lifecycle, slices 1, 3 |
| FR-22 exposure | §Safety, slice 2 |
| FR-23 broken, duplicate, cross-project | §Graph model, slices 4, 8 |

## Solution Approaches

1. **Truss through a Python sidecar, with an in-memory fallback (chosen).** Works
   with the Truss that exists, keeps the CLI database-free, and leaves a seam
   for a Go-native host.
2. **In-memory graph only.** The better fit for the corpus size, and the
   fallback here. Not chosen as the whole answer because the owner chose Truss
   (ADR-030 states what Truss adds and costs).
3. **A Go host over cgo, the Rust CLI, or direct SQL.** Rejected in ADR-030 for
   missing graph operations, build cost, and bypassing Truss's write path.

## Questions to Queries

| Question | Answered by | Source of truth for the answer |
|---|---|---|
| Q1 depends on, depended on by | Index neighborhood and bounded closure (sidecar), fallback `docgraph` | Index (fallback: memory) |
| Q2 stale | Go, with `docgraph`'s rule, from stored hashes of a document and its upstream | Go over index properties |
| Q3 cites a requirement or section | Index neighborhood on `Cites` | Index (no fallback; reports unavailable) |
| Q4 changed | Git (`ddx doc history`, `diff`, `changed` code paths) plus index for untouched dependents | Git, then index |
| Q5 text | Go in-memory text index built at load | Go |
| Q6 broken, duplicate | Issue nodes; fallback `docgraph` issues | Index (fallback: memory) |

Text search and staleness are deliberately not in Truss: no capability in the
interfaces read supports full-text, and staleness is a pure function of hashes
Go already holds.

## Domain Model

One UMF catalog document, `ddx-docs`, in one module. Every node kind is a record
keyed by a required string field `id`. Every edge kind is a relationship with an
association record keyed by a required string `id` (ADR-030 D5), directed,
independent, with 0..* multiplicity at both ends.

### Node kinds

| Kind | Id | Properties |
|---|---|---|
| Project | `<project>` | `flow_root`, `indexed_commit`, `indexed_at`, `schema_version`, `dirty` |
| Document | `<project>:doc:<ddx.id>` | `path`, `title`, `status`, `type`, `content_hash`, `review_self_hash`, `review_deps` (JSON text), `reviewed_at`, `state` (`defined`, `missing`), `parse_state` |
| Section | `<document id>#<slug>` | `heading`, `level` (2 or 3), `line` |
| Requirement | `<document id>#<FR-n>` | `label`, `line` |
| Issue | `<project>:issue:<kind>:<12 hex of sha1(path\|detail)>` | `kind`, `path`, `related_path`, `message` |

`<project>` is the registered project name (the server's project registry), not
a path. A requirement belongs to the document that defines it, so `FR-61` of
`stemma.prd` is `stemma:doc:stemma.prd#FR-61`. Eight Stemma requirement ids are
defined in more than one document; the document prefix keeps them apart. Each
document has a section `#top` for text before its first h2 or h3 heading. Slugs
follow GitHub's rule; repeats get `-2`, `-3`. No document body is stored in the
index.

### Edge kinds

| Kind | From → To | Properties | Edge `id` |
|---|---|---|---|
| DependsOn | Document → Document | `origin` (`depends_on`, `inputs`, `links`, `body`), `kind` (a `ddx.links` kind, else empty), `ambiguous`, `cross_project` | `sha1(from\|origin\|kind\|to)` |
| Contains | Document → Section | none | `sha1(from\|to)` |
| Defines | Document → Requirement | none | `sha1(from\|to)` |
| Cites | Section → Requirement | none | `sha1(from\|to)` |
| InProject | Document → Project | none | `sha1(from\|to)` |
| Raises | Issue → Document | none | `sha1(from\|to)` |

Edge ids are deterministic, so a reload puts the same keys and unchanged puts
keep their version.

### Resolution rules

- **Link to a document id.** Resolve within the project by `ddx.id`. If the id
  is defined: edge to that document. If undefined: edge to a placeholder
  Document with `state=missing` and an Issue `missing_dep` on the source. A
  placeholder is replaced when a document defines the id. If another registered
  project defines it and this project does not: edge to that project's document
  with `cross_project=true`. If it is defined in several projects: a placeholder
  and an Issue; nothing is guessed.
- **Duplicate ids.** The first path in sorted order keeps `<project>:doc:<id>`.
  Each other file is `<project>:doc:<id>~<8 hex of sha1(path)>`, as
  `docgraph.SuggestUniqueID` does. An Issue `duplicate_id` names both paths and
  links to the id are `ambiguous=true`. No file is dropped.
- **Citation of `FR-n`.** A mention in a section resolves to the requirement
  defined in the same document; else the single definer among the document's
  upstream closure; else the single definer in the project; else it is not an
  edge and counts as an unresolved mention (reported, not guessed). On the
  Stemma corpus 36 mentions are unresolved this way; on HELIX 7.
- **What is a definition.** `FR-n` at the start of a heading, list item, bold
  list item, or table cell. A mention elsewhere is a citation.
- **Scope.** Indexed files are those with a `ddx:` header under the project's
  flow roots (`.helix.yml` `flows[].root`, else configured roots). Fixtures,
  examples, and nested project trees are excluded unless configured: in the
  HELIX repository 29 ids repeat across such trees.
- **Revision.** The index reflects the working tree. `indexed_commit` is HEAD
  when the index last synced; `dirty` is true when files differ from HEAD. Truss
  journals every property change with an actor and a time; DDx puts the commit id
  in the asserted origin so a change can be tied to a commit. Per-document
  history of content comes from git, not the journal.

### Size, measured by mapping the two corpora (no database)

| Project | Documents | Requirements | Sections | Nodes | Edges (all kinds) | DependsOn | Cites |
|---|---:|---:|---:|---:|---:|---:|---:|
| HELIX `docs/helix/` | 66 (+6 placeholders) | 59 | 894 | 1,025 | 1,126 | 92 | 81 |
| Stemma `docs/stemma/` | 190 | 118 | 2,301 | 2,609 | 4,622 | 660 | 1,543 |

A Python prototype of this mapping ran in 0.1 s and 0.3 s. These are the
numbers an in-memory graph also handles; see ADR-030.

## Data Flow

```
files in git ──parse (Go, docgraph)──▶ desired subgraph per document
                                         │ content_hash per document
                          ┌──────────────┴───────────────┐
                          ▼                               ▼
                 in-memory DocIndex              docindex sidecar ──▶ Truss ──▶ private PostgreSQL
                 (always, oracle + fallback)     (optional, JSON lines)        (Unix socket, data dir under ddxroot)
```

Git and the files are authoritative. Go parses every document with one parser
shared with `ddx doc` and keeps the parsed model in memory. The index is a
persisted mirror of that model.

**Load.** On server start Go sends the sidecar a `sync` with, for each
document, its node id and `content_hash`. The sidecar compares them with the
stored Documents and returns the ids to add, replace, and delete. Go sends
each changed document's full subgraph (the document, its sections, requirements,
and out-edges) in `apply` batches of at most 1,000 operations. A group is atomic
and writers are serialized, so readers see whole updates. The first load is a
full put; later starts send only what differs.

**Update.** A watcher on the flow roots (debounced 300 ms) plus a 2 s check of
`HEAD` and the index file picks up edits and branch switches. For each changed
file Go reparses and sends `replace_document`: the sidecar reads the document's
current owned nodes and out-edges, and one group puts the new set and deletes
the rest. A deleted document first deletes its owned nodes and out-edges
(Truss refuses a node delete that still has edges), and each document that linked
to it is re-mapped so its edge points at a placeholder. A rename is a delete and
a put under the same id.

**Recover.** Every start runs the full `sync`, so a missed watcher event heals.
The index is discarded and rebuilt, never repaired, when: Truss or the catalog
digest differs from the recorded one; the data directory is unreadable or the
private server will not start; the recorded `indexed_commit` is not an ancestor
of HEAD; or any group fails with an error that is not `busy`. A sidecar that
exits is restarted up to three times with backoff, then the server serves the
in-memory fallback and reports "index unavailable".

**Honesty of answers.** Every index response carries `indexedCommit`,
`indexedAt`, and `lagging` (a change was seen and not yet applied). The UI shows
a banner when `lagging` or `dirty` is true.

**Index lifecycle commands.** None. The index directory lives under the DDx
per-project data root. Deleting it is the reset; `ddx doctor` reports its
presence, the sidecar environment, and the Truss and PostgreSQL versions.

## System Decomposition

Components: the Go parser and mapper (`internal/docgraph`, `internal/docindex`),
the `DocIndex` interface with two backends, the docindex sidecar
(`tools/docindex-sidecar`), the private PostgreSQL, the server resolvers and
routes (`internal/server`), and the SvelteKit pages. How Go reaches Truss:

Options and the reasons for the choice are in ADR-030 (sidecar chosen; cgo Go
host, Rust CLI, and direct SQL rejected). The design points:

**Go interface** (`cli/internal/docindex`):

```go
type DocIndex interface {
    Status(ctx) (Status, error)                       // backend, indexedCommit, lagging
    Neighbors(ctx, id string, dir Direction, kinds []EdgeKind) ([]Edge, error)
    Closure(ctx, id string, dir Direction, kinds []EdgeKind, maxDepth int) ([]string, error)
    Cites(ctx, requirementOrSectionID string) ([]Edge, error)
    Issues(ctx) ([]Issue, error)
    // Stale, History, Diff, Search and Changed are served by Go over these.
}
```

Two implementations: `memory` (wraps `internal/docgraph`; answers Neighbors,
Closure, Issues; reports Cites as unavailable) and `sidecar`. The CLI does not
import this package.

**Sidecar protocol.** One JSON object per line on stdin and stdout, UTF-8, one
request in flight per writer, lines limited to 4 MiB, stderr is log only.

```json
{"id":7,"op":"neighbors","args":{"node":"stemma:doc:stemma.prd","dir":"in","kinds":["DependsOn"],"limit":1000}}
{"id":7,"ok":true,"value":{"edges":[{"id":"…","from":"…","to":"…","props":{"origin":"depends_on"}}],"next":null,"indexedCommit":"871a4ad"}}
{"id":8,"ok":false,"error":{"code":"busy","message":"…","retry":true}}
```

Operations: `hello` (protocol, truss, PostgreSQL versions), `install` (idempotent
install and catalog acceptance), `sync`, `apply`, `replace_document`,
`neighbors`, `closure` (breadth-first over neighborhood reads, bounded by depth
and 5,000 nodes), `cites`, `issues`, `reset`, `shutdown`. Errors carry Truss's
refusal codes (`busy`, `version_conflict`, `has_edges`, `request_conflict`,
`history_unavailable`) so the Go side decides retry or rebuild. A request that
exceeds 10 s is cancelled and counted as a failure.

**Who runs PostgreSQL.** The sidecar, through `truss.LocalPostgres`: a private
PostgreSQL 18 on a Unix socket, data directory `0700` under the DDx data root,
no TCP listener, stopped when the sidecar exits. With `--doc-index-dsn` the
operator supplies PostgreSQL 18.6 or later and DDx only installs and uses the
Truss schema in the named database. The server never auto-installs Python,
`uv`, or packages: when the sidecar environment is missing it logs the one
command to create it and runs in memory.

**Truss setup cost.** Installing Truss and a consumer takes several steps in
Python: install the schema as an administrator, create reader, writer, and
person roles, register the catalog, grant module access, then open a transaction
per operation through an adopted host. The sidecar owns all of it; the Go side
sees only the protocol. The trial records how long first-time setup takes.

## UI

The UI is the existing SvelteKit app in `cli/internal/server/frontend`. Read-only
first; no new framework.

| Existing | Verdict | Change |
|---|---|---|
| `documents/+page.svelte` (library list, 58 lines) | Reuse | Add status, issue count; move under `/projects/:projectId/documents` (slice 7) |
| `documents/[...path]/+page.svelte` (document view, 742 lines; renders with `marked` and `DOMPurify`) | Reuse the render and metadata view | Delete the editor, WYSIWYG, and `documentWrite` path (US-083, US-083a withdrawn); replace the sanitizer call with one tested `sanitizeDocument()`; add panels: depends on, depended on by, sections, requirements, cited by, history and diff, issues |
| `graph/+page.svelte` with `D3Graph` and `IntegrityPanel` (184 lines) | Reuse | Bound to a neighborhood of the selected document with kind filters; the integrity panel's repair actions write files and are removed |
| Command palette `PaletteDocumentResult` | Reuse | Backed by the `search` resolver (slice 6) |
| Routes under `nodes/[nodeId]/projects/[projectId]/` | Do not extend | The node grammar was cut by AR-2026-12-03. New routes are `/projects/:projectId/...` |
| Beads, runs, workers, federation, personas pages | Out | Unchanged and not linked from the browser |

GraphQL: implement `docDeps`, `docDependents`, `docHistory`, `docDiff`, `doc`,
and `search` over `DocIndex` and git, and add `docCites` and `docIssues`. These
resolvers panic today and another agent is removing the dead ones on its own
branch; this design adds resolvers after that branch lands (slice 1 depends on
it) and does not edit `resolver.go` before. No doc-browser mutation exists; the
schema subset served in browser mode has none of `documentWrite`, graph repair,
or `artifactRegenerate`.

## Safety

A local server showing private repositories. The existing server already treats
any loopback process or Tailscale peer as a full operator (ADR-006), binds
`127.0.0.1` by default, has no `Host` or `Origin` check, and starts the tsnet
listener by default (`cmd/server.go`, `tc := &config.TsnetConfig{Enabled: true}`).

| Threat | Control |
|---|---|
| Network reach | Browser endpoints bind loopback. tsnet and any non-loopback `--addr` need an explicit flag, and the server prints that the project's documents are then readable by every peer. Default for browser mode: tsnet off (open choice 3) |
| A web page in the user's browser reading documents through the listener (DNS rebinding, cross-site requests) | Refuse requests whose `Host` is not the bound address or `localhost`; refuse non-GET GraphQL without a same-origin `Origin`; send no CORS headers |
| Another local user on a shared machine | Per-start random token printed in the URL, exchanged for an `HttpOnly`, `SameSite=Strict` cookie; documents are not served without it (open choice 4, recommended) |
| Hostile markdown or HTML in a document | One `sanitizeDocument()`: DOMPurify with scripts, event handlers, `style`, `form`, `input`, `iframe`, `object`, `embed`, `link`, `meta`, `base`, and SVG forbidden; links limited to project-relative paths, `#`, and `http(s)` with `rel="noopener noreferrer"`; `javascript:` and `data:` links removed. Frontmatter is rendered as escaped text. A response CSP: `default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`, with `nosniff` and `Referrer-Policy: no-referrer` |
| Remote resources loaded by a document (tracking, exfiltration of the fact of viewing) | Images are rewritten to a project-asset URL or replaced by their alt text; remote images are never fetched |
| Path escape through links or the asset route | The asset route serves only files inside the project root after `EvalSymlinks`, denies `.git/` and `.ddx/`, allows an image extension list, serves SVG as an attachment, and caps size |
| Huge or malformed input | Documents over 2 MiB are not rendered (largest measured: 257 KB). Parse errors become an Issue |
| Execution definitions in documents (`ddx.execution`) | The browser displays them as text and never runs them |
| Supply chain of the sidecar | Pinned and hashed environment; never auto-installed at server start |
| Index contents | Metadata and paths only, no bodies, in a `0700` directory on a Unix socket |

Residual: a local process of the same user is an operator and can read the
documents anyway; the token is for other users and other origins.

## Traceability

FR-19 to FR-23 map to slices as in Requirements Mapping. Each slice's
acceptance criteria name the TP-022 tests that verify them. FEAT-030's six
questions map to queries in Questions to Queries. The decision record is
ADR-030.

## Index Lifecycle and Failure Behavior

| Failure | Behavior |
|---|---|
| Python or the sidecar environment absent | In-memory fallback; `docCites` reports unavailable; one log line |
| PostgreSQL will not start | Same, plus the reason in `ddx doctor` |
| Sidecar crash | Restart with backoff (3 tries), then fallback |
| Group refused `busy` | Retry with backoff; the sidecar is the only writer |
| Any other group error | Discard the data directory, rebuild once; a second failure falls back |
| Disk full or unwritable | Fallback |
| History rewritten | Rebuild |
| Windows | Fallback only |

## Out of Scope for the First Version

Editing and stamping; beads, runs, and workers pages; remote or multi-user
hosting and real authentication beyond the token; per-commit backfill of graph
history and the "when did this link appear" view; cross-project resolution (the
rules are designed, the build is slice 8); user-written graph queries and Weft
queries from the UI; ranked or semantic search; non-markdown artifact pages;
Windows index; the Go-native Truss host; MCP; a managed PostgreSQL.

## Build Slices

Ordered. A slice is complete when its acceptance criteria pass and the tests it
names (TP-022) are green. Tracker items are not filed until this design is
reviewed. Every slice ends with `cd cli && go test ./internal/docindex/...
./internal/server/...` green (plus `bun run test` when the frontend changes) and
`lefthook run pre-commit` passing.

### Slice 0: Trial gate

Run the throwaway trial (§Trial) on a machine with the needed tools and record
the numbers here. No product code.
1. Load time and query times for both corpora are recorded in §Trial results.
2. The truss-gap list is recorded and each gap is marked blocking or not.
3. Proceed only if: first load of Stemma is at most 60 s, a 200-node closure
   at most 200 ms, and no gap blocks D5. A miss goes to the owner with a
   recommendation (switch edges to plain relationships, change batch size, or
   build the memory backend only).

### Slice 1: Thin end-to-end — dependents of a document, through Truss

Depends on the dead-resolver cleanup landing and on Truss exporting a graph API
(or a pinned internal import, open choice 2).
1. `cli/internal/docindex` defines `DocIndex`, with the memory implementation
   over `docgraph` for `Neighbors`, `Closure`, `Issues`.
2. `tools/docindex-sidecar` implements `hello`, `install`, `sync`, `apply`,
   `neighbors`, `closure`, `shutdown` for Project, Document, `DependsOn`, and
   `InProject` only, on the private PostgreSQL.
3. `ddx server --doc-index=auto|off` and `--doc-index-dsn` exist; `auto` uses
   the sidecar when its environment is present, else memory.
4. `docDeps` and `docDependents` return their answers from `DocIndex`.
5. The document page shows "Depends on" and "Depended on by" lists with edge
   kinds. The page still renders; nothing else changes.
6. With the sidecar, the fixture project's dependents equal the memory
   implementation's (TP-022 T-CONF, both backends).
7. `ddx doc graph` and `ddx doc deps` output is identical with no Python on
   PATH and no index directory (T-CLI).
8. T-UI-1 passes against a real server.

### Slice 2: Exposure safety

Lands before any release note mentions the browser.
1. Browser mode binds loopback and does not start tsnet without a flag (T-SEC-1).
2. Host and Origin checks refuse the cases in T-SEC-2.
3. Responses carry the CSP and headers above (T-SEC-3).
4. `sanitizeDocument()` passes the payload table (T-SAN); the editor,
   `documentWrite`, and graph-repair mutations are absent from the browser
   schema subset (T-HTTP).
5. The asset route refuses traversal, symlink escape, dotted directories, and
   oversize files (T-SEC-5).
6. One hostile-document page renders inert end to end (T-UI-2); no edit control
   exists (T-UI-3).
7. If open choice 4 is accepted: the token flow works and a request without it
   gets 401 (T-SEC-6).

### Slice 3: Index lifecycle

1. Start performs `sync`: an unchanged project sends no document subgraphs.
2. Editing a document is visible in answers within 2 s; `lagging` is true until
   then (T-LIFE-1).
3. Deleting the data directory and starting rebuilds an index equal to the
   previous one (T-LIFE-2).
4. Each rebuild trigger in §Data Flow rebuilds; killing the sidecar falls back,
   then recovers (T-LIFE-3, T-PROTO).
5. Responses carry `indexedCommit`, `indexedAt`, `lagging`; the UI banner shows
   for `lagging` and `dirty`.

### Slice 4: Typed links, requirements, sections, issues

1. The shared parser reads `ddx.links` with kinds (T-PARSE); `ddx doc deps`
   output includes them, documented in FEAT-007.
2. The mapper emits Section, Requirement, `Contains`, `Defines`, `Cites`, Issue,
   `Raises` with the resolution rules above (T-MODEL).
3. `docCites` and `docIssues` exist; a requirement page and an issue list render.
4. The Stemma fixture's `FR-61` citing set and the HELIX dangling-link set
   match the independent scan (T-CONF).

### Slice 5: Freshness and change

1. Stale uses the `docgraph` rule over stored hashes and reports "no review
   stamps" when none exist (T-CONF).
2. `docHistory` and `docDiff` return git results equal to `ddx doc history` and
   `diff` (T-HTTP).
3. A changed-since view lists changed documents and untouched dependents
   (T-CONF).

### Slice 6: Text search

1. `search` returns documents and sections containing a query, with snippets,
   case-insensitive, in stable order, from a Go in-memory text index (T-CONF).
2. The command palette uses it.

### Slice 7: Project-scoped routes and graph view

1. Document and graph pages are served under `/projects/:projectId/...` and the
   node grammar is not reachable for them.
2. The graph view shows a bounded neighborhood with node and edge kind filters;
   above the size limit it asks for a document first.
3. Budgets in FEAT-030 are met on a generated 500-document corpus (T-PERF).

Slices 0 to 7 are the first version. Slice 8 follows.

### Slice 8: Beyond the first version

Multi-project registration and cross-project resolution (FR-23 third clause);
"when did this link appear" from the journal and a backfill from `git log`; the
Go-native host if Truss ships graph operations for it.

## Trial

A throwaway load of the HELIX and Stemma documents into a disposable
PostgreSQL through Truss, then the six questions. The trial code is not
committed.

**Status:** not run. The build machine was reassigned before the database step,
so the model-to-JSON extraction is done and the database steps are handed over
with exact commands. Nothing below is a measurement of Truss yet.

**Done:** the corpora were mapped to the §Domain Model in Python with no database
(counts in §Domain Model). Mapping and parsing took 0.1 s (HELIX) and 0.3 s
(Stemma), which is the in-memory baseline a database load must be compared with.
Expected answers for the questions are in the extracted JSON for checking:
`stemma:doc:stemma.prd` has 79 direct and 183 transitive dependents; FR-61 of
`stemma.prd` is cited from 33 sections of 21 documents; `helix:doc:helix.prd`
has 33 direct and 42 transitive dependents in this model (32 and 41 from
`depends_on` and `ddx.links` alone, the rest from a body link); the upstream
closure of Stemma `SD-009` is 45 documents; HELIX has 8 missing-dependency
issues.

**To run** (needs: Python 3.11+, `uv`, network access to PyPI and GitHub release
assets, about 1 GB disk, 2 cores, no root, no containers; roughly 15 minutes
plus download):

1. `uv venv trial-venv && uv pip install --python trial-venv/bin/python "umf-truss[local,native,query]" --find-links https://github.com/DocumentDrivenDX/pgserver/releases/expanded_assets/pg18.6-pgv0.8.6-r2`
2. Start the disposable server: `trial-venv/bin/truss-local-postgres --data-dir ./trial-pg --install` (prints the connection URI; keep it running).
3. Register a UMF catalog for §Domain Model (association variant), then load the nodes and edges from the extracted JSON in groups of at most 1,000 operations through `truss.graph.GraphInterface`. Time: install, catalog accept, load per corpus.
4. Repeat with plain relationships (no association record) loaded through group `CreateEdge`, to compare Weft relationship queries with neighborhood reads.
5. Run and time, five runs each, warm and cold: dependents and dependencies of `stemma:doc:stemma.prd` (direct and closure), closure of `SD-009` upstream (45 expected), citations of FR-61, the HELIX issue list, and one document replace (`replace_document`) after a one-line edit. Run `history.revisions` on one edge after the replace. Probe for any full-text operator.
6. Record load time, query times, row counts against the expected answers, and the gap list.
7. Clean up only what the trial created: stop the server (Ctrl-C), `rm -rf trial-pg trial-venv`.

### Trial results

Pending. Fill in: environment (CPU, disk, PostgreSQL, Truss versions); load
time per corpus and variant; query times; gap list with blocking marks.

## Risks

| Risk | Mitigation |
|---|---|
| Truss graph API stays unexported and shifts | Pin the version; the sidecar is the only importer; request a stable export (open choice 2) |
| Association edges cannot be queried, so closure is many reads | Trial step 4 compares; plain relationships are a sidecar and catalog change only |
| Heuristic requirement citation resolves wrongly | Unresolved is reported, never guessed; the unresolved count is shown on the project page |
| The in-memory fallback and the index diverge | One conformance test over both (T-CONF) |
| Python and PostgreSQL friction deters use | Optional; the fallback answers most questions; no new dependency for the CLI |
| Server surface grows back into the cut features | The browser schema subset has no mutations and no beads or runs pages |

## Open Choices for the Owner

1. **Accept Python, `uv` and PostgreSQL 18 as an optional dependency for the
   index, on Linux and macOS only?** Recommendation: yes, optional, because the
   in-memory fallback answers most questions without it. Proceed only if the
   trial passes.
2. **Ask Truss to export a stable Python graph API (and publish the pgserver
   wheel on PyPI).** Recommendation: file the request now; until it ships, pin
   an exact `umf-truss` version and accept the internal import for slice 1 only.
3. **tsnet off by default for the browser.** `ddx server` starts tsnet unless
   disabled (ADR-006 chose it). Recommendation: browser mode starts loopback
   only and tsnet needs `--tsnet`. This narrows ADR-006's default for this
   surface.
4. **Per-start access token on loopback.** Recommendation: yes, in slice 2,
   because private repositories on a shared machine are readable by any local
   user otherwise.
