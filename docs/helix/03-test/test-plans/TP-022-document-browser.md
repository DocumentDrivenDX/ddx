---
ddx:
  authoring:
    home: repo
  id: TP-022
  depends_on:
    - FEAT-030
    - SD-026
    - ADR-030
---
# Test Plan: Document Browser

**Status:** Proposed, revised 2026-12-12. Tests are written
with the slices in SD-026. Nothing here has run.

## Strategy

Each test answers one question once, at the cheapest layer. The risks, in order:
exposure of private documents, wrong answers (above all a link that crosses
projects by accident), a snapshot that mixes states, and Truss breaking the
plain tool. Fast Go tests with no database cover the scanner, the guard, the
project set, and the snapshot; the store contract runs on `Memory`. One test runs
real Truss. The UI gets a few
end-to-end checks against the real listener, never a mock.

## Framework Selection & Cost

| Layer | Tool | Cost |
|---|---|---|
| Scanner, snapshot, guard, protocol, git | Go `testing`, `httptest` | Seconds, in the default suite |
| Store contract | Go `testing`, same cases on the fake and on the Truss adapter | Seconds on the fake |
| Real Truss | Go `testing` with build tag `truss`; unpacks and starts the private PostgreSQL | 1 to 2 minutes; runs only with the tag |
| Sanitizer | Vitest (`bun run test:unit`) | Seconds |
| UI | Playwright, real `ddx doc browse` against the fixture workspace | One spec |

No new framework. The tagged test needs no install, only a Linux job that can
run the unpacked server as a non-root user; the owner approves that job before it is
added. The packaging proof (SD-026 slice 0) is a report, not a test here.

## Critical Paths (P0)

1. Nothing outside the allowlist, outside the root, or from another origin is
   served; no write exists.
2. A hostile document is inert.
3. Typed links and requirement citations are correct, a bare id never links into
   another project, and unstamped is not fresh.
4. A response never mixes two snapshots; a failed refresh keeps the old one.
5. With no Truss every answer still works and the page says so.
6. Truss failures never delete files or touch a repository.

## Acceptance Criteria Layer Allocation

| ID | Proves | Layer | Slice |
|---|---|---|---|
| T-SEC-ROUTES | Legacy write, dispatch, GraphQL, MCP, and CSRF routes of `ddx server` return 404 on the browser listener | Go `httptest` | 1 |
| T-SEC-EDGE | Loopback only; wrong `Host` or port refused; `POST` with a missing or foreign `Origin` refused; no CORS headers; no response sets a cookie; `/api` without the header token is 401; the launch token works once; CSP and `nosniff` present | Go `httptest` | 1 |
| T-SAN | `sanitizeDocument()` against script, handlers, `javascript:` and `data:` links, remote `img`, `iframe`, `object`, `embed`, `form`, `style`, SVG, `base`, `meta refresh`, case and encoding variants; benign markdown survives | Vitest | 1 |
| T-ROOTS | Roots from `.ddx/graphs`, from `.helix.yml`, from both; none is an error; an outside root is an issue; a file outside the roots is never read | Go | 2 |
| T-SCAN | Link origins; duplicate files all kept; unresolved wikilink and missing id listed; symlinks, `..`, `.git/`, `.ddx/`, oversize, malformed, and no-header files; a change during the scan causes one rescan, then an error. Slice 4 adds requirement definitions (heading and list only), same id in two documents, upstream-first citation | Go | 2, 4 |
| T-XPROJ | On the two-project fixture: resolved; not loaded; not found; ambiguous; own-project qualified; a bare id defined only in the other project is unresolved and suggested as `b:X` with its title; dependents include the other project's referrers. On the pinned HELIX and Stemma checkouts, by hand: zero resolved cross-project links; `FEAT-002` and `SD-001` stay unlinked | Go | 2 |
| T-CLI | A reference to another project is `(external)` in `deps`, causes no missing-dependency or stale reason, and `ddx doc unresolved` lists it when it does not resolve; `ddx doc` output is otherwise unchanged; only `doc browse` starts a database | Go | 2 |
| T-STORE | On `Memory`, later on the adapter: replace and read back; a second replace removes what is gone; any replace order gives the same neighbours; closure stops at 5,000 nodes | Go | 3, 6 |
| T-SNAP | Concurrent reads during a refresh each see one whole set; a second refresh gets 409; a failed scan of any project keeps the previous set; while the Truss copy is loading, or holds another set, reads come from memory and no replace runs during a Truss read | Go, on a blocking fake | 3 |
| T-SET | Project names from the flag, origin, directory; duplicate or invalid refused; `open` scans nothing; one refresh scans every project | Go | 3 |
| T-GIT | A revision is resolved to a 40-hex commit or refused (`--output=x` is refused); changes include a modified, uncommitted, deleted, and moved document from that tree; unchanged dependents include one in the other project, whose own baseline is its scanned state; history and diff of one document use resolved ids | Go, temp repos | 5 |
| T-SEARCH | Case-insensitive substring over both projects; each result names project, document, heading; no result from outside the roots | Go | 5 |
| T-TRUSS-REAL | With the module: unpack, start on a Unix socket with no TCP port, stop at exit and when ddx is killed; a second owner, an incompatible directory, and running as root end as "unavailable" and remove nothing; T-STORE passes unchanged; closure and citations equal memory's on the fixture pair; the SD-026 times on Stemma | Go, tag `truss` | 6 |
| T-UI-1 | Document page shows links with origins, dependents, unresolved references with suggestions, project and commit on cross-project links, requirement citations (slice 4), Truss status | Playwright | 3, 4 |
| T-UI-2 | A hostile document renders inert (no dialog, no CSP violation, no remote request); a reload signs out; no edit, save, stamp, or repair control | Playwright | 3 |

## Secondary Paths

- Windows and macOS run the default suite; the `truss` tag runs on Linux and macOS only.
- Malformed frontmatter and a 257 KB document are cases inside T-SCAN.

## Test Data Strategy

`cli/internal/docbrowser/scan/testdata/corpus-a/`, about 14 small documents with
the shapes measured in HELIX and Stemma: a PRD, FEAT, SD, TP chain; typed links;
a dangling link; two files with one id; an `FR-n` defined in two documents and
cited from a third, one only in a table row, one defined nowhere; stamped,
behind, and unstamped documents; a wikilink; a malformed header; a symlink to
outside; a `.helix.yml`. `corpus-b/`, about four documents, referred to as
`b:<id>` (resolved, missing, duplicated, an unlisted project) with one bare id
defined in both. Hostile markdown is in the sanitizer test and a `testdata/hostile/`
document. Git history is made at test time (base
`testutils.NewFixtureRepo(t, "minimal")`). HELIX and Stemma are not test data.

## Known Gaps

- No test against a Truss other than the pinned module; an upgrade reruns T-TRUSS-REAL.
- Signing, Linux compatibility, size, and licences are checked once, in slice 0.
- The sanitizer is tested against a fixed table, not fuzzed.
- A same-user local process is out of scope.

## Build Commands

While working, run only what covers the slice:

```bash
cd cli && go test ./internal/docbrowser/...
cd cli && go test ./internal/docgraph/... ./cmd/...
cd cli/internal/server/frontend && bun run test:unit -- --run src/lib/browse
cd cli/internal/server/frontend && bunx playwright test e2e/doc-browser.spec.ts
# slice 6, needs the Truss module:
cd cli && go test -tags truss ./internal/docbrowser/... -run 'TrussReal|TestStore'
```

Before review, once: `cd cli && go test ./...` and `bun run test` in the
frontend, then `lefthook run pre-commit`. CI runs the full suite on push; do not
start it by hand or rerun it to get green.
