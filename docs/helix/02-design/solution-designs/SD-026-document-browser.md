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

**Status:** Proposed, revised 2026-12-12. Slices 1 and 2 are ready to build
(§Build Jobs). Truss enters only at slice 6.

## Scope

Feature scope: FEAT-030 (this record is SD-026-document-browser). A local,
read-only browser for one person's checkouts, with links between the loaded
projects. Questions and real examples are in FEAT-030; the Truss decision, what
DDx needs from Truss, and the rejected options are in ADR-030. The design is one
Go listener, one Go reader, and one Go interface to the graph store.

## Requirements Mapping

| Requirement | Designed in | Slice |
|---|---|---|
| FR-19 browse, typed links | §Reader, §Listener | 1, 2, 3 |
| FR-19 links across projects | §Projects and Cross-Project Links | 2, 3 |
| FR-19 requirement links | §Domain Model | 4 |
| FR-20 stale, changes, search | §Stale, Changes, Search | 5 |
| FR-21 index is derived and optional | §Snapshots, §Truss | 3, 6 |
| FR-22 exposure | §Listener, §Safety | 1 |
| FR-23 broken, duplicate, unloaded-project links | §Projects and Cross-Project Links | 2, 3 |

## Solution Approaches

1. **Go reader and graph in memory, Truss embedded behind one interface
   (chosen).** Go parses, serves, guards, and holds the graph. Every answer works
   from memory. Truss, when ready, serves the same neighbour reads.
2. **Go only.** Fits the corpus size best. Not the whole answer because the owner
   chose Truss.
3. **Python child, Python HTTP server, direct SQL, extending `ddx server`.**
   Rejected in ADR-030.

## System Decomposition

```
browser ──HTTP──▶ docbrowser listener (Go, 127.0.0.1, allowlisted mux)
                      │ reads one immutable set snapshot
                      ├─ documents, bodies, issues (from docbrowser/scan)
                      └─ graphstore.Store: Memory  |  Truss adapter ──▶ Truss module (owns PostgreSQL)
```

- `cli/internal/docbrowser`: listener, sign-in, snapshot, pages' JSON. It does
  not touch `internal/server`, GraphQL, or the existing routes.
- `cli/internal/docbrowser/scan`: document roots, reading, link resolution.
- `cli/internal/docbrowser/graphstore`: the graph types, the `Store` interface,
  `Memory`, the one traversal, and the contract tests. The Truss adapter lives
  beside them.
- `cli/cmd/doc_browse.go`: `ddx doc browse [--project name=path ...]`. It
  overrides the `doc` command's pre-run so it registers with no `ddx server`.
- Frontend: a second Vite entry, `cli/internal/server/frontend/browser/`, without
  SvelteKit (whose inline bootstrap script and GraphQL root layout the CSP and
  listener refuse). It may import `D3Graph`. The editor, `documentWrite`, and
  integrity repair are not used.

## Reader

**Document roots.** A project's roots are those its configuration declares: the
`roots` of `.ddx/graphs/*.yml` (`docgraph.LoadGraphConfigs`) and the `root` of
each flow in `.helix.yml` (`flows`, or the legacy `methodologies`), together.
Only files under them are read; there is no whole-repository fallback. A project
that declares none refuses to load and names both files. A root that resolves
outside the project is an issue and is not read. HELIX and Stemma each declare
one (`docs/helix/`, `docs/stemma/`).

The scanner reuses `docgraph.ParseDocument` per file, not `BuildGraph`, because
`BuildGraph` drops the second file of a duplicate id, drops unresolved
wikilinks, merges body links into `depends_on`, and treats a missing review hash
as stale. It keeps every file with a `ddx:` header, each link with its origin
(`depends_on`, `inputs`, `links` with kind, `body`), and unresolved links.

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
  (without `.git`), else the directory name. Authors should use the repository
  name (`helix`, `stemma`) so a reference means the same on every computer.
- **Reference.** `<project>:<id>`, for example `helix:FEAT-006`, in `depends_on`,
  `inputs`, and `ddx.links[].id`. No id in the corpora contains `:`. Body links,
  wikilinks, and requirement citations are not qualified in the first version.
  An unqualified id is looked up in its own project only. A qualified reference
  naming the document's own project resolves as unqualified.
- **CLI.** `ddx doc` loads one project: a reference to another is external, not
  missing, and does not make a document stale.

### Resolution

| Case | Result |
|---|---|
| Project loaded, defines the id once | Link to that document, with the target project, commit, and dirty flag |
| Project is not in the project list | Unresolved: "project `x` is not loaded" |
| Project loaded, no document defines the id | Unresolved: "not found in `x`" |
| Project loaded, id defined in several files | `ambiguous`; all paths listed |
| Bare id its own project does not define | Unresolved: "not found" |

**Seeing what did not resolve.** The first version shows every unresolved
reference with its document and reason, on the document page, in the issue list,
and from `ddx doc unresolved --project ...`. When other loaded projects define
the id (compared without case), it adds "did you mean `project:id`?" with the
target's title. It never links or edits. The suggestion is an id match only: on
the real corpora it offers `stemma:FEAT-002` and `stemma:SD-001` for two HELIX
links that mean something else, so the title is shown for the author to judge.

A reference names no revision. It resolves against the checkout as scanned. A
staleness stamp over an upstream in another project is not checked, and says so.
Dependents of a document include referrers in other loaded projects.

### Candidate references for the owner

No declared link exists between the two projects, so day one shows none. These
are read from Stemma's prose; HELIX never mentions Stemma. Each would be an
entry in the Stemma document's `ddx.links`. Nothing is added until the owner
approves, and this work does not edit either repository.

| Stemma document | Would reference | Basis in the Stemma text |
|---|---|---|
| `stemma.adr-011` | `helix:ADR-019` (shared editing surface) | "HELIX does this for its documents with `draftsync`" |
| `stemma.adr-011` | `helix:ADR-020` (draft sync; Proposed) | §Over running HELIX's draftsync |
| `stemma.concerns` | `helix:FEAT-006` (concerns and practices) | "a concern in the HELIX concern catalog" |
| `stemma.adr-007` | `helix:FEAT-006` | "Several HELIX library concerns expect required CI and commit-hook gates" |
| `stemma.adr-001` | `helix:helix.prd` | "Stemma is a separate repository from HELIX" |

The `hexagonal-architecture` concern, the React guideline, and the voice profile
that Stemma also names have no `ddx:` header, so nothing can reference them.

## Snapshots

A refresh is manual (a button and `POST /api/refresh`); there is no watcher.

- **One at a time.** A refresh requested while one runs gets 409.
- **Scan validation.** The scanner notes each project's `HEAD` and every file's
  size and modification time, and checks them after reading. A difference means
  the checkout moved: scan once more, then fail.
- **Publication.** Every project is scanned and every reference resolved into one
  immutable set snapshot (id; per project the commit, dirty flag, documents,
  links, issues; and a `graphstore.Memory` over the graph). One pointer swap
  publishes it. A failed refresh keeps the previous one.
- **Readers.** A request takes the pointer once and uses that snapshot to the
  end. Nothing in it is changed or deleted; it is freed when the last reader
  drops it. Every response states the id and each project's commit.
- **Truss copy.** After publication, in the background, ddx marks the Truss store
  as holding no set, waits for reads in progress, calls `ReplaceProject` for each
  project, then marks it as holding set S. A request uses Truss only when it
  holds the request's set id; otherwise it uses `Memory`.

`open` only selects a project to view; it scans nothing.

## Domain Model

One graph, the same in memory and in Truss.

| Node | Id |
|---|---|
| Document | `<project>:doc:<ddx.id>` |
| Requirement | `<project>:req:<ddx.id>#<FR-n>` |
| Unresolved target | `<project>:missing:<reference>`, owned by the referring project |

| Edge | From → To | Properties |
|---|---|---|
| DependsOn | Document → Document or unresolved target, in any loaded project | `origin`, `kind`, `ambiguous` |
| Defines | Document → Requirement | none |
| Cites | Document → Requirement | `lines` (up to three short excerpts) |

A project's snapshot is its nodes and the edges that start at them. Headings and
issues are served from the set snapshot, not stored in the graph.

Rules:

- **Document ids.** For a duplicate `ddx.id`, the first path in sorted order
  keeps it and the others get `~<8 hex of sha1(path)>`; each is an issue with
  both paths. Links to a duplicated id are `ambiguous`.
- **Requirement definitions.** `FR-n` at the start of a heading or list item
  (bold allowed). A table row is a reference. A requirement id defined in two
  documents stays two requirements (Stemma has eight).
- **Citations.** A reference resolves to the requirement defined in the same
  document; else the single definer among the document's upstream; else the
  single definer in the project; else it is listed and not linked. Sections are
  not targets in the first version.

Measured on the pinned corpora with a throwaway script:

| Project | Documents | Requirements | DependsOn | Defines | Cites | Nodes | Edges | Unresolved citations |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| HELIX | 66 (+6 unresolved targets) | 45 | 92 | 45 | 10 | 117 | 147 | 32 |
| Stemma | 190 | 110 | 660 | 110 | 833 | 300 | 1,603 | 0 |

## Store Interface

ddx has one graph representation and one traversal. `Memory` (the fake) and the
Truss adapter implement the same two operations.

```go
package graphstore

type NodeID string
type Node struct { ID NodeID; Kind string; Props map[string]string }
type Edge struct { Kind string; From, To NodeID; Props map[string]string }
type Snapshot struct { Nodes []Node; Edges []Edge } // edges start at these nodes

type Direction int
const (Out Direction = iota; In)

type Store interface {
    // ReplaceProject makes project's nodes and edges equal to s. Projects may
    // be replaced in any order; edges may end in another project.
    ReplaceProject(ctx context.Context, project string, s Snapshot) error
    // Neighbors returns every edge leaving (Out) or entering (In) id.
    Neighbors(ctx context.Context, id NodeID, d Direction) ([]Edge, error)
}
```

Closure and citation lists are one function over `Neighbors`, bounded at 5,000
nodes. Persistence, batching, paging, cleanup after an interrupted replace, and
PostgreSQL ownership are behind the adapter, on the Truss side (ADR-030). The
adapter's constructor and `Close` are not part of the interface.

The contract tests run the same cases on both: replace and read back; replacing
a project again removes what it no longer has; any replace order gives the same
neighbours; after every project of a set is replaced, results equal `Memory`'s.

## Truss

- **Where it runs.** In the `ddx` process, as a Go module carrying a private
  PostgreSQL 18.6 (ADR-030). No child interpreter and no install.
- **What ddx gives it.** One directory,
  `$XDG_STATE_HOME/ddx/doc-index/<sha256 of the sorted project paths>/`, never
  inside a checkout and never `ddxroot.Path` (which prefers an in-repo `.ddx/`).
  Everything under it, and the unpacked server, is the Truss side's.
- **The plain command line.** No command except `ddx doc browse` starts or reads
  the database, and `ddx doc browse --no-truss` does not either.
- **Failure.** Any open or replace error means "Truss unavailable: reason"; the
  browser keeps answering from memory. ddx deletes nothing.
- **Status.** The page header shows one of: `Truss loading`, `Truss <version>
  ready (snapshot S)`, `Truss unavailable: <reason>`, `Truss not used
  (--no-truss)`. A build or platform without the module, Windows included,
  reports `unavailable: not in this build`.
- **Times DDx needs.** A refreshed page within 2 s (memory, never waits for
  Truss). `ReplaceProject` for a Stemma-sized project (300 nodes, 1,603 edges)
  within 10 s. One `Neighbors` read within 1 ms, so a 200-node closure stays
  under 200 ms.

## Listener

A separate `http.Server` with its own mux and an allowlist of routes. It shares
no mux with `ddx server`, so its write, dispatch, GraphQL, MCP, and CSRF routes
are unreachable.

Routes: `GET /` and static assets (no project data), `POST /session`,
`GET /api/projects`, `GET /api/set`, `POST /api/refresh`,
`POST /api/projects/{name}/open`, `GET /api/projects/{name}/{documents,
documents/{id}, links, requirements/{id}, assets/{path}}`, `GET /api/issues`,
and, in slice 5, `stale`, `changes`, `search`, `history`, `diff`.

The project list is `--project name=path` flags or a user config file; the UI
cannot open an arbitrary path.

**Sign-in.** The command prints `http://127.0.0.1:<port>/#t=<launch token>`. The
page removes the fragment and sends the token once, as `Authorization: Bearer`,
to `POST /session`, which returns a session token. The page keeps it in memory
only and sends it as the same header on every `/api` request. There is no cookie
and no browser storage: cookies are shared across loopback ports
([RFC 6265 §8.5](https://www.rfc-editor.org/rfc/rfc6265#section-8.5)). A reload
signs out; pressing Enter in the terminal prints a new link.

## Safety

| Threat | Control |
|---|---|
| Network reach | Bind `127.0.0.1` only; no flag accepts another address; no tsnet code path |
| Another site or local service | Exact `Host` including the port; `POST` needs `Origin` equal to the listener; no CORS headers; `Cache-Control: no-store` on API answers; the header token above |
| Hostile markdown or HTML | `sanitizeDocument()` (DOMPurify; scripts, handlers, `style`, `form`, `input`, `iframe`, `object`, `embed`, `link`, `meta`, `base`, SVG removed; links limited to documents, `#`, and `http(s)` with `noopener noreferrer`; remote images replaced by their alt text) plus CSP `default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`, `nosniff`, `no-referrer`. Frontmatter is escaped text |
| Reading outside the roots | Resolve the project and each root with `EvalSymlinks`; do not follow symlinked directories; skip and list a file whose resolved path leaves its root; `.git/` and `.ddx/` documents are never read; assets are only png, jpeg, gif, or webp files inside the project that a document references, recorded at scan time, fetched with the header and shown as `blob:` URLs; no library fallback |
| Git argument injection (slice 5) | A revision is resolved with `git rev-parse --verify --end-of-options <input>^{commit}` to a 40-hex id first; `ddx doc diff` pass-through is not used |
| Oversize or malformed files | Over 2 MiB: listed, not rendered; parse errors become issues |
| Executable documents | `ddx.execution` is shown as text and never run |

Residual: a process of the same user can read the files anyway.

## Stale, Changes, Search

- **Stale**: stamped and matching, stamped and behind, unstamped. `ddx doc stale`
  calls unstamped documents stale (185 of Stemma's 190); the browser does not.
  An upstream in another project is "not checked".
- **Changes**: the user picks a revision for one project. That revision's tree is
  parsed (its declared roots, else the current ones) and compared by document id
  with the scanned working tree, so uncommitted, deleted, and moved documents
  are included. Other projects are compared with nothing: their baseline is
  their scanned state. Unchanged dependents, in any loaded project, are listed.
- **History and diff**: one document in its own project, resolved commit ids
  only.
- **Search**: case-insensitive substring over every loaded project; each result
  names its project, document, and heading.

## Slices

Ordered, except that 0, 1, and 2 can run at once. Each ends with its TP-022
tests green. No tracker items yet. Only slice 6 needs Truss.

| Slice | Content | Tests |
|---|---|---|
| 0 | Packaging proof. Nothing that carries PostgreSQL starts before it passes | report |
| 1 | Listener, sign-in, safe rendering (§Build Jobs A) | T-SEC-ROUTES, T-SEC-EDGE, T-SAN |
| 2 | Roots, references, unresolved report (§Build Jobs B) | T-ROOTS, T-SCAN, T-XPROJ, T-CLI |
| 3 | `ddx doc browse`: `graphstore` with `Memory`, set snapshot and refresh over `scan`, links, dependents, issues and Truss status on the pages; `ddx doc deps` and `dependents` list typed links | T-STORE, T-SNAP, T-SET, T-UI-1, T-UI-2 |
| 4 | Requirement definitions and citations, requirement pages, closure | T-SCAN, T-UI-1 |
| 5 | Stale, changes, history, diff, search | T-GIT, T-SEARCH |
| 6 | Truss adapter; needs slice 0 and the Truss module (ADR-030) | T-STORE, T-TRUSS-REAL |

### Slice 0: Packaging proof

A throwaway Go program embeds the PostgreSQL 18.6 tree from the `pgserver-pg18`
wheel, unpacks it, runs `initdb`, starts it on a Unix socket, and stops. It needs
no Truss. It is built by the release matrix and answers, in a short report:

1. macOS arm64 and amd64: does the signed and notarized program start the
   unpacked server on a clean machine? (The owner supplies signing credentials.)
2. Linux: does it run on the oldest supported distribution (proposed: Ubuntu
   22.04) and a current one; what happens on musl and on a `noexec` directory?
3. How many compressed bytes does the tree add to a release binary?
4. Which licence notices must ship (PostgreSQL and every bundled library)?
5. Does first start work with no network?

A failed check goes to the owner before slice 6.

## Build Jobs

A and B share no file. Both: Go tests beside the code, `cd cli && go test
./internal/docbrowser/... ./internal/docgraph/... ./cmd/...` green, `lefthook run
pre-commit` passes. Neither touches `cli/internal/server/*.go`, GraphQL, the
existing frontend routes or `app.html`, `go.mod`, the HELIX or Stemma
repositories, or `.ddx/beads.jsonl`.

### A: Listener, sign-in, safe rendering

Files (new unless said):

- `cli/internal/docbrowser/source.go`: the data the listener serves. Job A tests
  use a map-backed one; slice 3 implements it over `scan`.

  ```go
  type Project struct { Name, Commit string; Dirty bool }
  type DocRef struct { ID, Title, Path string }
  type Doc struct { DocRef; Frontmatter, Body string }
  type Source interface {
      Projects() []Project
      Documents(project string) ([]DocRef, bool)
      Document(project, id string) (Doc, bool)
      Asset(project, path string) ([]byte, bool)
  }
  ```
- `cli/internal/docbrowser/{server.go,auth.go,web.go}` and `web/dist/.gitkeep`.
- `cli/internal/server/frontend/browser/{index.html,main.ts,vite.config.ts}`:
  plain TypeScript; project list, document list, one rendered document.
- `cli/internal/server/frontend/src/lib/browse/{sanitize.ts,sanitize.test.ts}`.
- Edit: `package.json` (a `build:browser` script into
  `cli/internal/docbrowser/web/dist`), `cli/Makefile` (`frontend-build` runs it),
  `.gitignore` as needed.

Behaviour: §Listener and §Safety for the routes `/`, static assets, `/session`,
`/api/projects`, `documents`, `documents/{id}`, `assets/{path}`. The package
exposes a constructor taking a `Source`, listens on `127.0.0.1:0`, and returns
launch links. No CLI command (slice 3).

Acceptance:

1. `TestSecRoutes`: `PUT /api/documents/x`, `PUT /api/docs/x`,
   `POST /api/exec/run/x`, `POST /api/agent/run`, `/graphql`, `/mcp` are 404.
2. `TestSecEdge`: loopback bind; wrong `Host` or port refused; `POST` without
   the right `Origin` refused; `/api` without the header is 401; the launch token
   works once; no response sets a cookie or a CORS header; CSP and `nosniff`
   present.
3. `TestSecAssets`: only what `Source.Asset` returns is served; `..` and absolute
   paths are 404.
4. `sanitize.test.ts`: the T-SAN payloads are inert and ordinary markdown
   survives.
5. `bun run build:browser` output contains no inline script.

Also must not touch: `cli/internal/docbrowser/scan`, `cli/internal/docgraph`,
`cli/cmd`.

### B: Roots, references, unresolved report

Files (new unless said):

- `cli/internal/docgraph/reference.go`: parse `<project>:<id>`
  (`^[a-z0-9][a-z0-9-]*:[^:\s]+$`; anything else is a bare id) and derive a
  project name (§Identity).
- Edit `docgraph/frontmatter.go`, `docgraph.go`: `Document.Links` (`id`, `kind`
  from `ddx.links`), kept out of `DependsOn` so staleness is unchanged; a
  reference to another project raises no `missing_dep` and no stale reason; one
  to the own project becomes the bare id.
- `cli/internal/docbrowser/scan/{roots.go,scan.go,resolve.go}` and
  `testdata/corpus-a`, `corpus-b` (TP-022 §Test Data).
- `cli/cmd/doc_unresolved.go`; edit `cli/cmd/doc.go` only to add it and to print
  `(external)` in `deps`.

Behaviour: `scan.Load(ctx, []scan.Config{Name, Path})` applies §Document roots,
§Reader, §Resolution, scan validation (§Snapshots), and the confinement row of
§Safety. It returns, per project, name, commit, dirty flag, documents (id, key
with duplicate suffix, path, title, frontmatter, body, links with origin, kind,
target and state), recorded assets, and issues; and the unresolved list with
suggestions. `ddx doc unresolved --project [name=]path ...` (default: the current
project) prints one line per unresolved reference: document, reference, reason,
and any "did you mean `p:id` (title)?". It exits 0.

Acceptance:

1. `TestReference`, `TestProjectName`: forms and name sources; duplicate or
   invalid names refused.
2. `TestRoots`: `.ddx/graphs` roots, `.helix.yml` flows, both, neither (error), a
   root outside the project; a file outside the roots is never read.
3. `TestScan`: the four link origins; duplicates kept; unresolved wikilink and
   missing id listed; symlinks, `.git/`, `.ddx/`, oversize, and malformed files
   per §Safety; a file changed during the scan causes one rescan, then an error.
4. `TestXProj`: resolved, not loaded, not found, ambiguous, own-project
   qualified, a bare id defined only elsewhere (unresolved, with suggestion),
   cross-project dependents.
5. `TestDocUnresolved`: the command's output on the fixture pair.
6. `TestDocDepsExternal`: `ddx doc deps` prints `(external)`; `ddx doc stale`
   does not list the document for that reference.
7. By hand on the pinned checkouts: zero resolved cross-project links, and
   HELIX's eight dangling links listed. Report the output; commit nothing from
   those repositories.

Also must not touch: any file job A lists, `cli/internal/docbrowser/*.go`, the
frontend.

## Trial

The data model was tried through Truss 0.0.58's Python host on the pinned
corpora. It accepted all nodes and edges, including edges across projects, and
refused every neighbour read. Loading Stemma took 35 to 40 seconds. The Truss
team has both. It did not test the Go module or packaging.

Slices 0 to 5 depend on neither answer. Slice 6 needs neighbour reads that work
and the times in §Truss. Truss CONTRACT-016 limits neighbourhood reads to
association edges, so the catalog is chosen with Truss, inside the adapter.

Expected answers for T-TRUSS-REAL and any rerun: Stemma 300 nodes, 1,603 edges;
`stemma.prd` has 79 direct and 183 transitive dependents; `SD-009` has an
upstream closure of 45; `FR-61` is cited by 21 documents; HELIX has 117 nodes,
147 edges, 8 missing dependencies, and `helix.prd` has 33 direct and 42
transitive dependents.

## Risks

| Risk | Mitigation |
|---|---|
| Truss does not arrive, needs cgo, or misses the times | Every answer works from memory; slice 6 waits |
| The embedded server fails signing, compatibility, size, or licences | Slice 0, before anything depends on it |
| Real documents have no cross-project references | Fixture pair; unresolved report; candidate list for the owner |
| Project names differ between computers | Default from the repository name; the page shows the name it used |

## Traceability

FR-19 to FR-23 map to slices in Requirements Mapping. Tests are in TP-022. The
decision record is ADR-030.

## Open Choices for the Owner

1. **Candidate references.** Approve any of the five in §Candidate references.
2. **cgo.** Recommended: require a build without cgo from Truss (ADR-030); if it
   cannot, ship the browser in a separate build.
3. **Size.** If slice 0 finds more than 20 MB compressed, choose between paying
   it and a digest-checked download on first use.
