---
ddx:
  authoring:
    home: repo
  id: ADR-002
  depends_on:
    - ADR-031
    - FEAT-030
---
# ADR-002: Document Browser Web Stack

**Status:** Accepted 2026-04-14, amended 2026-12-12

## Problem

The document browser must build and ship with the Go binary after the legacy
server and its web pages are removed. The browser also needs to open a local
copy offline under the content security policy defined in SD-026.

## Decision

The document browser (FEAT-030) owns its TypeScript, dependencies, test
configuration, and Go embed under `cli/internal/docbrowser/web`.

- Vite bundles the TypeScript app and its workers into `web/build/browser`. Go embeds
  that directory and serves it from the loopback listener for `ddx doc browse`.
- Bun installs the locked dependencies and runs the build. The release pipeline
  verifies the bundles before embedding them in the binary.
- PGlite stores the local copy. Marked, parse5, and DOMPurify render and sanitize
  document content as described in
  [SD-026](../solution-designs/SD-026-document-browser.md).
- Vitest covers the rendering and local copy code. Playwright exercises the
  app served by a built DDx binary.

## Why We Chose This

A standalone Vite build lets the Go listener serve static assets and workers
under its content security policy. Keeping the build and lockfile with the
browser makes its dependencies and release inputs independent of the legacy
server.

## Consequences

The legacy server still builds and embeds its SvelteKit pages from
`cli/internal/server/frontend` until part E of the
[scope plan](../plan-2026-12-12-ddx-scope.md). The browser and server each keep
their own lockfile and build output during that transition. Production runs
from the embedded assets, with Bun required at build time.

From `cli`, run `make frontend-build frontend-verify` to build and verify both
bundles. From `cli/internal/docbrowser/web`, run `bun install --frozen-lockfile`
and `bun run test:unit -- --run`. See
[TP-022](../../03-test/test-plans/TP-022-document-browser.md) for the headless
Playwright invocation.
