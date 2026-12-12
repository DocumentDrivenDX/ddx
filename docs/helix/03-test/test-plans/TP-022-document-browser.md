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
projects by accident), a copy that mixes states or goes stale unnoticed, and
Truss breaking the plain tool. Fast Go tests with no database cover the scanner, the guard, the
project set, and sync; the store contract runs on `Memory`; the page's queries
run on PGlite in Node. One test runs real Truss. The UI gets a few
end-to-end checks against the real listener, never a mock.

## Framework Selection & Cost

| Layer | Tool | Cost |
|---|---|---|
| Scanner, sync, guard, git | Go `testing`, `httptest` | Seconds, in the default suite |
| Store contract | Go `testing`, same cases on `Memory` and on the Truss adapter | Seconds on `Memory` |
| Real Truss | Go `testing` with build tag `truss`; unpacks and starts the private PostgreSQL | 1 to 2 minutes; runs only with the tag |
| Sanitizer, page schema and queries | Vitest (`bun run test:unit`), PGlite in Node | Seconds |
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
4. A sync never mixes two sets; a failed one keeps the old copy; the page says
   how fresh it is.
5. With the server stopped or no Truss, reading works and the page says so.
6. Truss failures never delete files or touch a repository.

## Acceptance Criteria Layer Allocation

| ID | Proves | Layer | Slice |
|---|---|---|---|
| T-SEC-ROUTES | Legacy write, dispatch, GraphQL, MCP, and CSRF routes of `ddx server` return 404 on the browser listener | Go `httptest` | 1 |
| T-SEC-EDGE | Loopback on the fixed port, a taken port is an error; wrong `Host` or port refused; `POST` with a missing or foreign `Origin` refused; no CORS headers; no response sets a cookie; `/api` without the header token is 401; the launch token works once; CSP and `nosniff` present | Go `httptest` | 1 |
| T-SAN | `sanitizeDocument()` against script, handlers, `javascript:` and `data:` links, remote `img`, `iframe`, `object`, `embed`, `form`, `style`, SVG, `base`, `meta refresh`, case and encoding variants; benign markdown survives | Vitest | 1 |
| T-ROOTS | Roots from `.ddx/graphs`, from `.helix.yml`, from both; none is an error; an outside root is an issue; a file outside the roots is never read | Go | 2 |
| T-SCAN | Link origins; duplicate files all kept; unresolved wikilink and missing id listed; symlinks, `..`, `.git/`, `.ddx/`, oversize, malformed, and no-header files; a change during the scan causes one rescan, then an error. Slice 5 adds requirement definitions (heading and list only), same id in two documents, upstream-first citation | Go | 2, 5 |
| T-XPROJ | On the two-project fixture: resolved; not loaded; not found; ambiguous; own-project qualified; a bare id defined only in the other project is unresolved and suggested as `b:X` with its title; a resolved link names its target project and key. On the pinned HELIX and Stemma checkouts, by hand: zero resolved cross-project links; `FEAT-002` and `SD-001` stay unlinked | Go | 2 |
| T-CLI | A reference to another project is `(external)` in `deps`, causes no missing-dependency or stale reason, and `ddx doc unresolved` lists it when it does not resolve; `ddx doc` output is otherwise unchanged; only `doc browse` starts a database | Go | 2 |
| T-STORE | On `Memory`, later on the adapter: zero position gives a reset equal to the last replace; applied changes yield the latest records, deletions included; unchanged replace yields nothing; foreign epoch or gap resets | Go | 3, 4, 7 |
| T-SYNC | Sync and refresh need the token; a sync during publication sees one whole set; a second refresh gets 409; a failed scan publishes nothing; restart, gap, and format change send a full copy; a removed project is removed from the copy; two tabs do not corrupt it | Go and Playwright | 3, 4 |
| T-COPY | PGlite apply is atomic, also when interrupted; schema holds every record kind; links both ways, closure (cycles included), citations (slice 5), issues, and stale states (slice 6) equal an independent scan of the fixture | Vitest, PGlite in Node | 3, 5, 6 |
| T-SET | Project names from the flag, origin, directory; duplicate or invalid refused; one refresh scans every project; cross-project links and dependents resolve in the copy | Go, Vitest | 4 |
| T-GIT | A revision is resolved to a 40-hex commit or refused (`--output=x` is refused); changes include a modified, uncommitted, deleted, and moved document from that tree; history and diff of one document use resolved ids | Go, temp repos | 6 |
| T-SEARCH | Case-insensitive substring over the copy; each result names project, document, heading; works offline | Vitest, Playwright | 3, 4 |
| T-TRUSS-REAL | With the module: unpack, start on a Unix socket with no TCP port, stop at exit and when ddx is killed; a second owner, an incompatible directory, and running as root end as "unavailable", ddx syncs from its own store, and nothing is removed; T-STORE passes unchanged; the SD-026 times on Stemma | Go, tag `truss` | 7 |
| T-UI-1 | From the copy: document page with links and origins, unresolved references with suggestions, freshness states; no request while reading; with the server stopped a reload still reads and searches | Playwright | 3 |
| T-UI-2 | A hostile document renders inert (no dialog, no CSP violation, no remote request); "Clear local copy" leaves no database, cache, or service worker; no edit, save, stamp, or repair control | Playwright | 3 |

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
cd cli/internal/server/frontend && bunx playwright test -c browser/playwright.config.ts
# slice 7, needs the Truss module:
cd cli && go test -tags truss ./internal/docbrowser/... -run 'TrussReal|TestStore'
```

Before review, once: `cd cli && go test ./...` and `bun run test` in the
frontend, then `lefthook run pre-commit`. CI runs the full suite on push; do not
start it by hand or rerun it to get green.
