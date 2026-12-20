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
- `cli/cmd/doc_browse.go`: `ddx doc browse [--workspace name]
  [--project name=path ...] [--port n]`.
  It overrides the `doc` command's pre-run so it registers with no `ddx server`.
- `cli/internal/docbrowser/web/browser/` holds the standalone Vite app.
  `web/embed.go` embeds the bundle for `ddx doc browse`.
- `cli/internal/docbrowser/web/src/browse/` holds the sanitizer, PGlite
  schema, apply code, and queries.

**One graph model, one set of queries.** The model is §Domain Model: Go declares
the record types in `graphstore`, and the page's schema holds the same records.
Questions (lists, links both ways, closure, citations, search, issues) are SQL in
`src/browse/db/queries.ts` and nowhere else. Go keeps no graph queries: it holds scan
results and the records to sync. Its one graph walk is during a scan, to resolve
a requirement citation through a document's upstream. `ddx doc` keeps using
`docgraph`.

## Reader

**Document roots.** A project's roots are those its configuration declares: the
`roots` of `.ddx/graphs/*.yml` (`docgraph.LoadGraphConfigs`) and the `root` of
each flow in `.helix.yml` (`flows`, or the legacy `methodologies`), together.
Only files under them are read; there is no whole-repository fallback. A project
that declares none refuses to load and names both files. An unreadable or
out-of-project root is an issue and is skipped. If no declared root can be
read, that project fails. A readable empty root is valid. Unreadable documents
or folders and broken local image references become issues while the scan keeps
the other documents. The project displays the path and reason for any issue
that has no document row in the copy. A file with a NUL byte or an id with a NUL
or more than 512 UTF-8 bytes is omitted with an issue. A reference containing a
NUL is omitted with an issue on its document. Documents over 32 MiB are listed as issues without reading
their contents. HELIX and Stemma each declare one (`docs/helix/`, `docs/stemma/`).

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
  `ddx.links[].id`, and `inputs` selectors (`node:helix:FEAT-006`). No id in the corpora contains `:`. Body links,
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
| Project loaded, id defined in several files | `ambiguous`: an issue listing all paths, no link |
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

One model, in Truss's record form, in the store and in the page. A node is a
type and a key; a link is a type, a key, and two nodes. A key is a JSON
array, `["project","id"]`, the same from one refresh to the next, never holding a
snapshot or generation.

| Node type | Key id | Fields |
|---|---|---|
| `document` | `<ddx.id>` | `path`, `title`, `stale` (slice 6) |
| `requirement` | `<ddx.id>#<FR-n>` | `label` |

A link's two ends are always in the set, and unique: a reference to a document
that is missing, not loaded, or defined more than once makes no link and no
node. It is an issue only.

| Link type | From → To | Fields |
|---|---|---|
| `depends_on` | document → document, in any loaded project | `origin`, `kind` |
| `defines` | document → requirement | none |
| `cites` | document → requirement | `lines` (up to three short excerpts) |

A link's key is its source's project and a hash of source, type, target, origin,
and kind. In Truss all three are association edges, and the page follows them in
its own copy.

**ddx-only data** is not in the graph: per project name, commit, dirty flag, and
scan time; per document frontmatter and body; issues, unresolved references
included (the reason and any suggestion in the message); referenced images. One node or link is at most 1 MiB, so text never goes in one.

Rules:

- **Document ids.** For a duplicate `ddx.id`, the first path in sorted order
  keeps it and the others get `~<8 hex of sha1(path)>`; each is an issue with
  both paths. A reference to a duplicated id is such an issue, not a link.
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
| HELIX | 66 | 45 | 92* | 45 | 10 | 111 | 147* | 32 |
| Stemma | 190 | 110 | 660 | 110 | 833 | 300 | 1,603 | 0 |

\* Includes the links to six missing targets, which are now issues, not links.
Job B's run on the checkout gives the count to subtract.

## Sync

A refresh is manual (a button, `POST /api/refresh`); there is no watcher. One
runs at a time.

- **Refresh.** It scans every project in the user's list (the scan checks itself,
  job B). A failed project retains its last good scan and timestamp if this run
  has one. Each failed project is named with its reason in the sync answer,
  including after a restart when the run has no copy of that project. Healthy
  projects advance. References resolve against the combined server-side set. Under
  one write lock, it calls `Replace` with that set and swaps in the ddx-only
  data. If every project fails or the store rejects the replacement, the
  previous generation stays available and refresh returns an error.
- **Generation.** ddx's own number, raised by every published refresh and by a
  switch to another store, so it moves
  when text, issues, or the project list change even if the graph's position does
  not.
- **Position.** `<run id>.<generation>.<store position>`, opaque to the page. A
  position of the current run and generation is current.
- **Request.** `POST /api/sync`, `{"format":1,"position":""}`. A current position
  is answered `{"position":"..."}` alone. Otherwise:

```json
{"position": "9f3a.2.c41", "source": "ddx", "reset": true,
 "nodes": [
  {"type": "document", "key": ["a","a.prd"], "fields": {"path": "docs/prd.md", "title": "PRD"}},
  {"type": "document", "key": ["a","FEAT-1"], "fields": {"path": "docs/feat.md", "title": "Login"}}],
 "links": [
  {"type": "depends_on", "key": ["a","5c1e09ab"],
   "source": {"type": "document", "key": ["a","FEAT-1"]},
   "target": {"type": "document", "key": ["a","a.prd"]},
   "fields": {"origin": "depends_on", "kind": ""}}],
 "projects": [{"name": "a", "revision": "1f0c2d9", "dirty": false, "scanned_at": "2026-12-12T06:00:00Z"}],
 "failed_projects": [{"name": "b", "reason": "no readable document root: \"docs\": document root does not exist"}],
 "content": [{"key": ["a","FEAT-1"], "frontmatter": "ddx:\n  id: FEAT-1\n", "body": "# Login\n"}],
 "issues": [{"project": "a", "path": "docs/feat.md", "kind": "unresolved", "message": "c:X: project \"c\" is not loaded"}],
 "assets": [{"project": "a", "path": "docs/img/p.png", "data": "iVBORw0KGgo=", "documents": ["docs/feat.md"]}]}
```

  All these arrays are present, empty or not. Slice 4 adds
  `"deletes": [{"type","key"}]` to answers with `reset` false.
- **Errors** carry `{"error": code}`. For example another `format`, higher or
  lower, is 409 `{"error":"format","format":2}`; 503 is `not_ready`.
  `POST /api/refresh` answers 204, 409 `busy`, or 500 `scan` with a `message`.
  401 and 403 are the listener's (job A). A failed refresh stays visible when
  polling confirms only the same generation. A new published copy or successful
  refresh clears the failure.
- **Lock.** A sync holds one read lock across the generation check, every store
  read and retry, and the copy of the ddx-only data. It answers 503 until this
  run has published its first generation, whatever the store already holds.
- **Apply.** The page parses the whole body, then applies it in one PGlite
  transaction. On `reset`, a project sent in `projects` gets the server's
  complete records and a project named only in `failed_projects` keeps its
  last good copy. A project in neither list is removed. The page displays the
  failure reason whether or not it has a copy. Every answer is a full copy;
  no delta travels on the wire. Write `sync` in the same
  transaction. A position-only answer writes only `sync.synced_at`. A broken
  body or failed statement leaves the old copy. Each view reads in one transaction.
- **When.** After sign-in, after Refresh, and every 30 s while the page is
  visible.

```go
package graphstore

type Ref struct { Type string; Key [2]string }   // {project, id}
type Node struct { Ref; Fields json.RawMessage }
type Link struct { Ref; Source, Target Ref; Fields json.RawMessage }
type Project struct { Name string; Nodes []Node; Links []Link }   // links that start in it
type Position string

var ErrNotReady = errors.New("no generation yet")
var ErrStartOver = errors.New("ask again with no position")

type Store interface {
    // Replace publishes the complete project set atomatically. Projects
    // omitted from the set are removed, all link ends must exist in the set,
    // and a project without documents contributes catalog metadata only. An
    // empty set empties the library.
    Replace(ctx context.Context, projects []Project) error
    // CopyChanges emits native Weft copy items, one line per record change,
    // in the canonical wire format pinned by the store contract tests.
    // "" asks for everything, a current position for nothing. A position
    // from before a restart, or an invalidated one, is ErrStartOver; another
    // old one may give changes or ErrStartOver. The position returned is good
    // only if err is nil; otherwise discard what each got.
    CopyChanges(ctx context.Context, after Position, each func(json.RawMessage) error) (Position, error)
}

type ManagedStore interface {
    Store
    Close() error
}
```

In slice 3 the endpoint passes the store part of a position only if the run and
generation are current. An older or foreign position goes directly to a full
read with `""`. Passing older same-run positions to the store starts in slice
4, when the browser can apply changes. The endpoint collects a whole answer
before it writes any of it. On `ErrStartOver` it discards, asks with `""`, and
sets `reset` (also set when it asked with `""`). `ErrNotReady` is 503: the page
keeps its copy, never an empty graph, and asks again.

**One store: Truss** (CONTRACT-016). The server adapter implements `Store`
with the Truss 0.2.0 graph host and its private PostgreSQL; there is no second
store and no build tag switch. The adapter answers `ErrNotReady` until the first
successful `Replace`, and publishes an emptied fresh library via a single no-op
`ApplyBatch` delete of an absent key (which creates no tombstone while moving
the feed boundary to ready).

- `Replace`: pre-validates project, node, and link invariants (including UTF-8,
  no NUL, link-key length bounds 1..2688 bytes, and 1 MiB rendered copy-item
  limit) before opening any write transaction, and preserves the prior complete
  view across late failures, HTTP timeouts, source reversion, and interrupted
  restarts using two real Truss 0.2.0 `local.Store` slots (`slot-a`, `slot-b`)
  selected by an fsynced, atomically renamed `active` pointer file under the
  workspace store directory:
  - **Cold start** populates `slot-a` directly with a single PostgreSQL process
    and writes `active` only after every batch succeeds; a failure after any
    batch commits closes and removes the partial slot so reopening stays
    unready.
  - **Single-batch warm fast path** tries one atomic `Graph.ApplyBatch` on the
    active slot (up to `singleBatchMaxOps = 256` / 2 MiB when using default
    batch settings, with no-op zero-diff refreshes advancing only the
    generation), keeping the same slot and Truss epoch without starting a second
    PostgreSQL process.
  - **Multi-batch warm refresh** (or fallback after a multi-op `too_large` or
    `work_limit` refusal) releases diff/batch buffers and stages the complete
    desired set (including retained failed scopes minus dangling links whose
    endpoints left the combined set) in the inactive slot via `PrepareReplace`
    outside reader locks, using four sequential `Graph.ApplyBatch` phases (put
    nodes, put links, delete links, delete nodes) in short `local.Store.Write`
    transactions. On `Commit`, it updates `active` atomically and fsyncs the
    store directory, re-reading `active` to verify it matches the target slot.
    Whenever any forward rename, directory sync, rollback rename/remove, or
    rollback confirmation sync/read fails, `writeActiveSlot` returns
    `activeSwitchUncertain`, `Commit` sets `pointerUncertain`, `Discard` keeps
    the staging slot untouched, and later refreshes fail closed in
    `reconcileUncertainPointer` (without deleting or mutating either slot)
    until the on-disk pointer is durably synced, restored if needed, and
    re-read to match `activeSlot`. On `OpenTruss`, a directory sync failure
    when `active` is set skips abandoned-slot cleanup and marks
    `pointerUncertain`; when `active` is absent, it returns an error without
    touching either slot. Superseded slots are deleted only via
    `removeSlotIfInactive` after `Close` succeeds, outside `Sync.mu`.
  - **Cross-process ownership & abandoned-slot cleanup:** `OpenTruss` holds an
    advisory flock (`slots.lock`, opened with `O_NOFOLLOW`, verified regular
    file and `os.SameFile`) from before reading `active` and cleaning up
    abandoned slots until `Close` finishes closing PostgreSQL, so overlapping
    restarts (including after `Server.Serve`'s 5-second HTTP shutdown grace
    window) wait or time out without deleting live slots. `cleanupAbandonedSlot`
    preserves a slot whenever `local.Open` returns an error (including open or
    lifecycle timeouts) or `Close` fails.
  `Graph.ApplyBatch` enforces 2 MiB / 2,048 operations per batch; `ddx` starts
  multi-batch streaming at 512 KiB / 128 operations per batch (tuned for Truss
  0.2.0's PL/pgSQL `jsonb[]` batch loop) and adaptively halves batches on
  `too_large` or `work_limit` refusals. Libraries over 16 MiB open without a
  whole-library Replace ceiling.
- `cmd/doc_browse.go` sets `debug.SetMemoryLimit(768 << 20)` when `GOMEMLIMIT`
  is unset so Go heap growth stays bounded alongside the private PostgreSQL
  subprocess during large cold starts. `Sync.Refresh` has no timeout for CLI
  startup; HTTP `POST /api/refresh` scales its scan and write budget with
  corpus size (`max(45s, items * 25ms)`) via `PrepareOptions.WriteBudget` and
  `PreparedReplace.ItemCount()` — dynamically expanding as `readLiveDiff` and
  `readRetainedProjects` stream restart-retained scopes so retained projects
  never force a full rebuild through the 45-second floor — while honoring
  shorter request deadlines, keeping lock waits and commit bounded to 45
  seconds, and serving `POST /api/sync` readers from the active slot
  throughout multi-batch staging via a writer-preferring `rwLock`.
  `Server.Serve` cancels request base contexts before calling `http.Server.Close`
  if the 5-second shutdown grace period expires so `Sync.Close` does not hang
  behind an in-flight refresh.
- **Keys.** A node's `["project","id"]` is two `String` values. A link's single
  key value is the `String` `project/hash` for changed and deleted links alike.
  The catalog carries the graph record fields as a JSON string on each node or
  link. Document bodies, frontmatter, images, and diagnostics stay in ddx's
  server memory and travel in the existing full sync response.
- `Changes`: `Graph.Changes` in a `local.Store.Read`; a `StartOverError` is
  `ErrStartOver`. Each server start gives new positions, so the page takes one
  full copy. The endpoint's fence also covers a server joined while running.
- ddx commits a matching catalog bundle. An updated installation creates a
  new server-side store within the same workspace and publishes a full copy on
  the next sync. The workspace keeps its port.
- **One ddx per workspace.** A workspace records its port after the first successful
  listen. A second run stops at the taken port before it opens the store.
- If a store operation fails, the endpoint reports one error and the page keeps
  its last copy; the terminal displays the detailed reason. There is no second
  store to switch to.
- The store is in the workspace directory (§Listener). Every build exposes
  `--workspace`, and the server publishes one sync format. The ordinary page
  applies the native items into its PGlite copy; a Weft build swaps the copy
  engine, not the wire.

The Truss module is an ordinary pinned dependency; every build links it and
starts its private server at runtime. The checked-in `truss.catalog` is generated
from `truss.umf.json` with the matching Truss `scripts/build-go-catalog.py`
and document revision `r1`.

### Weft browser copy

An opt-in build from `cli/internal/docbrowser/web` sets `DDX_WEFT_WEB_DIR` to a directory containing
`weft_wasm.js` and `weft_wasm_bg.wasm` from Weft's copy-only browser build at
`b27a5f01` or a compatible release. These files are staged into the generated
bundle. The ordinary build needs neither file: its page applies the same
native items into its own node and link tables in one transaction after the
download completes.

A Weft page requests sync format 2. A full answer starts with the project,
content, asset, and issue records in one NDJSON message. The following lines
are native `copy.apply` items from Truss. Memory emits the same item form.
The server finishes with the position and item count after the store read
commits. An unchanged answer consists only of that final line with a zero count.
Sync still sends full generations and unchanged replies.

The page owns a single PGlite worker for the life of the tab. It applies graph
items in batches of at most 256 KiB, with a larger item sent to Weft alone.
The worker receives the whole answer before opening a write transaction, so
local reads continue while waiting for ddx. It verifies that the copy position
is unchanged and checks the final position, item count, and response end
before committing the graph and local records in the same transaction.
Server sync work and HTTP refresh lock/commit waits are bounded to 45 seconds;
HTTP `POST /api/refresh` scales its scan and staging write budget to
`max(45s, items * 25ms)` and the page does not apply the 60-second request
timeout to `/api/refresh` (while keeping 60 seconds for `/api/sync`) and
displays timeouts with a retry message. A cut-off
response rolls back the transaction. On a full copy the worker carries forward
nodes and links belonging to failed projects whose snapshots were omitted,
keeping links only if both endpoints still exist.

The library reads all `copy.list` pages in one transaction and orders titles
in the page. Document graph details come from `copy.node` and
`copy.neighborhood`. Body search uses ddx's local content records, with title
and path derived from the graph records in the same transaction. Each tab
opens an empty format-2 database for Weft.

## Local Copy

On 2026-12-12 the owner accepted an unencrypted document copy in the browser
profile. Before downloading, the page tells the reader that anyone who can
use that profile can read the copy. Sign-in still gates downloads and refresh.
An existing copy opens and can be searched with ddx stopped, including in a
new tab or after closing the browser.

`openDocumentDatabase()` in `src/browse/db/schema.ts` opens a new PGlite
instance or restores the last complete archive. The worker saves that archive
as one IndexedDB record in `ddx-docs`. It replaces the record only after SQL
commits and a complete archive is available. If storage refuses the write,
the record remains intact and the worker restores the previous copy. With no saved
copy yet, documents stay in memory for the visit and the page says they are not saved.

- **What it holds.** For every loaded project: all documents with frontmatter and
  body, requirements, links, issues, referenced images, and freshness. It is
  derived, never edited, and can always be copied again.
- **Schema.** In the ordinary PGlite copy:

```sql
node(type text, key jsonb, fields jsonb, primary key (type, key))
link(type text, key jsonb, source_type text, source_key jsonb,
     target_type text, target_key jsonb, fields jsonb, primary key (type, key))
  -- indexed on (source_type, source_key) and (target_type, target_key)
sync(format integer, position text, source text, synced_at timestamptz)  -- one row
project(name text primary key, revision text, dirty boolean, scanned_at timestamptz)
content(key jsonb primary key, frontmatter text, body text)  -- a document's node key
issue(project text, path text, kind text, message text)
asset(project text, path text, data bytea, documents jsonb, primary key (project, path))
```

- **Tabs.** Each tab owns one PGlite worker. Browser lock `ddx-copy`
  serializes publication and clear across tabs. Each tab can read the last
  valid generation while another tab waits for ddx. Successful updates and
  clear are announced to the other tabs for this origin.
- **Versions.** The archive records the copy format. A fresh page discards
  an incompatible archive and loads a full copy after sign-in. It never
  opens the incompatible archive as the current format.
- **Offline.** A service worker caches one complete build of the app and
  its static assets. It leaves the current build cached if installing a new
  build fails. API and sign-in requests pass through to ddx.
- **Freshness.** The header shows, per project, commit, dirty flag, and scan
  time, `sync.source` (`ddx`; slice 7: `truss <version>` or `ddx (truss
  unavailable: <reason>)`), and one of:
  - `not signed in, updates paused`: the page has no session (none yet, or a
    401). It says nothing about whether `ddx` runs, and makes no request.
  - `offline`: a request the page made got no answer. The page shows the age of the saved copy.
  - `synced <time>`, `ddx not ready` (503), `ddx updated: close all its tabs and
    open a new link` (409 `format`), or `no copy yet`.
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
| First copy, from confirming it to searchable, including first database start | 10 s |
| Refresh, button to page (copies the whole set) | 3 s |
| Reopen an existing copy, server running or not | 2 s |
| Search, document page, closure | 200 ms |
| Browser storage used | under 100 MB |

For slice 7 to meet them, Truss must replace both projects within 2 s and answer
changes within 0.5 s. With a difference-only replace, 2 s is plausible for a
refresh with few changes; for a first full load it is a target, not shown.
Weft's first call took 3.4 s with an empty compile cache. The server adds about
5 MB compressed to the binary, and Weft 0.32 MB.

**Scale measurements (Truss 0.2.0 `Graph.ApplyBatch`, 2026-12-20).** Measured
with `DDX_TRUSS_SCALE=1 go test ./internal/docbrowser -run TestTrussScaleFirstStart`
on Linux amd64 (12 cores, shared host with unrelated builds; load average noted
per run) using the built `ddx doc browse` binary on four invented projects
(~1,850 bytes per markdown file, 10% outgoing links alternating intra-/cross-scope,
768 MiB default `GOMEMLIMIT`, `defaultBatchOps=128`, `singleBatchMaxOps=256`,
100 ms `smaps_rollup` simultaneous process-tree PSS sampling over Go + all
private PostgreSQL subprocesses matching the workspace state dir, rescanning
`/proc` every 1 s). After cold start (`slot-a` active), the test edits 300
documents (`> singleBatchMaxOps`) and runs a real HTTP `POST /api/refresh` to
measure the multi-batch warm swap to `slot-b` while probing `POST /api/refresh`
concurrently (`409 busy` in 1 ms):

| Corpus | Markdown | Payload / Wire | Store Disk | First Start | Warm Multi-Batch Refresh | Reopen | Full `Changes` | Cold Peak PSS (Go + PG) | Warm Peak PSS (Go + PG) | Warm Peak RSS | Load Avg (end) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| 25,000 docs, 2,500 links (~90 B titles, dual-slot) | 46.4 MB | 2.8 MB / 9.3 MB | 251.9 MB | 1m46s | 2m10s | 0.21 s | 3.6 s | 397.5 MB (343.0 + 54.5, 9 procs) | 822.6 MB (710.2 + 112.4, 15 procs) | 920.8 MB | 4.69 |
| 100,000 docs, 10,000 links (~90 B titles, dual-slot) | 185.4 MB | 11.3 MB / 37.1 MB | 669.9 MB | 8m23s | 9m23s | 0.20 s | 12.3 s | 875.5 MB (796.2 + 79.3, 9 procs) | 1,178.8 MB (1,066.0 + 112.8, 15 procs) | 1,281.2 MB | 3.24 |

Prior cold-only baselines on the same invented corpus shapes measured 414.5 MB
(25k dual-slot, 3m14s), 464.3 MB (25k pre-dual-slot with 19.8 MB payloads,
6m17s), and 874.2 MB (100k dual-slot, 19m38s, load 16.92). Both cold starts and
both warm multi-batch HTTP refreshes stay under the unchanged 1,200 MB
simultaneous peak PSS cap. The 100k warm dual-slot refresh peaks at 1,178.8 MB (a **21.2 MB margin** below the 1,200 MB cap, measured with
no concurrent full `/api/sync`) because the prior `lastScan`/local records,
incoming scan/local records, and both PostgreSQL slot processes coexist during
staging; the 100,000-document library publishes 37.1 MB of serialized Truss
wire JSON (over 2× the former 16 MiB `Replace` ceiling) well inside the 45m50s
scaled HTTP write budget. Throughput on Truss 0.2.0's current
`graph_apply_batch` SQL is bounded by per-batch PL/pgSQL `jsonb[]` loop costs
(micro-benchmark on 1,000 nodes + 2,000 links at host load 23–35: 64 ops/batch
took 210.6 s, 128 took 101.3 s, 200 took 117.1 s, 350 took 215.5 s, and 500
timed out past 255 s); the browser-side full copy at 25k–100k documents remains
separate future work.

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

**Workspace** (slice 4). Its id is its name, `--workspace <name>`, `default` if
none, with the characters of a project name; it does not depend on the project
list. `$XDG_STATE_HOME/ddx/doc-browser/<name>/` keeps its port and Truss's store
(`truss/`), outside every checkout.

**Fixed address.** Browser storage belongs to the origin, so the listener is
always `http://127.0.0.1:47100` unless `--port` says otherwise. A taken port is
an error, never a silent change. From slice 4 a port belongs to its workspace,
running or not: it is saved on the first run (exclusive create) and 47100 is
`default`'s. A workspace other than `default` needs `--port` then. Another
workspace's port is refused. A different `--port` for a workspace with a saved
one is refused: "the stored browser copy is tied to <address>". There is no
migration.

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
| Hostile markdown or HTML, now in an origin that holds everything | `sanitizeDocument()` (DOMPurify; scripts, handlers, `style`, `form`, `input`, `iframe`, `object`, `embed`, `link`, `meta`, `base`, SVG removed; links limited to documents, `#`, and `http(s)` with `noopener noreferrer`; remote images replaced by their alt text) plus CSP `default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; worker-src 'self'; manifest-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' blob:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'`, `nosniff`, `Referrer-Policy: same-origin` (`no-referrer` would send `Origin: null` on the page's own `POST`s). Frontmatter is escaped text |
| Reading outside the roots | Resolve the project and each root with `EvalSymlinks`; do not follow symlinked directories; skip and list a file whose resolved path leaves its root; `.git/` and `.ddx/` documents are never read; images are only png, jpeg, gif, or webp files inside the project that a document references; no library fallback |
| Git argument injection (slice 6) | A revision is resolved with `git rev-parse --verify --end-of-options <input>^{commit}` to a 40-hex id first; `ddx doc diff` pass-through is not used |
| Oversize or malformed files | Over 2 MiB: listed, text not copied; parse errors become issues |
| Executable documents | `ddx.execution` is shown as text and never run |

- **Before the first copy** the page says that it will store the full text of
  these projects in this browser, readable without signing in, also by a later
  program using this port, and asks.
- **Clearing.** "Clear the copy" aborts a sync in flight, forgets the token,
  closes the copy workers in all open tabs, deletes the database and cached app, and unregisters the
  service worker, server running or not. Nothing is copied again until a new link
  is opened and confirmed. It clears this origin only: a copy made on another
  port is cleared in the browser's site data settings. No method erases the disk
  securely.
- **Known limits.** Clearing the archive can finish before clearing the app
  cache when a service-worker install is waiting on a suspended ddx. A frozen
  PostgreSQL can make Refresh time out after 45 seconds without a Memory
  fallback. Shutdown took more than 30 seconds in the review reproduction.
  The next start can open the store again. While the offline
  cache is active, navigation to `/` can still show DDx if another program
  starts on the same port. Clearing the app cache removes that interception.
- **Removed project.** The next sync removes its copy; until then, or until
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
  documents are included. Other projects are taken as scanned. The page sends its
  position; if it is not current the answer is 409 and the page syncs first, so
  changed ids and the unchanged dependents it lists come from one generation.
- **History and diff** (server): one document in its own project, resolved commit
  ids only.
- **Search** (page): case-insensitive substring over every copied project; each
  result names its project, document, and heading. Search terms stay in tab
  memory. History entries use an opaque search id and the field disables
  autofill. Known limit in Chromium: main-thread search paused the page for
  1.2 seconds with 2,000 8 KB documents and 3.7 seconds with ten 1.9 MB
  documents made of headings. HELIX and Stemma were below those sizes.

## Slices

Ordered, except that 0, 1, and 2 can run at once. Each ends with its TP-022
tests green. No tracker items yet. Only slice 7 needs Truss.

| Slice | Content | Tests |
|---|---|---|
| 0 | Packaging proof | report |
| 1 | Listener, sign-in, safe rendering (job A) | T-SEC-ROUTES, T-SEC-EDGE, T-SAN |
| 2 | Roots, references, unresolved report (job B) | T-ROOTS, T-SCAN, T-XPROJ, T-CLI |
| 3 | First full copy of one project into PGlite; search and links from it; offline; clear (job C) | T-STORE, T-SYNC, T-COPY, T-SEARCH, T-UI-1, T-UI-2 |
| 4 | All projects: cross-project links, removed projects, changes after a position, several tabs, workspaces | T-STORE, T-SYNC, T-SET |
| 5 | Requirement definitions and citations, closure; `ddx doc deps` and `dependents` list typed links | T-SCAN, T-COPY |
| 6 | Stale, changes, history, diff | T-GIT, T-COPY |
| 7 | Truss as the store; needs slice 0 and the Truss module (ADR-030) | T-STORE, T-TRUSS-REAL |

### Slice 0: Packaging proof

A throwaway Go program with the `DocumentDrivenDX/pgserver` Go module (macOS
arm64 4.3 MB, Linux arm64 4.9 MB, amd64 5.0 MB; PostgreSQL License notice
shipped), built by the release matrix. No C toolchain. It reports:

1. macOS arm64: does the signed, notarized program start the server on a clean
   machine? (The owner supplies signing credentials.)
2. Linux amd64 and arm64: does it start on Ubuntu 22.04 and a current
   distribution, and end as "unavailable" on musl and a `noexec` directory?
3. After `SIGKILL`, does the next start pick up the running server, and the last
   close stop it?

A failed check goes to the owner before slice 7.

## Build Jobs

A and B share no file and can start now. C starts when both are merged. Each: Go
tests beside the code, `cd cli && go test ./internal/docbrowser/...
./internal/docgraph/... ./cmd/...` green, `lefthook run pre-commit` passes.
Before committing, `git status` must show every new file (the root `.gitignore`
ignores `lib/`, `dist/`, and `*.gz`). None touches GraphQL, the existing frontend
routes or `app.html`, `.github/`, `go.mod`, the HELIX or Stemma repositories, or
`.ddx/beads.jsonl`.

### A: Listener, sign-in, safe rendering

Frontend paths below are relative to `cli/internal/docbrowser/web/`.

- `embed.go` embeds `all:build`. `browser_bundle.go` exposes the app as an `fs.FS`.
  The tracked `build/.gitkeep` lets a clean checkout compile.
- `cli/internal/docbrowser/{server.go,auth.go,static.go,server_test.go}`. It does
  not import `internal/server`; the app arrives as an `fs.FS`.

  ```go
  const DefaultPort = 47100
  type Options struct { Port int; App fs.FS }        // Port 0: any free port (tests)
  func Listen(o Options) (*Server, error)            // 127.0.0.1; a taken port is an error
  func (s *Server) HandleAPI(pattern string, h http.Handler) // e.g. "POST /api/sync"; only under /api/
  func (s *Server) LaunchURL() string                // a new one-use token each call
  func (s *Server) Handler() http.Handler
  func (s *Server) Serve(ctx context.Context) error
  ```
- `browser/vite.config.ts` (no SvelteKit plugin; `root` is `browser/`, `base` `/`,
  `build.outDir` `../build/browser`, `emptyOutDir` true,
  `build.modulePreload.polyfill` false), `browser/index.html`, and
  `browser/main.ts`: plain TypeScript that signs in and renders a fixed markdown
  sample with `renderDocument`.
- `browser/build.mjs`: runs that Vite build; replaces every `.js`, `.css`,
  `.wasm`, or `.data` file over 100 KB with `<name>.gz`; fails if
  `build/browser/index.html` is missing.
- `src/browse/sanitize.ts`, `markdown.ts`, `markdown.worker.ts`, and `sanitize.test.ts`.
- `package.json` builds the browser with `bun run browser/build.mjs`. The
  browser locks its own dependencies, including `dompurify`, `jsdom`, and
  `marked`.
- `cli/Makefile` builds and verifies both bundles until the legacy server is
  removed. The browser check uses `$(DOCBROWSER_WEB_VERIFY_DIR)` and accepts
  referenced assets with or without gzip compression. Release verifies
  both bundles before `go build`.
- `release_workflow_test.go` guards the release artifact, including both
  bundle directories and rejection of incomplete bundles.

Listener behaviour:

- Every request: exact `Host` `127.0.0.1:<port>` else 403. Every response: the
  CSP of §Safety, `nosniff`, `Referrer-Policy: same-origin`. Unknown route: 404.
- `POST /session` and `POST /api/*`: `Origin` `http://127.0.0.1:<port>` else 403.
- `POST /session` with `Authorization: Bearer <launch token>` returns
  `{"token":"..."}` once; `/api/*` needs that token the same way, else 401. Tokens
  are 32 random bytes, compared in constant time. `Cache-Control: no-store`.
- Static, `GET` and `HEAD`: `/` is `index.html`; the name must pass
  `fs.ValidPath`; a name ending `.gz` is 404; serve `name`, else `name.gz` with
  `Content-Encoding: gzip` (whatever `Accept-Encoding` says), else 404.
  `Content-Type` comes from the name without `.gz`, from a fixed table: `.html`
  `text/html; charset=utf-8`, `.js` `text/javascript`, `.css` `text/css`, `.wasm`
  `application/wasm`, `.json` `application/json`, `.woff2` `font/woff2`, anything
  else `application/octet-stream`. `Cache-Control: no-cache`. If `App` has no
  `index.html`, `/` is 503 "browser app not built".

Rendering:

```ts
export type Resolve = {
  document(relPath: string): string | null; // in-app route
  image(relPath: string): string | null;    // blob: URL made from copied bytes
};
export function renderDocument(window: Window, markdown: string, resolve: Resolve): Promise<DocumentFragment>;
```

`marked` runs in a disposable worker so a slow parse cannot block the page. A
parse that fails or exceeds two seconds displays the original Markdown as
plain text. If sanitizing yields no fragment, the same fallback preserves the
document text. The worker also checks the parsed HTML before sending it to
DOMPurify, with limits of 1,048,576 UTF-16 code units, 32,000 nodes, and a depth of
64. When rendering falls back, the page displays a short note with the text.
DOMPurify (created from `window`) uses `RETURN_DOM_FRAGMENT`,
`ALLOWED_TAGS` `h1 h2 h3 h4 h5 h6 p a ul ol li blockquote pre code em strong
del hr br table thead tbody tr th td img sup sub`, `ALLOWED_ATTR` `href src alt title`, no
`data-` or ARIA attributes. Then one pass over the returned fragment, which is the
last word on URLs. A URL is *relative* if, trimmed, it has no control character
or backslash, no `scheme:`, and does not start with `/` or `#`.

- `a`: `http:` or `https:` stays, with `target="_blank"` and
  `rel="noopener noreferrer"`; a relative path ending `.md` (fragment ignored)
  takes `resolve.document`'s value; every other `href` is removed.
- `img`: a relative `src` takes `resolve.image`'s value; if that is null, or the
  `src` is anything else, the image becomes a text node with its `alt`. A URL the
  document wrote is never requested.

Callers insert the fragment with `replaceChildren`. Frontmatter, titles, and
search snippets are set with `textContent` (highlights with
`createElement('mark')`). Nothing under `browser/` or `src/browse/` uses
`innerHTML` or `insertAdjacentHTML`.

Acceptance:

1. `TestSecRoutes`: `PUT /api/documents/x`, `PUT /api/docs/x`,
   `POST /api/exec/run/x`, `POST /api/agent/run`, `/graphql`, `/mcp` are 404 (with
   a good `Host`, `Origin`, and token).
2. `TestSecEdge`, with a test handler on `/api`: the rules above; a taken port
   fails; the launch token works once; no response sets a cookie or CORS header.
3. `TestStatic`, on an `fstest.MapFS`: traversal and `*.gz` are 404; a `.wasm.gz`
   is served at `.wasm` with both headers; no app gives 503.
4. `sanitize.test.ts` (Node, window from `jsdom`): the T-SAN payloads, including
   same-origin image and link paths such as `/api/x` and `//host`, are inert;
   ordinary markdown, relative links, and resolved images survive.
5. `bun run build` leaves `build/index.html` with no inline script, and
   `make frontend-verify` passes.

Also must not touch: `cli/internal/docbrowser/scan`, `cli/internal/docgraph`,
`cli/cmd`.

### B: Roots, references, unresolved report

Files (new unless said):

- `cli/internal/docgraph/{parse.go,reference.go}`; edit `docgraph.go` so
  `ParseDocument` reads the file and returns `ParseContent(...).Document`.

  ```go
  type Ref struct { Origin, Kind, Raw, Target string } // Origin: depends_on|inputs|links|body
  type Parsed struct { Document *Document; Frontmatter, Body string; Refs []Ref }
  func ParseContent(path string, content []byte) (*Parsed, error) // same errors as ParseDocument
  func SplitReference(s string) (project, id string)              // project "" when bare
  func ProjectName(dir string) (string, error)                    // §Identity
  func ResolveWikilink(text string, has func(string) bool) string // exact, else slug, else ""
  ```
- `cli/internal/docbrowser/scan/{roots.go,scan.go,resolve.go,scan_test.go}` and
  `testdata/corpus-a`, `testdata/corpus-b`.
- `cli/cmd/doc_unresolved.go`; edit `cli/cmd/doc.go` only to add it and to print
  `(external)` in `deps`.

References. `Refs` are in the order `depends_on`, `inputs`, `ddx.links`, body, as
written; empty targets and repeats of (origin, kind, target) are dropped. Read
`links` leniently from the raw YAML (entries with a string `id`; `kind` may be
empty), so an odd shape never fails a document. `inputs` are selectors (FEAT-007):
for `node:X` and `refs:X` the target is `X`; `code_refs:` and `paths:` entries are
not references; a bare entry is its own target. Body targets are wikilink texts.
`Frontmatter` and `Body` are the file's text, unchanged.

`SplitReference` matches `^([a-z0-9][a-z0-9-]*):([^:\s]+)$`, except that `node`,
`refs`, `code_refs`, and `paths` are never projects (nor valid project names).
`ProjectName`: the base of the `origin` URL without `.git`, else of the
directory; lowercased, other characters becoming `-`.

CLI projection, in `buildGraph` only; files are never rewritten:

- A `depends_on` entry or `review.deps` key that names the own project becomes the
  bare id.
- One that names another project stays in `DependsOn`, raises no `missing_dep`
  and no stale reason, and `ddx doc deps` prints it with `(external)`.
- `inputs` are unchanged and `ddx.links` is not added to the CLI graph.

Scanner:

```go
type Config struct { Name, Path string }
type Set struct { Projects []Project; Unresolved []Unresolved; Failures []ProjectFailure }
type ProjectFailure struct { Name string; Err error }
type Project struct { Name, Path, Commit string; Dirty bool; ScannedAt time.Time
    Documents []Document; Images []Image; Issues []Issue }
type Document struct { Key, ID, Path, Title, Status, Frontmatter, Body, ContentHash string
    Review docgraph.ReviewMetadata; Oversize bool; Links []Link }
type Link struct { Origin, Kind, Raw, Project, ID, Key, State string } // resolved|missing|unloaded|ambiguous
type Image struct { Path string; Bytes []byte }
type Issue struct { Kind, Path, ID, Message string }
type Unresolved struct { Project, Path, DocID, Reference, Reason string; Suggestions []Suggestion }
type Suggestion struct { Ref, Title string }
func Load(ctx context.Context, projects []Config) (*Set, error)
```

- Files: every `.md` under the roots (§Reader), once each, skipping hidden and
  tool directories as `findMarkdownFiles` does; symlinks and size per §Safety.
  Paths are project-relative with `/`; all slices are sorted.
- Keys and resolution: §Domain Model and §Resolution. An ambiguous link has the
  first path's key. A reference to the document's own id is dropped. Reasons,
  exactly: `project "x" is not loaded`, `not found in "x"`, `not found`, `defined
  more than once in "x"`. Suggestions: every other loaded project defining the id,
  ignoring case.
- A document over 2 MiB keeps its links, has `Oversize` and an empty `Body`.
  Titles are truncated to 4,096 UTF-8 bytes at a character boundary.
- Images: markdown image destinations that are relative, end in png, jpg, jpeg,
  gif, or webp, resolve inside the project (not `.git/` or `.ddx/`), and are at
  most 2 MiB. `Path` is the cleaned project-relative path. A per-document
  work budget covers the linear wikilink search and the Markdown parser's
  possible rescans from syntax characters. When the estimate exceeds 500
  million byte visits, the scan keeps the document and its graph references,
  reports a `reference_budget` issue, and skips the Markdown image search.
- Git: `rev-parse HEAD` and `status --porcelain -- <roots>`; outside a repository
  `Commit` is empty and `Dirty` false.
- **End-of-scan check.** While loading, record per project HEAD, the roots, a
  sha256 of each root-declaring config file, of each `.md` file read, and of each
  image (or "absent"). After every project is loaded and resolved, gather the same
  from disk again, listing the roots anew, for all projects. Any difference (a
  file added, removed, or changed, config, roots, HEAD): load everything once
  more. If a project changes again, record "checkout changed during scan" for
  that project and keep the stable projects. The scan fails outright if no listed
  project can be scanned. Tests use an unexported hook before the second scan.

`ddx doc unresolved --project [name=]path ...` (default: the current project)
prints, sorted, `<project>: <path>: <reference>: <reason>` with
`; did you mean b:SD-1 ("Title")?` when there is a suggestion. It prints scan
issues on standard error. A complete scan exits 0 and prints
`No unresolved references.` if no references are unresolved. An incomplete scan
prints the count of documents and projects scanned, any findings, and the
reasons for the omissions. It exits with an error.

Fixtures (tests copy them to a temporary directory, `git init`, and commit, with
projects `a` and `b` in directories of those names):

- `corpus-a`: `.helix.yml` with flow root `docs/`; `docs/prd.md` (`a.prd`);
  `docs/feat.md` (`FEAT-1`: `depends_on` `a.prd`, `b:FEAT-1`; `inputs`
  `node:a.prd`, `refs:b:FEAT-1`, `paths:x`; `ddx.links` `b:SD-1` kind `informed_by`; body
  `[[a.prd]]`, `[[No Such Page]]`, an image `img/p.png`, present); `docs/broken.md`
  (`BROKEN`: `depends_on` `FEAT-9`, `b:NOPE`, `c:X`, `b:DUP`, `SD-1`, `a:a.prd`);
  `docs/bad.md` (unparsable YAML); `docs/plain.md` (no header); `notes/out.md`
  (header, outside the root).
- `corpus-b`: `.ddx/graphs/docs.yml` with `roots: [docs]`; `docs/feat.md`
  (`FEAT-1`), `docs/sd.md` (`SD-1`), `docs/dup1.md` and `docs/dup2.md` (`DUP`).

Expected: `FEAT-9` not found; `b:NOPE` not found in `b`; `c:X` not loaded;
`b:DUP` ambiguous; `SD-1` not found, suggesting `b:SD-1`; `a:a.prd`, `[[a.prd]]`,
`node:a.prd`, `b:FEAT-1`, `refs:b:FEAT-1`, `b:SD-1` resolved; `[[No Such Page]]` not found;
`paths:x` absent; `bad.md` an issue; `plain.md` and `out.md` absent.

Acceptance:

1. `TestParseContent`, `TestSplitReference`, `TestProjectName`: the rules above;
   `ParseDocument` results are unchanged.
2. `TestRoots`: `.ddx/graphs`, `.helix.yml`, both, neither (error naming both
   files), a root outside the project; duplicate or invalid names refused.
3. `TestScan`: the fixtures; symlink, oversize, and outside-image cases made at
   test time.
4. `TestScanRecheck`: a file added, removed, edited, a config change, and an image
   change between the passes each cause one reload; twice is an error.
5. `TestDocUnresolved` and `TestDocDepsExternal`, including own-project
   `review.deps` keys and `ddx doc stale`.
6. By hand on the pinned checkouts: zero resolved cross-project links and HELIX's
   eight dangling links listed. Report the output; commit nothing from those
   repositories.

Also must not touch: any file job A lists, `cli/internal/docbrowser/*.go`, the
frontend.

### C: First full copy of one project

Needs A and B. A short check of this text comes before it is built. Files (new
unless said):

- `cli/internal/docbrowser/graphstore/{store.go,memory.go,store_test.go}`: the
  types, errors, and `Store` of §Sync, and `Memory`. Nothing in C imports or
  waits for Truss.
- `cli/internal/docbrowser/{records.go,sync.go,sync_test.go}`: `scan.Set` to
  nodes, links, and ddx-only data (§Domain Model), turning missing, unloaded,
  and ambiguous references into issues, not links; `POST /api/sync` (§Sync,
  through `Store` only) and `POST /api/refresh`.
- `cli/cmd/doc_browse.go`; edit `doc.go` only to add it.
- Frontend: `src/browse/db/{schema.ts,apply.ts,queries.ts}` (§Local Copy tables;
  apply handles complete answers only, deletes and changes come in slice 4) and tests (Vitest, PGlite in Node); `browser/{sw.ts,playwright.config.ts,e2e/doc-browser.spec.ts}`
  (not `e2e/`, which the existing Playwright run picks up); edit `browser/main.ts`,
  `browser/build.mjs`, `package.json` (exact `@electric-sql/pglite`), `bun.lock`.

Behaviour: `ddx doc browse --project name=path` takes one or more projects, scans,
and prints a sign-in link; Enter prints another. After the confirmation of
§Safety the page copies it (§Sync), then lists documents, opens one with
frontmatter, images, links both ways, and issues, and searches, all from PGlite.
The document page lists its unresolved references
from the issues; one to another project reads "project `x` is not loaded". §Local Copy and
clearing apply.

Offline install and upgrade:

- The worker is `/sw.js`, scope `/`. The build writes into it the list of built
  files and a version hashed from their contents.
- Install puts the whole list into cache `app-<version>` with `addAll`; any
  failure fails the install and the previous version keeps serving. No
  `skipWaiting`: a new version takes over once all tabs are closed. Activation
  deletes other `app-*` caches.
- Navigations and listed files are answered from the active version's cache, with
  the stored headers (CSP included). `/api` and `/session` are never intercepted.
- The page says "ready offline" only after the worker is ready and a copy is
  applied.

Acceptance:

1. `TestTrussStore` (store contract), `TestSync`: two scans of an unchanged checkout give identical
   keys and record bytes; no key holds a generation; every link's ends are in the
   set, and each reference left out is an issue; a full answer has the shape of
   §Sync; token needed; another `format`, higher or lower, gets 409 and no
   records; a current position is answered alone; after a refresh that changed
   only text, the old position gets the new text; one failed project retains its
   previous scan and reports an issue while the others advance; when every
   project fails, the previous generation and position stay. With a fake
   `Store`: a sync before the first publish is 503 though the store holds data;
   `ErrNotReady` is 503;
   `ErrStartOver` answers once, with `reset`, nothing from the first try; an error
   after some items sends none of them; a new run does not pass it an old run's
   position.
2. `apply.test.ts`, `queries.test.ts`: the §Sync example fills the §Local Copy
   tables; a truncated or failing apply leaves the old
   copy; a view read during an apply sees one generation; a copy of another format
   is untouched until a full apply; links and search equal an independent scan of
   the fixture.
3. `doc-browser.spec.ts`: nothing is stored before confirmation; hostile document
   inert; no request while reading; with the server stopped, a new tab reads,
   searches, shows an image, and says `not signed in, updates paused`; a
   signed-in tab says `offline` after its next request fails; with it running, a
   reload says not signed in; a second tab reads the last complete copy during
   a refresh; an upgrade with one asset failing keeps the old app working;
   "Clear the copy", offline, with a second
   tab open and with a delayed sync response, leaves no database, cache, or
   worker.
4. Report first-copy, reopen, refresh, and search times in Chromium on HELIX and
   on Stemma against §Size and Speed.

Also must not touch: `docbrowser/scan`, `docgraph`, `server.go` and `auth.go`
except to fix a defect, the sanitizer's rules.

## Trial

A data model was tried through Truss 0.0.58's Python host on the pinned corpora.
It accepted all nodes and edges, including edges across projects, and refused
every neighbour read: a Truss fault (the read takes a row lock, refused in a
read-only transaction; it works in a read-write one), with a fix meant for 0.1.0.
Loading Stemma took 35 to 40 seconds. Slice 7 needs the Go module of
CONTRACT-015 and the times in §Size and Speed; neither is built or measured.

Counts of that run, with missing targets as nodes: Stemma 300 nodes, 1,603 edges; `stemma.prd` has
79 direct and 183 transitive dependents; `SD-009` has an upstream closure of 45;
`FR-61` is cited by 21 documents; HELIX has 117 nodes, 147 edges, 8 missing
dependencies, and `helix.prd` has 33 direct and 42 transitive dependents.

## Risks

| Risk | Mitigation |
|---|---|
| Truss's Go module is late or misses the times | ddx's own sync behind the same interface; slice 7 waits |
| The embedded server fails signing or compatibility | Slice 0, before anything depends on it |
| PGlite on IndexedDB is much slower than measured in Node | Job C reports browser times |
| The browser evicts the copy | Ask for persistent storage and show the answer; copy again |
| Private text left in the browser | §Safety: clear, removal on sync, stated residual |
| Real documents have no cross-project references | Fixture pair; unresolved report; candidate list for the owner |

## Traceability

FR-19 to FR-23 map to slices in Requirements Mapping. Tests are in TP-022. The
decision record is ADR-030.

## Open Choices for the Owner

1. **Candidate references.** Approve any of the five in §Candidate references.
2. **Document titles in Chrome.** Chrome records the titles of opened documents
   in its session files. Decide whether to keep document-specific tab titles
   or use a fixed title to keep document titles out of those files.
