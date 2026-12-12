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

**Status:** Proposed, revised 2026-12-12. Jobs A and B (§Build Jobs) are ready;
job C follows them. Truss enters only at slice 7.

## Scope

Feature scope: FEAT-030 (this record is SD-026-document-browser). A local,
read-only, local-first browser for one person's checkouts, with links between the
loaded projects. The page keeps a full copy of them in PGlite (PostgreSQL in
WebAssembly, in browser storage) and reads only that copy. The local `ddx`
process syncs it. Questions and real examples are in FEAT-030; the Truss
decision and rejected options are in ADR-030.

## Requirements Mapping

| Requirement | Designed in | Slice |
|---|---|---|
| FR-19 browse, typed links | §Local Copy, §Reader | 1, 2, 3 |
| FR-19 links across projects | §Projects and Cross-Project Links | 2, 4 |
| FR-19 requirement links | §Domain Model | 5 |
| FR-20 stale, changes, search | §Local Copy, §Stale, Changes, Search | 3, 6 |
| FR-21 derived, offline, fresh or not | §Sync, §Local Copy | 3, 4, 7 |
| FR-22 exposure | §Listener, §Safety | 1, 3 |
| FR-23 broken, duplicate, unloaded-project links | §Projects and Cross-Project Links | 2, 3 |

## Solution Approaches

1. **Local-first copy in the page, synced by the Go process (chosen).** Go
   parses, resolves, and publishes records. The page stores them in PGlite and
   answers every question from them, with the server running or not.
2. **Pages that call the server per view.** Rejected by the owner.
3. **Python child, Python HTTP server, direct SQL, extending `ddx server`.**
   Rejected in ADR-030.

## System Decomposition

```
ddx doc browse (Go, 127.0.0.1)                     browser, same origin
  docbrowser/scan ─▶ graphstore.Store ─▶ POST /api/sync ─▶ apply ─▶ PGlite ◀─ queries ◀─ pages
                     Memory | Truss adapter          service worker serves the app offline
```

- `cli/internal/docbrowser`: listener, sign-in, refresh, sync.
- `cli/internal/docbrowser/scan`: document roots, reading, link resolution.
- `cli/internal/docbrowser/graphstore`: record types, the `Store` interface,
  `Memory`, contract tests, later the Truss adapter.
- `cli/cmd/doc_browse.go`: `ddx doc browse [--project name=path ...] [--port n]`.
  It overrides the `doc` command's pre-run so it registers with no `ddx server`.
- Frontend: a second Vite entry, `cli/internal/server/frontend/browser/`, without
  SvelteKit (whose inline bootstrap script and GraphQL root layout the CSP and
  listener refuse). It may import `D3Graph`. The editor, `documentWrite`, and
  integrity repair are not used.
- `cli/internal/server/frontend/src/lib/browse/`: sanitizer, PGlite schema, apply,
  and **every query**.

**One graph model, one set of queries.** The model is §Domain Model: Go declares
the record types in `graphstore`, and the page's schema holds the same records.
Questions (lists, links both ways, closure, citations, search, issues) are SQL in
`browse/db/queries.ts` and nowhere else. Go keeps no graph queries: it holds scan
results and the records to sync. Its one graph walk is during a scan, to resolve
a requirement citation through a document's upstream. `ddx doc` keeps using
`docgraph`.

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

## Domain Model

One model, the same in the store and in the page.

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

A project's records are its nodes, the edges that start at them, its issues, and
its referenced images. A document node carries path, title, frontmatter, body,
and stale state, so the page needs nothing else.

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

## Sync

A refresh is manual (a button, `POST /api/refresh`); there is no watcher.

- **One refresh at a time**; a second gets 409.
- **Scan validation.** The scanner notes each project's `HEAD` and every file's
  size and modification time, and checks them after reading. A difference: scan
  once more, then fail.
- **Publication.** Every project is scanned and every reference resolved, then
  every project is replaced in the store under one write lock. A failed scan
  publishes nothing. Sync reads under the read lock, so one answer is one set.
- **Request.** `POST /api/sync` with the page's format number and, per project,
  its position. The answer lists every loaded project with name, commit, dirty
  flag, scan time, new position, and either the changes after the old position or
  a full copy marked `reset`.
- **Full copy** when there is no position (first sync), the position is unknown
  (a restarted server has a new epoch), the store no longer retains what follows
  it (a gap), or the format number differs, which also drops the page's database.
- **Apply.** One PGlite transaction for the whole answer: reset projects are
  emptied, upserts and deletes applied, projects absent from the answer removed,
  positions stored. An interrupted apply changes nothing. A Web Lock lets one tab
  sync at a time.
- **When.** After sign-in, after Refresh, and every 30 s while the page is
  visible. No answer means "offline"; the page keeps its copy.

```go
package graphstore

type Key struct { Kind, ID string }       // "node", "edge", "issue", "asset"
type Record struct { Key Key; Value json.RawMessage }
type Position struct { Epoch string; Seq uint64 }
type Changes struct { To Position; Reset bool; Upserts []Record; Deletes []Key }

type Store interface {
    // ReplaceProject makes project's records equal to records.
    ReplaceProject(ctx context.Context, project string, records []Record) error
    // Changes returns what happened after a position, or a full copy with Reset.
    Changes(ctx context.Context, project string, after Position) (Changes, error)
}
```

There is no neighbour read: the server asks no graph question. Contract tests:
from the zero position the answer is a reset equal to the last replace; applying
any later answers to it yields the latest records; an unchanged replace yields
nothing; a foreign epoch resets.

**First, ddx's own sync.** `Memory` keeps each project's records, a sequence
number, and deletions since the process started. Its epoch is random per process.
**When Truss is ready**, the adapter replaces `Memory`: Truss stores the records
and its change feed supplies positions, changes, and resets. The endpoint, page
schema, and queries stay; positions are opaque to the page. ddx's apply code may
later give way to Truss's browser client. Neither is usable today: Truss marks
its PGlite prototype "not distributable" and it holds no relationships, and
change-feed CONTRACT-006 is a draft, partly proposals.

**Truss in `ddx`** (slice 7). It runs in the process as a Go module with a
private PostgreSQL. `ddx` gives it one directory,
`$XDG_STATE_HOME/ddx/doc-index/<sha256 of the sorted project paths>/`, never
inside a checkout and never `ddxroot.Path` (which prefers an in-repo `.ddx/`).
No command except `ddx doc browse` starts or reads it, and `--no-truss` does
not either. Any open or replace error drops Truss for the session: `Memory`
serves, the page gets a full copy and shows the reason, and `ddx` deletes
nothing. A build or platform without the module, Windows included, says so.

## Local Copy

- **What it holds.** For every loaded project: all documents with frontmatter and
  body, requirements, links, issues, referenced images, and freshness. It is
  derived, never edited, and can always be copied again.
- **Schema.** `project`, `node`, `edge`, `issue`, `asset`, and `meta(format)`.
  PGlite runs in its multi-tab worker on IndexedDB (`idb://ddx-docs`).
- **Offline.** A service worker caches the app (never `/api`, never document
  data), so a reload or new tab works with the server stopped.
- **Freshness.** The header shows, per project, commit, dirty flag, and scan
  time, plus one of: `synced <time>`, `offline, copy from <time>`, `not signed
  in, copy from <time>`, `no copy yet`. Also the sync source: `ddx`, `Truss
  <version>`, or `Truss unavailable: <reason>`.
- **Needs the server:** refresh, and slice 6's changes-since-revision, history,
  and diff, which read Git.

**Edits (later).** The page would need an outbox of edits, each with the content
hash it was made from. The server would need its own authorized write route that
applies an edit only if the file still has that hash, reports a conflict
otherwise, and rescans so the result returns through sync. Files stay
authoritative.

## Size and Speed

Measured with PGlite 0.6.3 under Node 26 on a 24-core laptop, loading both pinned
corpora (417 nodes, 1,750 edges). A browser on IndexedDB is not yet measured.

| | HELIX | Stemma |
|---|---:|---:|
| Document text | 0.68 MB | 2.15 MB |
| Full copy as JSON (gzip) | 0.72 MB (0.22) | 2.45 MB (0.72) |
| Referenced images | 2 files, 0.67 MB | none |

First database start 2.1 s; loading both 0.12 s; reopening 0.2 s; search 40 ms;
`stemma.prd`'s 183 transitive dependents 4 ms. The database is 10 MB and its
directory 43 MB. PGlite's WebAssembly and data are 16 MB, 5.4 MB gzipped; `ddx`
embeds and serves them gzipped, so every binary grows by about that.

Targets, both projects, desktop Chromium:

| Action | Target |
|---|---|
| First copy, from sign-in to searchable, including first database start | 10 s |
| Refresh after a few documents changed, button to page | 3 s |
| Full copy again into an existing database | 5 s |
| Reopen an existing copy, server running or not | 2 s |
| Search, document page, closure | 200 ms |
| Browser storage used | under 100 MB |

For slice 7 to meet them, Truss must replace a Stemma-sized project within 2 s
and answer changes within 0.5 s; its trial load took 35 to 40 s.

## Listener

A separate `http.Server` with its own mux and an allowlist of routes. It shares
no mux with `ddx server`, so its write, dispatch, GraphQL, MCP, and CSRF routes
are unreachable.

Routes: `GET /` and static assets including the service worker and PGlite (no
project data), `POST /session`, `POST /api/sync`, `POST /api/refresh`, and, in
slice 6, `GET /api/projects/{name}/{changes, history, diff}`. No route serves a
document, link, search, or image to the page.

The project list is `--project name=path` flags or a user config file; the UI
cannot open an arbitrary path.

**Fixed address.** Browser storage belongs to the origin, so the listener is
always `http://127.0.0.1:47100` unless `--port` says otherwise. A taken port is
an error, never a silent change. Another port is another, empty copy, and the old
one stays until cleared.

**Sign-in.** The command prints `<origin>/#t=<launch token>`. The page removes the
fragment and sends the token once, as `Authorization: Bearer`, to
`POST /session`, which returns a session token. The page keeps it in memory only
and sends it as the same header on every `/api` request. There is no cookie:
cookies are shared across loopback ports
([RFC 6265 §8.5](https://www.rfc-editor.org/rfc/rfc6265#section-8.5)). Sign-in
guards sync and refresh, **not the local copy**: a reload stops syncing until a
new link (Enter in the terminal prints one) and still shows the copy.

## Safety

The full text of private documents, from every loaded project, sits in the
browser profile.

| Threat | Control |
|---|---|
| Network reach | Bind `127.0.0.1` only; no flag changes the address; no tsnet code path |
| Another site or local service asking the listener | Exact `Host` including the port; `POST` needs `Origin` equal to the listener; no CORS headers; `Cache-Control: no-store` on API answers; the header token |
| Another site reading the copy | Browser same-origin rule: scheme, address, and port |
| Hostile markdown or HTML, now in an origin that holds everything | `sanitizeDocument()` (DOMPurify; scripts, handlers, `style`, `form`, `input`, `iframe`, `object`, `embed`, `link`, `meta`, `base`, SVG removed; links limited to documents, `#`, and `http(s)` with `noopener noreferrer`; remote images replaced by their alt text) plus CSP `default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; worker-src 'self'; manifest-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`, `nosniff`, `no-referrer`. Frontmatter is escaped text |
| Reading outside the roots | Resolve the project and each root with `EvalSymlinks`; do not follow symlinked directories; skip and list a file whose resolved path leaves its root; `.git/` and `.ddx/` documents are never read; images are only png, jpeg, gif, or webp files inside the project that a document references; no library fallback |
| Git argument injection (slice 6) | A revision is resolved with `git rev-parse --verify --end-of-options <input>^{commit}` to a 40-hex id first; `ddx doc diff` pass-through is not used |
| Oversize or malformed files | Over 2 MiB: listed, text not copied; parse errors become issues |
| Executable documents | `ddx.execution` is shown as text and never run |

- **Clearing.** "Clear local copy" deletes the database and the cached app and
  unregisters the service worker, server running or not. The browser's site data
  settings for the address do the same. Neither securely erases the disk.
- **Removed project.** The next sync removes its copy. Until then, or until
  cleared, it stays readable. Starting with a shorter project list removes the
  others' copies.
- **Residual.** Anyone with this browser profile can read the copy without
  signing in, as can browser extensions with access to the address. A different
  program later serving this port is the same origin and can read it if the
  browser visits it. Encrypting with a key from the server would close both and
  end offline reading (Open Choices).

## Stale, Changes, Search

- **Stale**: stamped and matching, stamped and behind, unstamped, computed at
  scan and copied. `ddx doc stale` calls unstamped documents stale (185 of
  Stemma's 190); the browser does not. An upstream in another project is "not
  checked".
- **Changes** (server): the user picks a revision for one project. That revision's
  tree is parsed (its declared roots, else the current ones) and compared by
  document id with the scanned working tree, so uncommitted, deleted, and moved
  documents are included. Other projects are taken as scanned. The page lists the
  unchanged dependents from its copy.
- **History and diff** (server): one document in its own project, resolved commit
  ids only.
- **Search** (page): case-insensitive substring over every copied project; each
  result names its project, document, and heading.

## Slices

Ordered, except that 0, 1, and 2 can run at once. Each ends with its TP-022
tests green. No tracker items yet. Only slice 7 needs Truss.

| Slice | Content | Tests |
|---|---|---|
| 0 | Packaging proof. Nothing that carries PostgreSQL starts before it passes | report |
| 1 | Listener, sign-in, safe rendering (job A) | T-SEC-ROUTES, T-SEC-EDGE, T-SAN |
| 2 | Roots, references, unresolved report (job B) | T-ROOTS, T-SCAN, T-XPROJ, T-CLI |
| 3 | First full copy of one project into PGlite; search and links from it; offline; clear (job C) | T-STORE, T-SYNC, T-COPY, T-SEARCH, T-UI-1, T-UI-2 |
| 4 | All projects: cross-project links, changes after a position, resets, removed projects, several tabs | T-STORE, T-SYNC, T-SET |
| 5 | Requirement definitions and citations, closure; `ddx doc deps` and `dependents` list typed links | T-SCAN, T-COPY |
| 6 | Stale, changes, history, diff | T-GIT, T-COPY |
| 7 | Truss as the store; needs slice 0 and the Truss module (ADR-030) | T-STORE, T-TRUSS-REAL |

### Slice 0: Packaging proof

A throwaway Go program embeds the PostgreSQL 18.6 tree from the `pgserver-pg18`
wheel, unpacks it, runs `initdb`, starts it on a Unix socket, and stops. It needs
no Truss. It is built by the release matrix and answers, in a short report:

1. macOS arm64 and amd64: does the signed and notarized program start the
   unpacked server on a clean machine? (The owner supplies signing credentials.)
2. Linux: does it run on the oldest supported distribution (proposed: Ubuntu
   22.04) and a current one; what happens on musl and on a `noexec` directory?
3. How many compressed bytes does the tree add to a release binary?
4. Which licence notices must ship (PostgreSQL, PGlite, and every bundled
   library)?
5. Does first start work with no network?

A failed check goes to the owner before slice 7.

## Build Jobs

A and B share no file and can start now. C starts when both are merged. Each: Go
tests beside the code, `cd cli && go test ./internal/docbrowser/...
./internal/docgraph/... ./cmd/...` green, `lefthook run pre-commit` passes. None
touches `cli/internal/server/*.go`, GraphQL, the existing frontend routes or
`app.html`, `go.mod`, the HELIX or Stemma repositories, or `.ddx/beads.jsonl`.

### A: Listener, sign-in, safe rendering

Files (new unless said):

- `cli/internal/docbrowser/{server.go,auth.go,web.go}` and `web/dist/.gitkeep`.
- `cli/internal/server/frontend/browser/{index.html,main.ts,vite.config.ts}`:
  plain TypeScript; signs in and renders a sanitized markdown sample.
- `cli/internal/server/frontend/src/lib/browse/{sanitize.ts,sanitize.test.ts}`.
- Edit: `package.json` (a `build:browser` script into
  `cli/internal/docbrowser/web/dist`, gzipping files over 100 KB),
  `cli/Makefile` (`frontend-build` runs it), `.gitignore` as needed.

Behaviour: §Listener and §Safety for `/`, static assets (a `.gz` file is served
with `Content-Encoding: gzip`), and `/session`, at the fixed address. The package
exposes a constructor with a port option, a way to add `/api` handlers that are
reachable only with a session token, the right `Host`, and, for `POST`, the right
`Origin`, and a way to mint launch links. No CLI command and no project data.

Acceptance:

1. `TestSecRoutes`: `PUT /api/documents/x`, `PUT /api/docs/x`,
   `POST /api/exec/run/x`, `POST /api/agent/run`, `/graphql`, `/mcp` are 404.
2. `TestSecEdge`, with a test handler added under `/api`: loopback bind on the
   configured port; a taken port is an error; wrong `Host` or port refused; `POST`
   without the right `Origin` refused; no header token is 401; the launch token
   works once; no response sets a cookie or a CORS header; the CSP of §Safety and
   `nosniff` present.
3. `TestStatic`: no path escapes `web/dist`; a gzipped file has the header.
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
§Reader, §Resolution, scan validation (§Sync), and the confinement row of
§Safety. It returns, per project, name, commit, dirty flag, scan time, documents
(id, key with duplicate suffix, path, title, frontmatter, body, links with
origin, kind, target project, key, and state), referenced images with their
bytes, and issues; and the unresolved list with suggestions.
`ddx doc unresolved --project [name=]path ...` (default: the current project)
prints one line per unresolved reference: document, reference, reason, and any
"did you mean `p:id` (title)?". It exits 0.

Acceptance:

1. `TestReference`, `TestProjectName`: forms and name sources; duplicate or
   invalid names refused.
2. `TestRoots`: `.ddx/graphs` roots, `.helix.yml` flows, both, neither (error), a
   root outside the project; a file outside the roots is never read.
3. `TestScan`: the four link origins; duplicates kept; unresolved wikilink and
   missing id listed; symlinks, `.git/`, `.ddx/`, oversize, and malformed files
   per §Safety; a file changed during the scan causes one rescan, then an error.
4. `TestXProj`: resolved, not loaded, not found, ambiguous, own-project
   qualified, a bare id defined only elsewhere (unresolved, with suggestion).
5. `TestDocUnresolved`: the command's output on the fixture pair.
6. `TestDocDepsExternal`: `ddx doc deps` prints `(external)`; `ddx doc stale`
   does not list the document for that reference.
7. By hand on the pinned checkouts: zero resolved cross-project links, and
   HELIX's eight dangling links listed. Report the output; commit nothing from
   those repositories.

Also must not touch: any file job A lists, `cli/internal/docbrowser/*.go`, the
frontend.

### C: First full copy of one project

Needs A and B. Files (new unless said):

- `cli/internal/docbrowser/graphstore/{store.go,memory.go,store_test.go}`.
- `cli/internal/docbrowser/{records.go,sync.go}`: `scan` result to records;
  `POST /api/sync` and `POST /api/refresh`.
- `cli/cmd/doc_browse.go`; edit `doc.go` only to add it.
- `frontend/src/lib/browse/db/{schema.ts,apply.ts,queries.ts}` and their tests
  (Vitest, PGlite in Node).
- `frontend/browser/{worker.ts,sw.ts,playwright.config.ts}`, a Playwright spec
  `frontend/e2e/doc-browser.spec.ts`; edit `browser/main.ts`, `package.json`
  (exact `@electric-sql/pglite` version) and `bun.lock`.

Behaviour: `ddx doc browse --project name=path` takes exactly one project, scans,
and prints a sign-in link; Enter prints another. The page copies it (§Sync; this
job answers any position other than the current one with a full copy), then lists
documents, opens one with frontmatter, images, links both ways, and issues, and
searches, all from PGlite. A link to another project reads "project `x` is not
loaded". §Local Copy (offline, freshness) and clearing (§Safety) apply.

Acceptance:

1. `TestStore`: the contract cases of §Sync that apply to a full copy.
2. `TestSync`: sync and refresh need the token; a reset equals the scan; a
   current position returns no records; a failed rescan keeps the old records.
3. `apply.test.ts`, `queries.test.ts`: apply replaces a project atomically and a
   failing apply leaves the old copy; links both ways and search equal an
   independent text scan of the fixture.
4. `doc-browser.spec.ts`: first copy; a hostile document is inert; no request is
   made while opening documents and searching; with the server stopped, a reload
   still reads and searches and says offline; "Clear local copy" leaves no
   database, cache, or service worker.
5. Report first-copy, reopen, refresh, and search times in Chromium on HELIX and
   on Stemma against §Size and Speed.

Also must not touch: `docbrowser/scan`, `docgraph`, `server.go` and `auth.go`
except to fix a defect, the sanitizer's rules.

## Trial

A data model was tried through Truss 0.0.58's Python host on the pinned corpora.
It accepted all nodes and edges, including edges across projects, and refused
every neighbour read. Loading Stemma took 35 to 40 seconds. The Truss team has
both. The design no longer needs neighbour reads; slice 7 needs the change feed
and the times in §Size and Speed. The Go module, embedding, and packaging are
untested.

Expected counts for any rerun: Stemma 300 nodes, 1,603 edges; `stemma.prd` has
79 direct and 183 transitive dependents; `SD-009` has an upstream closure of 45;
`FR-61` is cited by 21 documents; HELIX has 117 nodes, 147 edges, 8 missing
dependencies, and `helix.prd` has 33 direct and 42 transitive dependents.

## Risks

| Risk | Mitigation |
|---|---|
| Truss change feed or browser client does not arrive, needs cgo, or misses the times | ddx's own sync behind the same interface; slice 7 waits |
| The embedded server fails signing, compatibility, size, or licences | Slice 0, before anything depends on it |
| PGlite on IndexedDB is much slower than measured in Node | Job C reports browser times |
| The browser evicts the copy | Ask for persistent storage and show the answer; copy again |
| Private text left in the browser | §Safety: clear, removal on sync, stated residual |
| Real documents have no cross-project references | Fixture pair; unresolved report; candidate list for the owner |

## Traceability

FR-19 to FR-23 map to slices in Requirements Mapping. Tests are in TP-022. The
decision record is ADR-030.

## Open Choices for the Owner

1. **Candidate references.** Approve any of the five in §Candidate references.
2. **Unencrypted copy.** Recommended: accept the residual in §Safety, which
   offline reading requires.
3. **cgo.** Recommended: require a build without cgo from Truss (ADR-030); if it
   cannot, ship the browser in a separate build.
4. **Size.** PGlite adds about 5.4 MB. If slice 0 finds the server tree over
   20 MB compressed, choose between paying it and a digest-checked download on
   first use.
