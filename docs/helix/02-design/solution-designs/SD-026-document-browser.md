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
---
# Solution Design: Document Browser

**Status:** Proposed, revised 2026-12-12 after review and owner answers. The
data-model trial (§Trial) is running; the Truss-backed store waits for its result
and for the Truss Go module.

## Scope

Feature scope: FEAT-030 (this record is SD-026-document-browser). A local,
read-only browser for one person's checkouts, with links between the loaded
projects. Questions and real examples are in FEAT-030; the Truss decision, what
DDx needs from Truss, and the rejected options are in ADR-030. The design is one
Go listener, one Go reader, and one Go interface to the graph store.

## Requirements Mapping

| Requirement | Designed in | Slice |
|---|---|---|
| FR-19 browse, typed links | §Reader, §Listener | 2 |
| FR-19 links across projects | §Projects and Cross-Project Links | 2 |
| FR-19 requirement links | §Domain Model | 3 |
| FR-20 stale, changes, search | §Slices (slice 4) | 4 |
| FR-21 index is derived and optional | §Snapshots, §Truss | 0, 5 |
| FR-22 exposure | §Listener, §Safety | 1 |
| FR-23 broken, duplicate, unloaded-project links | §Projects and Cross-Project Links | 2 |

## Solution Approaches

1. **Go reader plus Truss embedded as a Go module (chosen).** Go parses, serves,
   and guards. Truss, behind the store interface, answers graph questions. When
   Truss is not ready the Go reader still lists and renders documents and shows
   direct links, including links across projects, with a notice.
2. **Go only.** Fits the corpus size best and is what the fallback already is.
   Not the whole answer because the owner chose Truss.
3. **Python child, Python HTTP server, direct SQL, extending `ddx server`.**
   Rejected in ADR-030.

## System Decomposition

```
browser ──HTTP──▶ docbrowser listener (Go, 127.0.0.1, allowlisted mux)
                      │ reads
                      ├─ SetSnapshot (immutable: every loaded project's documents, links, requirements, issues, bodies, search text)
                      └─ graphstore.Store ──▶ fake (memory)  |  Truss module ──▶ private PostgreSQL (Unix socket)
```

- `cli/internal/docbrowser`: the listener, the project list, the scanner, the
  `SetSnapshot` type. New package. It does not touch `internal/server`, GraphQL,
  or the existing routes.
- `cli/internal/docbrowser/graphstore`: the `Store` interface, the in-memory
  fake, and the contract tests both pass. The Truss adapter lives beside them.
- `cli/cmd/doc_browse.go`: `ddx doc browse [--project name=path ...]`.
- Frontend: a new route group served by the new listener. The markdown view and
  `D3Graph` components are reused; the data loading is new JSON calls, not GraphQL.
  The document editor, `documentWrite`, and the integrity repair actions are not
  used.

## Reader

The scanner reuses `docgraph.ParseDocument` per file, not `BuildGraph`, because
`BuildGraph` drops the second file of a duplicate id, drops unresolved
wikilinks, merges `inputs` and body links into `depends_on`, and treats a missing
review hash as stale. The scanner keeps what it needs:

- every file with a `ddx:` header, including duplicates;
- each link with its origin (`depends_on`, `inputs`, `links` with kind, `body`);
- links that do not resolve, as issues;
- review stamps as three states: **stamped and matching**, **stamped and
  behind**, **unstamped**. `ddx doc stale` reports every unstamped document with
  dependencies as stale ("missing review hash"; 185 of Stemma's 190 documents).
  The browser shows those as "unstamped", not as fresh and not as stale.

`typed links` (`ddx.links` with kinds) and qualified references
(`<project>:<id>`, §Projects and Cross-Project Links) are added to
`docgraph.ParseDocument` once, so the CLI and the browser read the same fields
(FEAT-007). The CLI reports a qualified reference as external, not as missing.

## Projects and Cross-Project Links

Links between projects are in the first version. This section is what the real
HELIX and Stemma documents need.

### What the real documents contain

Pinned at HELIX v0.28.0 (`eb3ba50`, `docs/helix/`, 66 documents) and Stemma
0.0.29 (`871a4ad`, `docs/stemma/`, 190 documents):

| Fact | Count |
|---|---:|
| Declared links from HELIX to Stemma (`depends_on`, `ddx.links`) | 0; no HELIX markdown, YAML, or JSON file mentions Stemma |
| Declared links from Stemma to HELIX | 0; all 564 Stemma frontmatter references resolve inside Stemma |
| Stemma documents that mention HELIX in prose | 12 of 190, about 20 lines, none naming a document id or path in HELIX |
| Ids defined in both projects | 16: `CONTRACT-001` to `CONTRACT-003`, `FEAT-003`, `FEAT-004`, `FEAT-006` to `FEAT-014`, `SD-002`, `SD-003` |
| HELIX links to an id HELIX does not define (8 links, 6 ids) that Stemma does define | 2 ids: `FEAT-004` to `FEAT-002`, `SD-002` to `SD-001` |

Examples of the prose: Stemma ADR-001 "Stemma is a separate repository from
HELIX" ("HELIX is the method used to specify and design Stemma (see `.helix.yml`),
not a runtime dependency"); `concerns.md` "a concern in the HELIX concern
catalog"; `architecture.md` "HELIX `hexagonal-architecture`", a concern file in
HELIX that has no `ddx:` header and is not a browsable document; FEAT-012 "the
HELIX React guideline". Stemma CONTRACT-006 cites Innsigle's CONTRACT-001 by
path, a third project.

So the corpora hold no resolvable link between projects today. What they do hold
is a hazard: a lookup of a bare id across projects would link HELIX `FEAT-004`'s
dangling `FEAT-002` to a Stemma feature. The design therefore never resolves a
bare id outside its own project, and tests use a fixture pair, since the real
corpora have nothing to resolve.

### Identity and reference form

- **Project.** A name from the project list (`--project name=path` or the user
  config): lowercase letters, digits, and hyphens, unique in the list. With only
  a path, the name is the repository name from `git remote get-url origin`
  (without `.git`), else the directory name. Authors who write references should
  use the repository name (`helix`, `stemma`) so a reference means the same on
  every computer; the list can override the name locally.
- **Reference.** `<project>:<id>`, for example `helix:FEAT-004`, anywhere
  frontmatter takes an id: `depends_on`, `inputs`, `ddx.links[].id`. No id in the
  corpora contains `:`. Body links and wikilinks are not qualified in the first
  version. An unqualified id is looked up in its own project only, never
  elsewhere. A qualified reference naming the document's own project resolves as
  unqualified.
- **Requirements.** A requirement citation resolves inside its project. Qualified
  requirement citations are not supported in the first version.

### Resolution

Resolved once per refresh, after every project has been scanned:

| Case | Result |
|---|---|
| Project loaded, defines the id once | Link to that document; the page shows the target project, its commit, and whether it was dirty |
| Project is not in the project list | Issue "project `x` is not loaded"; placeholder Document with `state=unloaded` |
| Project loaded, no document defines the id | Issue "not found in `x`"; placeholder with `state=missing` |
| Project loaded, id defined in several files | `ambiguous`, as for duplicates inside one project; all paths listed |

A reference names no revision. It resolves against the checkout as scanned, and
the set snapshot records each project's commit and dirty flag; the page shows
them beside every cross-project link, so a link is always "this document at that
commit". The browser never mixes two revisions of one project. A staleness stamp
hashes upstream content the CLI reads from its own project, so a stamp over a
cross-project upstream is not checked; such links show "stale not checked across
projects". Dependents of a document include documents in other loaded projects
that reference it.

### One refresh, one snapshot

A refresh covers the whole project list: scan every project, resolve every
reference, build one `SetSnapshot` (id, and per project the commit, dirty flag,
documents, links, requirements, issues). If any scan fails the refresh fails and
the previous set snapshot stays. Every response is rendered from one set snapshot
and says its id and each project's commit. `open` only selects a project to
view; it scans nothing.

## Snapshots

A refresh is manual (a button and `POST /api/refresh`); there is no watcher. The
`SetSnapshot` is built in memory first, with bodies and search text. The Truss
index is published from it the same way, one complete set at a time:

1. Go sends the set's nodes and edges to the store in groups, with ids prefixed by
   the set-snapshot id (`<set>:<project>:doc:<ddx.id>`). A put of an edge is two
   group operations and a group takes at most 1,000, so the adapter budgets after
   expansion.
2. One last group writes the `Snapshot` record naming the new id. That single write
   is the publish. Readers ask the store for the id Go holds; a mismatch is "Truss
   not ready", never mixed data.
3. Older snapshot ids are deleted through groups (edges before nodes), keeping the
   last one. An interrupted load leaves unreferenced records that the next refresh
   deletes.

The Go snapshot and the Truss snapshot are built from the same scan, so they
cannot disagree about content. If the store fails, the Go snapshot still serves.

## Domain Model

One UMF catalog, `ddx-docs`, in one database for all loaded projects. Records
keyed by a string `id`: **Document**, **Requirement**, **Snapshot**. Edges are
association relationships so they have keys; each edge key is a hash of snapshot,
endpoints, origin, and kind. Whether association edges or plain relationships
serve closure better is a trial question (Truss queries refuse association edges
today).

| Kind | Id | Properties |
|---|---|---|
| Document | `<set>:<project>:doc:<ddx.id>` | `project`, `ddx_id`, `path`, `state` (`defined`, `missing`, `unloaded`) |
| Requirement | `<document id>#<FR-n>` | `label` |
| Snapshot | `current` | `snapshot_id`, `indexed_at`, `projects` (text: name to commit and dirty flag) |

| Edge | From → To | Properties |
|---|---|---|
| DependsOn | Document → Document, in any loaded project | `origin`, `kind`, `ambiguous` |
| Defines | Document → Requirement | none |
| Cites | Document → Requirement | `lines` (up to three short excerpts) |

Headings and issues are served by Go from the snapshot, not stored.

Rules:

- **Document ids.** Unique within a project by `ddx.id`. For a duplicate, the
  first path in sorted order keeps the id and the others get `~<8 hex of
  sha1(path)>`; each duplicate is listed as an issue with both paths. Links to a
  duplicated id are `ambiguous`.
- **Missing target.** A link to an id no document defines points at a placeholder
  Document and is an issue (§Projects and Cross-Project Links for other projects).
- **Requirement definitions.** `FR-n` at the start of a heading or list item
  (bold allowed). A table row, such as an acceptance table, is a reference. The
  definition is `<document>#FR-n`, so a requirement id defined in two documents
  stays two requirements (Stemma has eight).
- **Citations.** A reference resolves to the requirement defined in the same
  document; else the single definer among the document's upstream; else the
  single definer in the project; else it is an unresolved reference, listed and
  not linked. A citation points at a requirement only; a section is never a
  target.
- **Revision.** A snapshot is the working tree at scan time. Committed history is
  read from Git on demand (slice 4).

Measured by mapping the corpora with a throwaway script (no database), same pins:

| Project | Documents | Requirements | DependsOn | Defines | Cites | Nodes | Edges | Unresolved references |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| HELIX | 66 (+6 placeholders) | 45 | 92 | 45 | 10 | 117 | 192 | 32 |
| Stemma | 190 | 110 | 660 | 110 | 833 | 300 | 1,713 | 0 |

Both together are about 2,000 edges, about 4,000 expanded group operations, five
groups.

## Store Interface

All DDx code reaches the graph store through this interface and nothing else.
The fake is a map-backed implementation; the adapter implements it over the
Truss Go module. Closure and citation lists are built in `docbrowser` from
`Neighbors`, bounded at 5,000 nodes, so the store needs no query language.

```go
package graphstore

type Key struct{ Type, ID string }        // Type: "Document", "Requirement", "Snapshot"

type Object struct {
    Key   Key
    Props map[string]string
}

type Edge struct {
    Relationship string                   // "DependsOn", "Defines", "Cites"
    ID           string                   // edge key
    From, To     Key
    Props        map[string]string
}

type Op struct {                          // exactly one field set
    PutObject    *Object
    PutEdge      *Edge
    DeleteObject *Key
    DeleteEdge   *struct{ Relationship, ID string }
}

type Direction int
const (Out Direction = iota; In; Both)

type Page struct {
    Edges []Edge
    Next  string                          // opaque; empty when done
}

type State struct {
    Phase   string                        // "starting", "ready", "unavailable"
    Reason  string                        // set when unavailable
    Version string                        // Truss version when ready
}

type Store interface {
    // Open starts or attaches the private database under dir, installs and
    // accepts the catalog, and returns when the store is ready or refused.
    // A refusal is an error; it never removes files under dir.
    Open(ctx context.Context, dir string) error
    State() State
    // Apply writes ops as one atomic group, at most MaxOps expanded operations
    // (an edge put counts two). The same requestID with the same ops returns the
    // original result and changes nothing; different ops are refused.
    Apply(ctx context.Context, requestID string, ops []Op) error
    Object(ctx context.Context, k Key) (Object, bool, error)
    Neighbors(ctx context.Context, k Key, d Direction, relationship, page string, limit int) (Page, error)
    Close() error                         // stops the server; keeps data
}

const MaxOps = 1000
```

The contract tests (T-STORE) run the same cases on the fake and on the real
adapter, so switching changes no caller.

## Truss

- **Where it runs.** In the `ddx` process, as a Go module (ADR-030 §What DDx needs
  from the Truss module). No child process and no install.
- **Private PostgreSQL, no setup.** On first use that needs Truss, DDx unpacks the
  PostgreSQL 18.6 tree carried by the module into
  `$XDG_DATA_HOME/ddx/postgres/<digest>/` after checking its digest, runs
  `initdb` for a cluster under `$XDG_STATE_HOME/ddx/doc-index/<sha256 of the
  sorted project paths>/` (mode `0700`), and starts the server on a Unix socket in
  a short private `0700` directory. It listens on no TCP port, accepts no
  external DSN, and stops when the browser exits. The user does nothing; the page
  shows "starting" meanwhile. Cold start has its own limit of 120 s, and a
  request 10 s.
- **The plain command line.** No `ddx` command except `ddx doc browse` starts,
  reads, or links to the database, and `ddx doc browse --no-truss` does not
  either. `ddx doc graph`, `deps`, `dependents`, and `stale` print the same output
  with Truss absent, broken, or running (T-CLI). If the server tree cannot be
  unpacked, `initdb` refuses (for instance when running as root), or the platform
  is Windows, the browser runs on the Go reader.
- **Storage.** Never `ddxroot.Path` (it prefers an in-repo `.ddx/`) and never
  inside any checkout. `ddx doc browse` refuses to open the store if the resolved
  path is inside a project root. This is home-directory state, kept separate from
  project-local install (vision) because it is a rebuildable cache.
- **Failures.** A refusal to start (directory leased, `postmaster.pid` exists,
  version mismatch) is "Truss unavailable" with the reason. DDx keeps the files
  and serves from Go. DDx never deletes a data directory; the user removes it,
  and `ddx doc browse --status` prints its path.
- **Status.** The page header always shows one of: `Truss <version> ready
  (snapshot S)`, `Truss starting`, `Truss unavailable: <reason>`, `Truss not used
  (--no-truss)`. A build or platform without the module reports `unavailable: not
  in this build`.

## Listener

A separate `http.Server` with its own mux and an allowlist of routes. It shares
no mux with `ddx server`, so the existing REST write routes
(`PUT /api/documents/...`, `PUT /api/docs/{id}`), dispatch routes
(`/api/exec/run`, `/api/agent/...`), GraphQL, MCP, and the CSRF endpoint are
unreachable by construction.

Routes: `GET /` and static assets, `POST /session`, `GET /api/projects`,
`GET /api/set`, `POST /api/refresh`, `POST /api/projects/{name}/open`,
`GET /api/projects/{name}/{documents, documents/{id}, links, requirements/{id},
assets/{path}}` and, in later slices, `stale`, `changes`, `search`.

The project list is `--project name=path` flags or a user config file; the UI
cannot open an arbitrary path. Projects are scanned together (§Projects and
Cross-Project Links).

## Safety

| Threat | Control |
|---|---|
| Network reach | Bind `127.0.0.1` only; no flag accepts another address; no tsnet code path; the port is chosen at start and printed |
| Another site reading documents through the listener | Exact `Host` match including the port; `POST` needs `Origin` equal to the listener; no CORS headers; GET answers carry `Cache-Control: no-store` |
| Another local user | One-use token printed in the URL fragment (`#t=…`, not sent to any server or log); the page `POST`s it once to `/session` for an `HttpOnly`, `SameSite=Strict` cookie; every read and asset needs the cookie |
| Hostile markdown or HTML | `sanitizeDocument()` (DOMPurify; scripts, handlers, `style`, `form`, `input`, `iframe`, `object`, `embed`, `link`, `meta`, `base`, SVG removed; links limited to project paths, `#`, `http(s)` with `noopener noreferrer`) plus a CSP `default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`, `nosniff`, `no-referrer`. Frontmatter is escaped text. Remote images are not fetched |
| Reading outside the project | At open time resolve the project root and every configured root with `EvalSymlinks`; the scanner does not follow symlinked directories; a file whose resolved path leaves the root is skipped and listed as an issue; assets are served only from paths the snapshot recorded, never from a request path; `.git/` and `.ddx/` are denied; no library fallback (`resolver_documents.go` is not used) |
| Git argument injection (later slices) | A revision is resolved with `git rev-parse --verify --end-of-options <input>^{commit}` to a 40-hex id before any diff or tree read; the existing `ddx doc diff` pass-through is not used |
| Oversize or malformed files | Over 2 MiB: listed, not rendered; parse errors become issues |
| Executable documents | `ddx.execution` is shown as text and never run |

Residual: a process of the same user can read the files anyway.

## Slices

Ordered. Each ends with the TP-022 tests it names green. No tracker items yet.
Slices 0 to 4 need no Truss and no database: the whole browser works against the
fake and the Go reader. Slice 5 needs Truss.

### Slice 0: Store seam (can start now)

1. The `graphstore` package: interface, in-memory fake, and the contract tests
   (T-STORE) on the fake.
2. The set-snapshot publish protocol (§Snapshots) written against the fake:
   groups, publish, deletion of old ids, and a load interrupted before publish
   (T-SNAP).

### Slice 1: Safe listener (can start now)

1. `ddx doc browse` starts the listener on loopback with the allowlisted mux; the
   legacy write and dispatch routes return 404 (T-SEC-ROUTES).
2. Host, Origin, token, cookie, and confinement behave as in §Safety (T-SEC-EDGE,
   T-SEC-FS, T-SAN).

### Slice 2: Projects, typed links, cross-project links, refresh (can start now)

1. The project list, names, and set refresh (T-SET).
2. A document page renders through `sanitizeDocument()` under the CSP and shows
   its dependencies and dependents with origin and kind, from the Go snapshot,
   with unresolved and duplicate issues (T-SCAN, T-UI-1).
3. `ddx.links` kinds and qualified references are read by
   `docgraph.ParseDocument`; `ddx doc deps` output includes them and reports a
   qualified reference as external (T-SCAN, T-CLI).
4. Cross-project resolution: resolved, not loaded, not found, ambiguous, a bare id
   never leaving its project, and the commit shown beside each link (T-XPROJ).
5. Refresh rebuilds the set snapshot; two requests during a refresh each see one
   whole snapshot; a failed scan of any project keeps the previous one (T-SNAP).
6. The header shows the Truss state; with the fake or `--no-truss` the page works
   and says so (T-UI-1).

### Slice 3: Requirement links and closure (can start now, against the fake)

1. Requirements are defined only from headings and list items; a table row is a
   reference (T-SCAN).
2. A requirement page shows its definition and the documents that cite it;
   Stemma `FR-61` lists its 21 citing documents. Closure pages are built from
   `Neighbors`, bounded at 5,000 nodes (T-UI-1, T-STORE).
3. An unresolved reference is listed, not linked.

### Slice 4: Stale, changes, search (can start now)

1. Stale shows the three states; the "unstamped" count is displayed.
2. Changes since a revision parses that revision's Git tree on demand, so
   deleted and moved documents are included; the revision is resolved to a commit
   id first; the list shows changed documents and their untouched dependents,
   across loaded projects at their scanned commits (T-GIT).
3. Search is a case-insensitive substring over the snapshot's text, with the
   heading found by Go.
4. Document history and diff use resolved commit ids.

### Slice 5: Truss-backed store (waits for Truss)

Waits for: the Truss Go module with the graph interface, catalog accept, and
local PostgreSQL (ADR-030 §What DDx needs from the Truss module), and the
trial result.

1. The adapter implements `Store` over the module and passes T-STORE unchanged.
2. First-use unpack, `initdb`, start, stop, and every refusal (T-TRUSS-REAL).
3. The pinned dependency, the build size measured, and the release builds still
   cross-compiled.
4. One Linux job runs T-TRUSS-REAL. The owner approves the job before it is added.

### Later

Live updating; external PostgreSQL; incremental per-file updates; edge history
from the Truss journal; qualified requirement citations and qualified body links.

## Trial

A trial of the data model and queries runs on another machine through Truss's
Python host. It loads the HELIX and Stemma documents into a disposable
PostgreSQL and asks the questions below. It does not test the Go module,
embedding, or PostgreSQL packaging. Its code is not committed; its inputs are
`extract.py`, `gen_catalog.py`, `loader.py`, `ddx-docs.umf.json`,
`ddx-docs-plain.umf.json`, `helix.json`, and `stemma.json`, from
`/home/erik/orca-handoff/ddx-doc-browser-trial/`, on the pinned corpora and
Truss 0.0.58.

Expected answers (from `extract.py`): Stemma 300 nodes, 1,713 edges;
`stemma.prd` has 79 direct and 183 transitive dependents; `SD-009` has an
upstream closure of 45; `FR-61` is cited by 21 documents; HELIX has 117 nodes,
192 edges, 8 missing dependencies, and `helix.prd` has 33 direct and 42
transitive dependents. The corpora hold no cross-project link, so the trial has no
cross-project case; one-database loading of both is the trial's closest test.

Pending: load time per corpus, closure times and read counts against those sizes,
the gap list (each marked blocking or not for §Domain Model), association versus
plain relationships, replacement of one document, edge history, and a load killed
mid-way leaving the `Snapshot` record unchanged. Gate: a Stemma snapshot loads in
60 s or less and a 200-node closure takes 200 ms or less; otherwise bring the
numbers to the owner with a recommendation (plain relationships, or Go only).

### Trial results

Pending.

## Risks

| Risk | Mitigation |
|---|---|
| The Truss Go module does not arrive or needs cgo | Slices 0 to 4 run on the fake; the Go reader is the product until slice 5 |
| Binary grows by the PostgreSQL tree | Measure in slice 5; fallback is a verified download on first use (Open Choices) |
| Closure by repeated reads is slow | Trial; plain relationships are a catalog change in the adapter only |
| Full rewrite per refresh is slow | Trial measures it; refresh is manual; incremental updates are Later |
| Cross-project references are absent in real documents | Fixture pair in tests; real-corpus test asserts no bare id crosses projects |
| Project names differ between computers | Default from the repository name; the page shows the name it used |

## Traceability

FR-19 to FR-23 map to slices in Requirements Mapping. Tests are in TP-022. The
decision record is ADR-030.

## Open Choices for the Owner

1. **Embedded PostgreSQL size.** Carrying the server grows every `ddx` binary
   (the Python wheel's tree is 37 MB unpacked; compressed size unmeasured).
   Recommended: embed, measure in slice 5, and fall back to a digest-checked
   download on first use only if the growth is above 20 MB compressed.
2. **cgo.** If Truss can offer the Go host only through cgo, DDx releases need a
   C toolchain and a per-platform Weft build. Recommended: require a build
   without cgo from Truss (ADR-030 need 4); if it cannot, ship the browser in a
   separate build and keep the main binary pure Go.
