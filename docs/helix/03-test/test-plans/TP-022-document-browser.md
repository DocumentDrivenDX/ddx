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
project set, and sync; the store contract runs on the Truss adapter; the page's queries
run on PGlite in Node. Opt-in tests run real corpora through Truss. The UI gets a few
end-to-end checks against the real listener, never a mock.

## Framework Selection & Cost

| Layer | Tool | Cost |
|---|---|---|
| Scanner, sync, guard, git | Go `testing`, `httptest` | Seconds, in the default suite |
| Store contract | Go `testing` against the Truss 0.2.0 dual-slot adapter (`Graph.ApplyBatch`), including empty library, >16 MiB payload, >2,048 ops, adaptive `too_large`/`work_limit` split and singleton refusal, late-failure atomicity, interrupted restart + abandoned-slot timeout preservation + overlapping-open `slots.lock`, full switch error-path fail-closed pointer reconciliation (forward/rollback rename, remove, and sync failures plus recovery), restart-retained dynamic write budget, and single-batch in-place vs non-blocking multi-batch slot swap | Seconds to ~10 min where Truss can start; skips with a stated reason elsewhere |
| Real Truss / Scale | Go `testing`, opt-in via `DDX_TRUSS_TEST_*` (real corpora) and `DDX_TRUSS_SCALE=1` (25k/100k invented cold + warm 300-doc multi-batch HTTP refresh PSS measurement) | Minutes; skipped unless opted in |
| Sanitizer, page schema and queries | Vitest (`bun run test:unit`), PGlite in Node | Seconds |
| UI | Playwright, real `ddx doc browse` against the fixture workspace | One spec |

No new framework. The store-backed tests need only the Go toolchain and a
private PostgreSQL that can start as a non-root user; they skip with a stated
reason on platforms Truss does not build for (anything but linux/amd64,
linux/arm64 and darwin/arm64) or when run as root. The packaging proof (SD-026
slice 0) is a report, not a test here.

## Critical Paths (P0)

1. Nothing outside the allowlist, outside the root, or from another origin is
   served; no write exists.
2. A hostile document is inert.
3. Typed links and requirement citations are correct, a bare id never links into
   another project, and unstamped is not fresh.
4. A sync never mixes two sets; a failed one keeps the old copy; the page says
   how fresh it is.
5. With the server stopped, reading works from the saved copy and the page says how it
   stands, claiming nothing it has not tried.
6. Truss failures never delete files or touch a repository.

## Acceptance Criteria Layer Allocation

| ID | Proves | Layer | Slice |
|---|---|---|---|
| T-SEC-ROUTES | Legacy write, dispatch, GraphQL, MCP, and CSRF routes of `ddx server` return 404 on the browser listener | Go `httptest` | 1 |
| T-SEC-EDGE | Loopback on the fixed port, a taken port is an error; wrong `Host` or port refused; `POST` with a missing or foreign `Origin` refused; no CORS headers; no response sets a cookie; `/api` without the header token is 401; the launch token works once; CSP and `nosniff` present | Go `httptest` | 1 |
| T-SAN | `renderDocument` against script, handlers, `javascript:` and `data:` links, remote and same-origin `img`, `//host`, `iframe`, `object`, `embed`, `form`, `style`, SVG, `base`, `meta refresh`, case and encoding variants; benign Markdown survives; expanded tables and deeply nested HTML fall back to plain text before sanitizing | Vitest | 1 |
| T-ROOTS | Roots from `.ddx/graphs`, from `.helix.yml`, from both; none is an error; an outside root is an issue; a file outside the roots is never read | Go | 2 |
| T-SCAN | Parser and scanner per SD-026 job B: link origins and selectors; duplicates all kept; unresolved listed; symlinks, `.git/`, `.ddx/`, oversize, malformed, and no-header files; the end-of-scan check catches added, removed, and edited files, config, and images. Slice 5 adds requirement definitions (heading and list only), same id in two documents, upstream-first citation | Go | 2, 5 |
| T-XPROJ | On the two-project fixture: resolved; not loaded; not found; ambiguous; own-project qualified; a bare id defined only in the other project is unresolved and suggested as `b:X` with its title; a resolved link names its target project and key. On the pinned HELIX and Stemma checkouts, by hand: zero resolved cross-project links; `FEAT-002` and `SD-001` stay unlinked | Go | 2 |
| T-CLI | A reference to another project is `(external)` in `deps`, causes no missing-dependency or stale reason, and `ddx doc unresolved` lists it when it does not resolve; `ddx doc` output is otherwise unchanged; only `doc browse` starts a database | Go | 2 |
| T-STORE | On the adapter: not ready before the first replace; a failed replace, a link to a missing end included, changes nothing; no position gives the whole generation; current gives nothing; one from before a restart starts over; any other old position gets a full copy, never a delta; a configured project whose scan failed keeps its stored scope across a restart; an emptied library replaces successfully and serves again; slice 4 adds: applied changes equal the latest generation | Go | 3, 4, 7 |
| T-SYNC | Token needed; format skew in both directions gives 409 and keeps the copy; not ready, also before the first publish, gives 503 and keeps the copy; a broken-off answer sends nothing; when all listed projects fail the previous generation stays; a failing replace answers 500 and keeps the last published view and generation; one failing project reports its name and reason across a server restart while other projects update; slice 4 keeps its last good browser copy; a text-only change reaches an old position as a full copy; publication during a view shows one generation; an old position never receives a delta; slice 4: several tabs; a project dropped from the list is removed | Go, Vitest | 3, 4, 6 |
| T-COPY | Apply is atomic, also when truncated or interrupted; links both ways, closure (cycles included), citations (slice 5), issues, and stale states (slice 6) equal an independent scan of the fixture | Vitest, PGlite in Node | 3, 5, 6 |
| T-SET | Project names from the flag, origin, directory; duplicate or invalid refused; one refresh scans every project; cross-project links and dependents resolve in the copy; a workspace keeps its port and store when the list changes; a port of a stopped workspace, `default` included, is refused to another; a different `--port` for a saved one is refused | Go, Vitest | 4 |
| T-GIT | A revision is resolved to a 40-hex commit or refused (`--output=x` is refused); changes include a modified, uncommitted, deleted, and moved document from that tree; history and diff of one document use resolved ids | Go, temp repos | 6 |
| T-SEARCH | Case-insensitive substring over the copy; each result names project, document, heading; works offline | Vitest, Playwright | 3, 4 |
| T-TRUSS-REAL | With the module: unpack, start on a Unix socket with no TCP port, stop at last close; after ddx is killed the next open picks the server up and the page takes one full copy; a project dropped from the list is removed; a second ddx on the workspace stops at the taken port before opening the store; a failed scan removes no project; an incompatible directory and running as root end as an error naming the reason, and nothing is removed; T-STORE passes unchanged; the SD-026 times on Stemma | Go, opt-in env | 7 |
| T-UI-1 | Confirmation before the first copy; links, origins, unresolved references, and freshness states from the copy; no request while reading; with the server stopped a new tab reads, searches, shows images, and says not signed in, while a signed-in tab says offline after a failed request; an interrupted app upgrade keeps the old app | Playwright | 3 |
| T-UI-2 | A hostile document renders inert; a second tab says it is open elsewhere; "Clear local copy", offline, with that tab open and a delayed sync response, leaves no database, cache, or worker; no edit, save, stamp, or repair control | Playwright | 3 |

## Secondary Paths

- Store-backed tests run wherever a private PostgreSQL can start as a non-root
  user (linux/amd64, linux/arm64, darwin/arm64) and skip with a stated reason
  elsewhere, including Intel Macs, Windows and root sessions; the opt-in Truss
  corpus tests additionally need the read-only checkouts named by
  `DDX_TRUSS_TEST_HELIX` and `DDX_TRUSS_TEST_STEMMA`.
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
- Signing and Linux compatibility are checked once, in slice 0.
- The sanitizer is tested against a fixed table, not fuzzed.
- A same-user local process is out of scope.

## Build Commands

While working, run only what covers the slice:

```bash
cd cli && go test ./internal/docbrowser/...
cd cli && go test ./internal/docgraph/... ./cmd/...
(cd cli && make build)
(cd cli/internal/docbrowser/web && bun run test:unit -- --run)
# Ordinary CI coverage uses the embedded browser and full Chromium for T-UI-1's profile check.
export DDX_BROWSER_ORDINARY_BINARY="$PWD/cli/build/ddx"
(cd cli/internal/docbrowser/web && env -u DDX_BROWSER_BINARY -u DDX_EXPECT_WEFT_SYNC bun run test:e2e --grep-invert '\(Truss\)')
# store-backed tests run wherever Truss can start; the opt-in corpus check
# additionally needs DDX_TRUSS_TEST_HELIX and DDX_TRUSS_TEST_STEMMA, and the
# 25k/100k cold + warm multi-batch HTTP refresh PSS measurement needs DDX_TRUSS_SCALE=1:
cd cli && go test ./internal/docbrowser/... -run 'Sync|Store|Truss'
cd cli && DDX_TRUSS_SCALE=1 go test -v -timeout 90m ./internal/docbrowser -run TestTrussScaleFirstStart
```

Run the Truss Playwright cases in the prepared Truss and Weft workspace. Set
`DDX_BROWSER_BINARY` to the Weft-enabled binary and `DDX_EXPECT_WEFT_SYNC=1`.

Before review, once: `cd cli && go test ./...` and the browser unit and Playwright commands above, then `lefthook run pre-commit`. CI runs the full suite on push; do not
start it by hand or rerun it to get green.
