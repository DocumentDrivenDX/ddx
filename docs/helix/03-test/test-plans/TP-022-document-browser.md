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

**Status:** Proposed, revised 2026-12-12. Tests are written with the slices in
SD-026. Nothing here has run.

## Strategy

Each test answers one question once, at the cheapest layer. The risks, in order:
exposure of private documents, wrong answers, a snapshot that mixes states, and
Truss breaking the plain tool. Fast Go tests with no database cover the scanner,
the guard, and the snapshot. One test runs real Truss. The UI gets a few
end-to-end checks against the real listener, never a mock.

## Framework Selection & Cost

| Layer | Tool | Cost |
|---|---|---|
| Scanner, snapshot, guard, protocol, git | Go `testing`, `httptest` | Seconds, in the default suite |
| Real Truss | Go `testing` gated by `DDX_TEST_TRUSS_PYTHON=<venv python>` | 1 to 2 minutes; skipped unless set |
| Sanitizer | Vitest (`bun run test:unit`) | Seconds |
| UI | Playwright, real `ddx doc browse` against the fixture workspace | One spec |

No new framework. The gated test needs a Linux job with the pinned install
(slice 1 item 9); the owner approves that job before it is added.

## Critical Paths (P0)

1. Nothing outside the allowlist, outside the root, or from another origin is
   served; no write exists.
2. A hostile document is inert.
3. Typed links and requirement citations are correct, and unstamped is not fresh.
4. A response never mixes two snapshots; a failed refresh keeps the old one.
5. With no Truss the browser works and says so; the CLI is unchanged.
6. Truss failures never delete files or touch a repository.

## Acceptance Criteria Layer Allocation

| ID | Proves | Layer | Slice |
|---|---|---|---|
| T-SEC-ROUTES | Every legacy write, dispatch, GraphQL, MCP, and CSRF route of `ddx server` returns 404 on the browser listener (`PUT /api/documents/x`, `PUT /api/docs/x`, `POST /api/exec/run/x`, `POST /api/agent/run`, `/graphql`, `/mcp`) | Go `httptest` | 1 |
| T-SEC-EDGE | Bind address is loopback with no way to change it; a wrong `Host` or port is refused; `POST` with a missing or foreign `Origin` is refused; no CORS headers; reads without the cookie get 401; the fragment token works once; CSP and `nosniff` are present | Go `httptest` | 1 |
| T-SEC-FS | A symlinked document, a symlinked directory, a configured root that resolves outside, `../` in an asset path, `.git/` and `.ddx/` paths, an oversize file, and a document with no header: none is read or served; each outside-root file is listed as an issue; no library-path fallback | Go | 1 |
| T-SAN | `sanitizeDocument()` against hostile payloads (script, handlers, `javascript:` and `data:` links, remote `img`, `iframe`, `object`, `embed`, `form`, `style`, SVG, `base`, `meta refresh`, case and encoding variants) and benign markdown that must survive | Vitest | 1 |
| T-SCAN | Parser and scanner on the fixture corpus, with a golden file produced by an independent text scan: `depends_on`, `inputs`, `ddx.links` kinds, body links; duplicate files all kept; unresolved wikilink and missing id reported; requirement definitions from headings and list items only (a table row is a reference); same id defined in two documents stays two requirements; upstream-first citation and an unresolved reference left unlinked; three stale states; substring search with heading | Go | 1, 2, 3 |
| T-SNAP | Concurrent reads during a refresh each see one whole snapshot; a refresh that fails leaves the previous one; branch switch and a stamp-only edit are picked up by refresh | Go | 1 |
| T-TRUSS-PROTO | The client against a fake child (re-exec helper): malformed line, line over 4 MiB, request timeout separate from the 120 s cold start, crash, refusal at start (leased directory, existing `postmaster.pid`): each ends as "unavailable" with the reason, the Go reader keeps serving, and no file is removed | Go | 1 |
| T-TRUSS-REAL | With the pinned install: snapshot loads and publishes (expanded operations stay within 1,000 per group, a replayed request id is idempotent, an oversized snapshot spans groups); neighbors, closure, and citations equal the Go snapshot's on the fixture; a child killed between groups leaves no published partial snapshot; the next refresh deletes it | Go, gated | 1, 2 |
| T-GIT | A revision argument is resolved to a 40-hex commit or refused (an input like `--output=x` is refused); changes since a revision include a deleted and a moved document, read from that tree | Go, temp repo | 3 |
| T-CLI | `ddx doc graph`, `deps`, `dependents`, `stale` print identical output with no Truss environment and with one present | Go | 1 |
| T-UI-1 | Document page shows links with origins and issues; requirement page shows citing documents; Truss status text is correct when Truss is off | Playwright | 1, 2 |
| T-UI-2 | One hostile fixture document renders inert (no dialog, no CSP violation, no remote request); no edit, save, stamp, or repair control exists | Playwright | 1 |

## Secondary Paths

- Windows and macOS run the default suite; Truss tests run only where the install exists.
- Malformed frontmatter and a 257 KB document are cases inside T-SCAN.

## Test Data Strategy

One corpus, `cli/internal/docbrowser/testdata/corpus/`, about 14 small documents
with the shapes measured in HELIX and Stemma: a PRD, FEAT, SD, TP chain; typed
links; a dangling link; two files with one id; an `FR-n` defined in two
documents and cited from a third, one defined only in a table row, one cited and
defined nowhere; stamped, behind, and unstamped documents; a wikilink; a
malformed header; a symlink to outside. `testdata/hostile/` holds hostile
documents. Git history is made at test time with `git commit` in a temporary
repository (base `testutils.NewFixtureRepo(t, "minimal")`). The Playwright
harness copies the same corpus. HELIX and Stemma are not test data; the trial
measures them.

## Known Gaps

- No test against a Truss other than the pinned one; an upgrade reruns T-TRUSS-REAL.
- The sanitizer is tested against a fixed table, not fuzzed.
- A same-user local process is out of scope.

## Build Commands

While working, run only what covers the slice:

```bash
cd cli && go test ./internal/docbrowser/... -run 'TestSecRoutes|TestSecEdge|TestSecFS|TestScan|TestSnap|TestTrussProto|TestGit'
cd cli && go test ./internal/docgraph/... -run 'TestParse'
cd cli/internal/server/frontend && bun run test:unit -- --run src/lib/sanitize
cd cli/internal/server/frontend && bunx playwright test e2e/doc-browser.spec.ts
# gated, needs the pinned venv from SD-026 Trial:
cd cli && DDX_TEST_TRUSS_PYTHON=$HOME/.local/share/ddx/doc-index/venv/bin/python go test ./internal/docbrowser/... -run 'TrussReal'
```

Before review, once: `cd cli && go test ./...` and `bun run test` in the
frontend, then `lefthook run pre-commit`. CI runs the full suite on push; do not
start it by hand or rerun it to get green.
