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

**Status:** Proposed, revised 2026-12-12 after owner answers. Tests are written
with the slices in SD-026. Nothing here has run.

## Strategy

Each test answers one question once, at the cheapest layer. The risks, in order:
exposure of private documents, wrong answers (above all a link that crosses
projects by accident), a snapshot that mixes states, and Truss breaking the
plain tool. Fast Go tests with no database cover the scanner, the guard, the
project set, and the snapshot; the store contract runs on the fake. One test runs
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
run the unpacked server as a non-root user (slice 5 item 4); the owner approves
that job before it is added.

## Critical Paths (P0)

1. Nothing outside the allowlist, outside the root, or from another origin is
   served; no write exists.
2. A hostile document is inert.
3. Typed links and requirement citations are correct, a bare id never links into
   another project, and unstamped is not fresh.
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
| T-SNAP | Concurrent reads during a refresh each see one whole set snapshot; a refresh that fails, including one where a single project's scan fails, leaves the previous one; branch switch and a stamp-only edit are picked up by refresh; a load stopped between groups publishes nothing and the next refresh deletes it | Go, on the fake | 0, 2 |
| T-SET | Project names: from the flag, from the origin repository name, from the directory; a duplicate or invalid name refuses to start; `open` scans nothing; one refresh scans every listed project | Go | 2 |
| T-XPROJ | On a two-project fixture: `b:X` resolves and shows b's commit and dirty flag; a project not in the list gives "not loaded"; a loaded project without the id gives "not found in"; a duplicated id in the target is ambiguous; a bare id defined only in the other project does not link and is an issue; a qualified reference to the document's own project resolves locally; dependents of a document include the other project's referrers; a stamp over a cross-project upstream shows "not checked"; the CLI reports a qualified reference as external. On the real pinned HELIX and Stemma checkouts (not committed; run by hand): zero resolved cross-project links and the two collisions `FEAT-004` to `FEAT-002`, `SD-002` to `SD-001` stay unlinked | Go | 2 |
| T-STORE | Contract cases on `graphstore.Store`: apply and read back; a replayed request id changes nothing; the same id with different ops is refused; a group over `MaxOps` expanded operations is refused; neighbors page through a continuation in the documented order; delete of an object with edges is refused; `State` reports starting, ready, unavailable; `Open` refusal leaves every file under the directory | Go; fake always, adapter in slice 5 | 0, 3, 5 |
| T-TRUSS-REAL | With the module: first use unpacks the server and checks its digest, runs `initdb`, starts on a Unix socket in a `0700` directory with no TCP port, and stops at exit; refusal cases (leased directory, existing `postmaster.pid`, running as root, wrong version, digest mismatch) end as "unavailable" with the reason and remove nothing; T-STORE passes unchanged; neighbors, closure, and citations equal the Go snapshot's on the fixture pair; a process killed between groups leaves no published partial snapshot | Go, tag `truss` | 5 |
| T-GIT | A revision argument is resolved to a 40-hex commit or refused (an input like `--output=x` is refused); changes since a revision include a deleted and a moved document, read from that tree | Go, temp repo | 4 |
| T-CLI | `ddx doc graph`, `deps`, `dependents`, `stale` print identical output whether or not Truss has ever run on the computer; no `ddx` command other than `doc browse` starts the database or imports the Truss module's runtime | Go | 2 |
| T-UI-1 | Document page shows links with origins and issues; a cross-project link shows project and commit; requirement page shows citing documents; Truss status text is correct for off and for unavailable | Playwright | 2, 3 |
| T-UI-2 | One hostile fixture document renders inert (no dialog, no CSP violation, no remote request); no edit, save, stamp, or repair control exists | Playwright | 1 |

## Secondary Paths

- Windows and macOS run the default suite; the `truss` tag runs on Linux and macOS only.
- Malformed frontmatter and a 257 KB document are cases inside T-SCAN.

## Test Data Strategy

One corpus, `cli/internal/docbrowser/testdata/corpus/`, about 14 small documents
with the shapes measured in HELIX and Stemma: a PRD, FEAT, SD, TP chain; typed
links; a dangling link; two files with one id; an `FR-n` defined in two
documents and cited from a third, one defined only in a table row, one cited and
defined nowhere; stamped, behind, and unstamped documents; a wikilink; a
malformed header; a symlink to outside. A second corpus, `corpus-b/`, of about
four documents, with the first referring to it by `b:<id>` (resolved, missing,
duplicated, and a project that is not listed) and one bare id defined in both. `testdata/hostile/` holds hostile
documents. Git history is made at test time with `git commit` in a temporary
repository (base `testutils.NewFixtureRepo(t, "minimal")`). The Playwright
harness copies the same corpus. HELIX and Stemma are not test data (they hold no cross-project link); the trial
measures them, and T-XPROJ checks them by hand.

## Known Gaps

- No test against a Truss other than the pinned module; an upgrade reruns T-TRUSS-REAL.
- No test of embedded size or release cross-compilation; slice 5 measures both.
- The sanitizer is tested against a fixed table, not fuzzed.
- A same-user local process is out of scope.

## Build Commands

While working, run only what covers the slice:

```bash
cd cli && go test ./internal/docbrowser/... -run 'TestSecRoutes|TestSecEdge|TestSecFS|TestScan|TestSet|TestXProj|TestSnap|TestStore|TestGit'
cd cli && go test ./internal/docgraph/... -run 'TestParse'
cd cli/internal/server/frontend && bun run test:unit -- --run src/lib/sanitize
cd cli/internal/server/frontend && bunx playwright test e2e/doc-browser.spec.ts
# slice 5, needs the Truss module:
cd cli && go test -tags truss ./internal/docbrowser/... -run 'TrussReal|TestStore'
```

Before review, once: `cd cli && go test ./...` and `bun run test` in the
frontend, then `lefthook run pre-commit`. CI runs the full suite on push; do not
start it by hand or rerun it to get green.
