---
ddx:
  authoring:
    home: repo
  id: TP-022
  depends_on:
    - FEAT-030
    - SD-026
    - ADR-030
    - FEAT-007
---
# Test Plan: Document Browser

**Status:** Proposed (2026-12-12). Tests are written with the slices in SD-026.
Nothing here has run.

## Strategy

Each test answers one question once, at the cheapest layer that can answer it.
The browser has four risks: wrong answers (graph model), an index that drifts
from the files, exposure of private documents, and a Truss dependency that
breaks the plain server. The plan puts the model and the answers in fast Go
tests with no database; one conformance suite runs the same expectations on
both `DocIndex` backends; the database-backed checks are gated and few; the UI
gets one test per user-visible behavior against a real server, not a mocked one.

Principles:

- **One expectation, many backends.** T-CONF is a single test body run over the
  in-memory and sidecar implementations. There is no second copy of the
  expectations for the sidecar.
- **The fallback is the oracle.** The in-memory backend reads `docgraph` and
  needs no database, so it runs in every `go test`. The sidecar run is gated.
- **Extend, don't duplicate.** Parser cases for `ddx.links` join the existing
  table in `internal/docgraph/docgraph_test.go`; they are not a new file that
  repeats the existing frontmatter cases.
- **No test that needs the network or a database runs in the default suite.**

## Framework Selection & Cost

| Layer | Tool | Already in repo | Cost |
|---|---|---|---|
| Parser, mapper, conformance, protocol, HTTP | Go `testing`, `httptest` | Yes | Seconds, no new dependency |
| Sidecar and lifecycle (gated) | Go `testing` with `DDX_TEST_DOCINDEX_SIDECAR=1`; needs Python 3.11+, `uv`, PostgreSQL 18 via pgserver | No (new, optional) | About 1 to 2 minutes with a warm environment; skipped by default |
| Sanitizer table | Vitest | Yes (`bun run test:unit`) | Seconds |
| UI | Playwright harness that already boots the real Go server on a fixture workspace (`playwright.config.ts`) | Yes | One spec, minutes, existing job |
| Budgets | One gated Go test over a generated 500-document corpus | No | Under a minute, run on demand |

No new test framework. The gated tests are the only new infrastructure; adding a
job for them in CI is a decision for the owner at slice 3 and is not made here.

## Critical Paths (P0)

1. Dependents and dependencies are right and agree across backends (Q1).
2. The CLI is unchanged with no index and no Python (FR-21).
3. A hostile document cannot execute, load, or write (FR-22).
4. The browser is not reachable from another origin or interface by default
   (FR-22).
5. Citations of a requirement are right and unresolved ones are reported, not
   guessed (Q3, FR-23).
6. The index recovers from deletion, crash, and a changed file without a wrong
   answer (FR-21).

## Acceptance Criteria Layer Allocation

| ID | What it proves | Layer | Slice | Runs by default |
|---|---|---|---|---|
| T-PARSE | The shared parser reads `depends_on`, `inputs`, `[[links]]`, and `ddx.links` with kinds; ignores unknown keys; reports malformed frontmatter without stopping | Go unit, extends `docgraph_test.go` | 4 | Yes |
| T-MODEL | Mapper output for the corpus: node and edge ids, duplicate-id suffix, placeholder for a missing id, requirement scoping when two documents define `FR-n`, upstream-first citation rule, unresolved citation reported, `#top` and repeated heading slugs, non-ASCII headings, Issue nodes. Golden file | Go unit | 4 | Yes |
| T-CONF | For Q1 (neighbors, closure both ways), Q2 (stale, including "no stamps"), Q3 (cites), Q5 (search), Q6 (issues), changed-since with untouched dependents: both backends return the golden answers; the memory backend marks Q3 unavailable | Go, two backends | 1, 4, 5, 6 | Memory: yes. Sidecar: gated |
| T-CLI | `ddx doc graph`, `deps`, `dependents`, `stale` print identical output with no index directory, with an index directory, and with no Python on PATH | Go, runs the built command | 1 | Yes |
| T-PROTO | The client against a fake sidecar (a re-exec helper process): malformed line, line over 4 MiB, request timeout, error codes mapped to retry or rebuild, crash then three restarts then fallback, shutdown | Go | 3 | Yes |
| T-LIFE-1 | Edit of one document is applied and visible in answers; `lagging` is true until then | Go, sidecar | 3 | Gated |
| T-LIFE-2 | Delete the data directory; start; the rebuilt index answers T-CONF identically | Go, sidecar | 3 | Gated |
| T-LIFE-3 | Each rebuild trigger (version change, catalog digest change, non-ancestor `indexed_commit`, group error) rebuilds once; sidecar kill falls back and recovers | Go, sidecar | 3 | Gated |
| T-HTTP | GraphQL `docDeps`, `docDependents`, `docCites`, `docIssues`, `docHistory`, `docDiff`, `doc`, `search` return the fixture answers; `docHistory` and `docDiff` equal `ddx doc history` and `diff` on a fixture with two commits; browser-mode schema has no `documentWrite`, graph repair, or `artifactRegenerate` | Go `httptest` | 1, 2, 5, 6 | Yes |
| T-SEC-1 | Browser mode default `--addr` is loopback and tsnet is not started without the flag | Go | 2 | Yes |
| T-SEC-2 | A request with a foreign `Host`, and a non-GET GraphQL request with a foreign or missing `Origin`, is refused; no CORS headers are sent | Go `httptest` | 2 | Yes |
| T-SEC-3 | Document responses carry the CSP, `nosniff`, and `Referrer-Policy` of SD-026 | Go `httptest` | 2 | Yes |
| T-SEC-5 | Asset route: `../` traversal, a symlink to outside the root, `.git/` and `.ddx/` paths, an oversize file, and an SVG (served as attachment) | Go `httptest` | 2 | Yes |
| T-SEC-6 | If the token is accepted: no cookie gives 401; the token exchange sets an `HttpOnly`, `SameSite=Strict` cookie | Go `httptest` | 2 | Yes |
| T-SAN | `sanitizeDocument()` against a table of hostile payloads: script tag, `onerror`, `onload`, `javascript:` and `data:` links, remote `img`, `iframe`, `object`, `embed`, `form`, `style`, SVG with script, `base`, `meta refresh`, mixed-case and encoded variants; and a table of benign markdown that must survive (headings, tables, code, relative links, checklists) | Vitest | 2 | Yes |
| T-UI-1 | Document page for a fixture document lists its dependencies and dependents with edge kinds, and the requirement view lists its citing sections | Playwright, real server | 1, 4 | Yes (existing job) |
| T-UI-2 | One hostile fixture document renders as inert text: no dialog, no console CSP violation, no request to a remote host. One payload only; the payload table is T-SAN | Playwright, real server | 2 | Yes |
| T-UI-3 | No edit, save, stamp, or repair control exists on the document or graph page | Playwright, real server | 2 | Yes |
| T-PERF | A generated 500-document, 10 MB corpus meets the FEAT-030 budgets: first build, one-document update, and a dependency query, on the memory backend and, gated, the sidecar | Go, `-tags` or env gated | 7 | No |

## Secondary Paths (P1-P2)

- Rename of a document keeps its id and updates its path (covered by a case in
  T-MODEL and one in T-LIFE-1; no separate test).
- A parse error in one document leaves the rest answerable (a T-MODEL case).
- A `ddx.execution` document is shown and never run: asserted inside T-HTTP by
  a fixture document with an execution block and a counter on the exec seam.
- Windows and macOS runs of the fallback use the default suite; the sidecar is
  not tested there.

## Test Data Strategy

One corpus, `cli/internal/docindex/testdata/corpus/`, 14 small documents that
reproduce the shapes measured in HELIX and Stemma (FEAT-030 evidence table):

- a chain PRD, FEAT, SD, TP, with two dependents at one level;
- `ddx.links` with two kinds, and one document with `inputs`;
- a dangling dependency (as `FEAT-004` to `FEAT-002` in HELIX);
- two files with one `ddx.id`;
- an `FR-n` defined in two documents, cited from a third whose upstream picks
  one, and an `FR-n` cited but defined nowhere;
- one document with review stamps and a stale dependent, and documents with none;
- a `[[wikilink]]` body link;
- repeated and non-ASCII headings;
- a document with malformed frontmatter;
- a non-markdown artifact with a `.ddx.yaml` sidecar.

A second directory, `testdata/hostile/`, holds the hostile documents used by
T-UI-2 and the asset checks. History for T-HTTP and the changed-since case is
made at test time with two `git commit` calls in a temporary repository, using
`testutils.NewFixtureRepo(t, "minimal")` as the base and copying the corpus in;
there is no committed `.git`. The Playwright harness copies the same corpus into
its fixture workspace so the UI and Go tests agree. The golden answers for T-MODEL
and T-CONF are produced by an independent text scan written in the test, not by
the code under test.

The HELIX and Stemma repositories themselves are not test data. They are
measured by the Slice 0 trial and, optionally, by hand.

## Known Gaps

- No test runs against a Truss release other than the pinned one; a Truss
  upgrade is a deliberate change that reruns the gated tests.
- The gated tests are not in CI until the owner adds a job (a Linux job with
  Python and `uv`, on the Ubuntu 24.04 image the other jobs use).
- The sanitizer is tested against a fixed payload table, not a fuzzer.
- Same-user local process access is out of scope (SD-026 residual risk).
- Real-corpus behavior (257 KB documents, 2.3k sections) is covered by the trial
  and T-PERF, not by a committed copy of those repositories.

## Build Commands

While working on a slice, run only the tests that cover it:

```bash
cd cli && go test ./internal/docgraph/... -run 'TestParse'            # slice 4
cd cli && go test ./internal/docindex/... -run 'TestModel|TestConformance|TestProto'
cd cli && go test ./internal/server/... -run 'TestDocBrowser'          # T-HTTP, T-SEC
cd cli/internal/server/frontend && bun run test:unit -- --run src/lib/sanitize
cd cli/internal/server/frontend && bunx playwright test e2e/doc-browser.spec.ts
# gated, needs Python 3.11+, uv, and the sidecar environment:
cd cli && DDX_TEST_DOCINDEX_SIDECAR=1 go test ./internal/docindex/... -run 'Conformance|Life'
```

Before review, once, locally: `cd cli && go test ./...` (or `make test`) and
`cd cli/internal/server/frontend && bun run test`. Then `lefthook run
pre-commit`. CI runs the full suite on push; do not start it by hand or rerun
it to get green.

## Cost Control

The default suite adds Go tests that run in seconds and one Playwright spec in
the existing job. The database-backed tests are skipped unless the environment
variable is set. Nothing here starts a container; the private PostgreSQL is a
child process in a temporary directory removed by `t.Cleanup`.
