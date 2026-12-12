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

**Status:** Proposed, revised 2026-12-12 after review. The Slice 0 trial has not
run; its results go in §Trial and gate the build.

## Scope

Feature scope: FEAT-030 (this record is SD-026-document-browser). A local,
read-only browser for one person's checkouts. Questions and real examples are in
FEAT-030; the Truss decision, its cost, and the rejected options are in ADR-030.
This design is deliberately small: one Go listener, one Go reader, one pinned
Truss child process.

## Requirements Mapping

| Requirement | Designed in | Slice |
|---|---|---|
| FR-19 browse, typed links | §Reader, §Listener | 1 |
| FR-19 requirement links | §Domain Model | 2 |
| FR-20 stale, changes, search | §Slice 3 | 3 |
| FR-21 index is derived and optional | §Snapshots, §Truss process | 1 |
| FR-22 exposure | §Listener, §Safety | 1 |
| FR-23 broken, duplicate, unloaded-project links | §Domain Model | 1 |

## Solution Approaches

1. **Go reader plus a pinned Truss child (chosen).** Go parses, serves, and
   guards. Truss answers graph questions. When Truss is absent or down the Go
   reader still lists and renders documents and shows direct links from the
   parsed headers, with a notice.
2. **Go only.** Fits the corpus size best and is what the fallback already is.
   Not the whole answer because the owner chose Truss.
3. **Python HTTP server, Go FFI, direct SQL, extending `ddx server`.** Rejected in
   ADR-030.

## System Decomposition

```
browser ──HTTP──▶ docbrowser listener (Go, 127.0.0.1, allowlisted mux)
                      │ reads
                      ├─ Snapshot (immutable: documents, links, requirements, issues, bodies, search text)
                      └─ truss child (Python, pinned, stdio JSON) ──▶ private PostgreSQL (Unix socket)
```

- `cli/internal/docbrowser`: the listener, the project list, the scanner, the
  `Snapshot` type, and the Truss client. New package. It does not touch
  `internal/server`, GraphQL, or the existing routes.
- `cli/cmd/doc_browse.go`: `ddx doc browse [--project name=path ...]`.
- `cli/internal/docbrowser/truss/`: the embedded Python program and its protocol.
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

`typed links` (`ddx.links` with kinds) are added to `docgraph.ParseDocument`
once, so the CLI and the browser read the same fields (FEAT-007).

## Snapshots

A refresh scans once and produces one immutable `Snapshot`: id, project, commit,
dirty flag, documents (with bodies and search text), links, requirements,
citations, issues. Every response is rendered from one snapshot and says its id.
A refresh is manual (a button and `POST /refresh`); there is no watcher.

The Truss index is published the same way, one complete snapshot at a time:

1. Go sends the snapshot's nodes and edges to Truss in groups, with ids prefixed
   by the snapshot id (`<snap>:<project>:doc:<ddx.id>`). The sidecar budgets
   operations after expansion: a put of an edge is two group operations, and a
   group takes at most 1,000.
2. One last group writes the project's `Snapshot` record naming the new id. That
   single write is the publish. Readers ask Truss for the id Go holds; a
   mismatch is "Truss not ready", never mixed data.
3. Older snapshot ids are deleted by the sidecar through groups (edges before
   nodes), keeping the last one. An interrupted load leaves unreferenced records
   that the next refresh deletes.

The Go snapshot and the Truss snapshot are built from the same scan, so they
cannot disagree about content. If Truss fails, the Go snapshot still serves.

## Domain Model

One UMF catalog, `ddx-docs`. Records keyed by a string `id`: **Document**,
**Requirement**, **Snapshot**. Edges are association relationships so they have
keys; each edge record's key is a hash of snapshot, endpoints, origin, and kind.
Whether association edges or plain relationships serve closure better is a trial
question (Truss queries refuse association edges today).

| Kind | Id | Properties |
|---|---|---|
| Document | `<snap>:<project>:doc:<ddx.id>` | `ddx_id`, `path`, `state` (`defined`, `missing`) |
| Requirement | `<document id>#<FR-n>` | `label` |
| Snapshot | `<project>` | `snapshot_id`, `commit`, `indexed_at` |

| Edge | From → To | Properties |
|---|---|---|
| DependsOn | Document → Document | `origin`, `kind`, `ambiguous` |
| Defines | Document → Requirement | none |
| Cites | Document → Requirement | `lines` (up to three short excerpts) |

Cut from the first design: Section nodes, Issue nodes, Project nodes, and
InProject, Contains, and Raises edges. Headings and issues are served by Go from
the snapshot.

Rules:

- **Document ids.** Unique within a project by `ddx.id`. For a duplicate, the
  first path in sorted order keeps the id and the others get `~<8 hex of
  sha1(path)>`; each duplicate is listed as an issue with both paths. Links to a
  duplicated id are `ambiguous`.
- **Missing target.** A link to an id no document defines points at a placeholder
  Document with `state=missing` and is an issue. The page says the target may be
  in another project, which is not loaded.
- **Other projects.** Links between HELIX and Stemma are not resolved in the
  first version. The id is looked up in this project only; there is no join
  between stores. Cross-project resolution is a later design (§Later).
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
  read from Git on demand (slice 3).

Measured by mapping the corpora with a throwaway script (no database), pinned
at HELIX v0.28.0 (`eb3ba50`, `docs/helix/`) and Stemma 0.0.29 (`871a4ad`,
`docs/stemma/`):

| Project | Documents | Requirements | DependsOn | Defines | Cites | Nodes | Edges | Unresolved references |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| HELIX | 66 (+6 placeholders) | 45 | 92 | 45 | 10 | 117 | 192 | 32 |
| Stemma | 190 | 110 | 660 | 110 | 833 | 300 | 1,713 | 0 |

A full Stemma snapshot is about 3,400 expanded group operations, four groups.

## Truss Process

- **Install.** One time, by the user: DDx prints the exact pinned commands
  (§Trial step 1) and does not download or run them. The environment lives under
  `$XDG_DATA_HOME/ddx/doc-index/` and Python is never started from a checkout.
- **Start.** `ddx doc browse` starts one child: the pinned interpreter running
  the embedded program, which DDx writes to the external state directory first.
  The child's environment is scrubbed of `PG*`, `PYTHON*`, and `UV_*`. Messages
  are one JSON object per line on stdin and stdout, at most 4 MiB. Cold start
  (PostgreSQL initialization, install, catalog accept) has its own limit of 120 s
  and is reported as "starting"; a single request has 10 s.
- **Storage.** `$XDG_STATE_HOME/ddx/doc-index/<sha256 of the canonical worktree
  path>/`, mode `0700`, never `ddxroot.Path` (it prefers an in-repo `.ddx/`) and
  never inside any checkout. `ddx doc browse` refuses to start the child if the
  resolved path is inside a project root.
- **Failures.** Truss's local runtime refuses to start when another process holds
  the directory or a `postmaster.pid` exists. DDx treats every refusal and every
  start failure as "Truss unavailable" with the reason, keeps the files, and
  serves from Go. DDx never deletes a data directory; the user removes it, and
  `ddx doc browse --status` prints its path.
- **Status.** The page header always shows one of: `Truss 0.0.58 ready (snapshot
  S)`, `Truss starting`, `Truss not installed (commands)`, `Truss unavailable:
  <reason>`, `Truss not used (--no-truss)`.
- **Windows** runs without Truss.

Protocol operations: `hello`, `load` (batches of a snapshot, then publish),
`neighbors`, `closure` (bounded breadth-first reads, 5,000 nodes), `cites`,
`gc`, `shutdown`. Responses carry the snapshot id.

## Listener

A separate `http.Server` with its own mux and an allowlist of routes. It shares
no mux with `ddx server`, so the existing REST write routes
(`PUT /api/documents/...`, `PUT /api/docs/{id}`), dispatch routes
(`/api/exec/run`, `/api/agent/...`), GraphQL, MCP, and the CSRF endpoint are
unreachable by construction.

Routes: `GET /` and static assets, `POST /session`, `GET /api/projects`,
`POST /api/projects/{name}/open`, `POST /api/projects/{name}/refresh`,
`GET /api/projects/{name}/{documents, documents/{id}, links, requirements/{id},
assets/{path}}` and, in later slices, `stale`, `changes`, `search`.

The project list is `--project name=path` flags or a user config file; the UI
cannot open an arbitrary path.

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

### Slice 0: Trial gate

Run §Trial and record results here. Proceed only if a Stemma snapshot loads in
60 s or less, a 200-node closure takes 200 ms or less, and no gap in the list
blocks the model; otherwise bring the numbers to the owner with a recommendation
(plain relationships, or Go only).

### Slice 1: Safe listener, projects, typed links, refresh, Truss status

1. `ddx doc browse` starts the listener on loopback with the allowlisted mux; the
   legacy write and dispatch routes return 404 (T-SEC-ROUTES).
2. Host, Origin, token, cookie, and confinement behave as in §Safety (T-SEC-EDGE,
   T-SEC-FS).
3. The project list shows the configured projects; open scans one into a snapshot.
4. A document page renders through `sanitizeDocument()` under the CSP and shows
   its dependencies and dependents with origin and kind, from the Go snapshot,
   with unresolved and duplicate issues (T-SCAN, T-UI-1).
5. `ddx.links` kinds are read by `docgraph.ParseDocument`; `ddx doc deps` output
   includes them (T-SCAN).
6. Refresh rebuilds the snapshot; two requests during a refresh each see one whole
   snapshot (T-SNAP).
7. The Truss child starts, loads the snapshot, publishes it, and serves
   neighbors; the header shows its status in each state; with Truss absent the
   page still works and says so (T-TRUSS-PROTO, T-TRUSS-REAL).
8. `ddx doc graph`, `deps`, `dependents`, `stale` are byte-identical with and
   without a Truss environment (T-CLI).
9. One Linux job runs the real-Truss test (T-TRUSS-REAL). The owner approves the
   job before it is added.

### Slice 2: Requirement links

1. Requirements are defined only from headings and list items; a table row is a
   reference (T-SCAN).
2. A requirement page shows its definition and the documents that cite it, from
   Truss; Stemma `FR-61` lists its 21 citing documents (T-TRUSS-REAL, T-UI-1).
3. An unresolved reference is listed, not linked.

### Slice 3: Stale, changes, search

1. Stale shows the three states; the "unstamped" count is displayed.
2. Changes since a revision parses that revision's Git tree on demand, so
   deleted and moved documents are included; the revision is resolved to a commit
   id first; the list shows changed documents and their untouched dependents.
3. Search is a case-insensitive substring over the snapshot's text, with the
   heading found by Go.
4. Document history and diff use resolved commit ids.

### Later

Live updating; cross-project links (needs a join between two stores or one store
for both, and registration of both projects); external PostgreSQL; incremental
per-file updates; edge history from the Truss journal; the Go-native host.

## Trial

A throwaway load of the HELIX and Stemma documents into a disposable PostgreSQL
through Truss, then the questions. The trial code is not committed.

**Status:** not run (no database on the build computer). Inputs are ready.

**Inputs** (copy the directory `/home/erik/orca-handoff/ddx-doc-browser-trial/`
to the trial computer): `extract.py`, `gen_catalog.py`, `loader.py` (an untested
draft written without a database; record every fix as a gap), `ddx-docs.umf.json`,
`ddx-docs-plain.umf.json`, and the extracted `helix.json` and `stemma.json`.
Corpora: HELIX tag v0.28.0 (`eb3ba50909be9a019eaaa4e85c14ceb4981a28e9`) and
Stemma `871a4addd1a2c3ac3f3d338d900c2b47d6713d37`. Pins: `umf-truss==0.0.58`
(brings `umf-weft==0.4.59`, `psycopg==3.3.7`, `pgserver-pg18==18.6.1`), Python
3.11 or newer, PostgreSQL 18.6.

**Needs:** Linux or macOS, `uv`, `git`, network to PyPI and GitHub, 1 GB disk,
2 cores, no root, no containers; about 15 minutes.

**Commands**

```bash
cd ~/ddx-doc-browser-trial                       # the copied inputs
uv venv --python 3.12 .venv
uv pip install --python .venv/bin/python 'umf-truss[local,native,query]==0.0.58' \
  --find-links https://github.com/DocumentDrivenDX/pgserver/releases/expanded_assets/pg18.6-pgv0.8.6-r2
.venv/bin/python -c 'import truss, sys; print(sys.version)'        # record versions
# Optional: regenerate the inputs (they are pinned below)
git clone https://github.com/DocumentDrivenDX/helix helix-src && git -C helix-src checkout eb3ba50909be9a019eaaa4e85c14ceb4981a28e9
git clone https://github.com/DocumentDrivenDX/stemma stemma-src && git -C stemma-src checkout 871a4addd1a2c3ac3f3d338d900c2b47d6713d37
python3 -I extract.py helix-src docs/helix/ helix helix.json
python3 -I extract.py stemma-src docs/stemma/ stemma stemma.json
python3 -I gen_catalog.py > ddx-docs.umf.json
# Run: starts a private PostgreSQL under ./work, installs Truss, loads, queries, prints timings
/usr/bin/time -v .venv/bin/python loader.py ./work ddx-docs.umf.json stemma.json helix.json 2>&1 | tee trial-output.txt
```

The loader times: install, catalog accept, load per corpus (groups of at most
1,000 expanded operations, then the publish write), and five runs each of the
closure reads below. Cold start (first `LocalPostgres` start) is the difference
between wall time and the sum of the printed parts; record it separately.

Expected answers (from `extract.py`): Stemma 300 nodes, 1,713 edges;
`stemma.prd` has 79 direct and 183 transitive dependents; `SD-009` has an
upstream closure of 45; `FR-61` is cited by 21 documents; HELIX has 117 nodes,
192 edges, 8 missing dependencies, and `helix.prd` has 33 direct and 42
transitive dependents.

By hand, after the loader (use the same venv): list `FR-61` citations
(`list_incident_edges(direction='in', edge_type=CIT)` on its Requirement);
replace one document (put its edges again with one changed value) and time it;
read `entity_revisions` for one edge; try the plain catalog
(`gen_catalog.py --plain`) and a Weft relationship query as in
`packages/python/examples/quickstart.py` to compare with the closure reads;
probe for any full-text operator. Kill the loader mid-load once and confirm the
`Snapshot` record still names no incomplete snapshot.

**Clean up** only what the trial created: stop any leftover server with the
`pg_ctl` inside the venv's `pgserver` package (`.venv/lib/python3.12/site-packages/pgserver/pginstall/bin/pg_ctl -D ./work/postgres stop`), then
`rm -rf work .venv helix-src stemma-src`.

### Trial results

Pending. Record: machine, versions printed above, cold start, install, accept,
load time per corpus, closure times and read counts against the expected sizes,
the gap list (each marked blocking or not for §Domain Model), and anything the
loader draft needed fixed.

## Risks

| Risk | Mitigation |
|---|---|
| Truss graph API is internal (`truss.graph` is not exported) and shifts | Pin 0.0.58; the embedded program is the only importer; ask Truss to export it |
| Closure by repeated reads is slow | Trial; plain relationships are a catalog change in the embedded program only |
| Full rewrite per refresh is slow | Trial measures it; refresh is manual; incremental updates are Later |
| Python and PostgreSQL friction | One-time install, optional, Go reader always works |

## Traceability

FR-19 to FR-23 map to slices in Requirements Mapping. Tests are in TP-022. The
decision record is ADR-030.

## Open Choices for the Owner

Assumed until answered, each easy to change:

1. **Is a one-time local Truss install acceptable for full browsing?** Assumed
   yes. If no: slice 1 ships the Go reader only and slice 2 waits.
2. **Must HELIX and Stemma link across checkouts on day one?** Assumed no: such
   links show as "not found here; may be in another project". If yes: a join
   design is needed before slice 2.
