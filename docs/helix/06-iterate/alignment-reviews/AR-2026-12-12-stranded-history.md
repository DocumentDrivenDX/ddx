---
ddx:
  id: AR-2026-12-12-stranded-history
  authoring:
    home: repo
  depends_on:
    - AR-2026-12-11-queue-alignment
    - AR-2026-12-03-feature-trim
---
# Stranded history audit

The commits `34aa7c39be`, `e80c333ede` and `e96e413711` named here were squashed into
`e24a83755f` on main (pull request 69).

**Base** `origin/main` at `da1e52ad49`.

**Scope** 425 Source A and 63 Source B commits. The non-merge path filter outside `.ddx` found 50 Source A and seven Source B commits. The merge audit found one additional conflict resolution affecting product files. Both stranded refs remain intact.

## Commit dispositions

“On main” refers to equivalent observable behavior or a superseding implementation. “Outside trim” includes work tied to superseded July plans or a separate dependency or browser design decision.

| Ref | Commit | Disposition and code evidence |
|---|---|---|
| Source A | `14f4487c7d` | On main. `6f4e7a1f13` supplies artifact checkout, check-in, PPTX round trips, and authoring tests. |
| Source A | `81e10b66d9` | On main. `cli/go.mod` requires 1.27.1. The Tailscale upgrade and prebuilt lefthook address the incompatibility that prompted the nojsonv2 override. |
| Source A | `2895d94982` | On main via the dependency fix. The workflow-wide experimental override was a workaround for old dependency pins. |
| Source A | `590a612a08` | On main. x/net 0.56.0 matches the patch; x/text 0.40.0 and x/crypto 0.54.0 exceed it. CI pins golangci-lint 2.13.2. |
| Source A | `aba083244b` | Outside trim. Tree copy identity gate would restore the pre-consolidation topology removed by `6856fc7004`; the current build syncs its embedded default plugin. |
| Source A | `1eb85aeb9f` | Outside trim. The CLI entry point exists solely to run that redundant tree-identity gate. |
| Source A | `8964c5ece1` | On main. `3a80c02b1c` adds aggressive scratch cleanup on inode pressure and `TestPreClaimHighWaterInodeCleanupRunsAggressiveDDXScratchCleanup`. |
| Source A | `b9dadd81a8` | On main. `9cc899e8b5` wires observation checks into the exit-code gate and lefthook runs the corpus scan. |
| Source A | `c5c4d1b8a1` | On main. Metric CLI acceptance tests exercise validate, history and compare, and the server still registers metrics history, trend, summary, cost, cycle-time and rework routes. The stranded test asserts these wiring points. |
| Source A | `aabc82d192` | Outside trim. The smoke test and in-process flag enforce retention of the old local overlay as a July dependency. They add no persisted release proof. |
| Source A | `e1706376b6` | Outside trim. Keeps the overlay gate symbols reachable through a new executable. |
| Source A | `1f8b087b44` | Outside trim. ADR-030 and its string assertion bind the superseded phase plan to an older embed layout. |
| Source A | `f3af69b8b2` | Outside trim as a gate. Adds a dedicated aspirational-metric prose checker for the July plan. The repaired descriptions are carried over below. |
| Source A | `2c453bbb7e` | Missing and wanted. MET-001 described unobserved timing as an active pipeline. Ported the factual correction and removed the unenforced `budget: 400` entry. No replacement budget was adopted. |
| Source A | `d6d2c36912` | Outside trim. Restores a weekly experimental A/B pipeline and promotes it to the PRD steering metric. The July plan is superseded and the pipeline has no observations. |
| Source A | `b798af0f95` | Outside trim as a separate lint engine. The command examples it targets were already corrected in `a433cd4b6a`. |
| Source A | `e096a49ff7` | Outside trim. Executable wiring for the absent commanddoclint package. |
| Source A | `afd936cf35` | On main. `a433cd4b6a` removes MCP CLI examples and directs readers to the catalog via `ddx list`. |
| Source A | `6dfb629808` | On main. `684fe83ecf` computes package elapsed time and enforces the headroom threshold. |
| Source A | `dd676354bb` | Missing and wanted in docs. Removed the phantom templates examples in `15f07a1db3`; skipped the separate lint engine. |
| Source A | `2a60a01f94` | On main by stronger scope cut. FEAT-008 is demoted, FEAT-019 is deferred, and SD-023 is superseded. |
| Source A | `ed2711aac7` | Missing and wanted in docs. Fixed the stale frontend and CLI examples in `15f07a1db3`; the stranded linter is absent from main. |
| Source A | `609f6e6ae2` | Outside trim. Adds a parser and tests for the old contradiction ledger and evaluation route taxonomy. |
| Source A | `2590a7691b` | Outside trim. Implements hub-managed remote claims in FEAT-026. |
| Source A | `7fe9453a52` | Mixed. `c2663bdd57` already fixes the Claude fixture's process name and main isolates the other reaper fixture. The Fizeau 0.17.4 routing fixes remain a dependency upgrade candidate; main pins 0.17.3. |
| Source A | `4d17f93d23` | On main. The Linux test invokes the reaper under the dedicated fixture PID and has no package-runner provider skip. |
| Source A | `13ce9c1569` | Outside trim. August statuses include registry and coordination artifacts whose dispositions changed December 3. |
| Source A | `deffe93d98` | Missing and wanted in principle. The AST guard rejects keepalive anchors, which still exist on main. Its bundled production rewiring requires a separate reachability cleanup and deadcode gate on a build host. |
| Source A | `69ad542cb6` | Missing and wanted in docs. Ported MET-002's aspirational wording and documented the implemented cost reader, without transplanting host-specific observations, in `15f07a1db3`. |
| Source A | `ebd0bbb3e6` | Outside trim. Changes bookkeeping about an unfiled July cost ingestion follow-up. |
| Source A | `35cd688ddb` | Missing and wanted. Removed the false CLI flag from operator docs in `15f07a1db3`; trial examples now call for a disposable project. |
| Source A | `eeb28b8058` | On main. `e3c7628aca` verifies builds on dangling recovery and preserves failed candidates. |
| Source A | `cc4f4e2e33` | Missing as a general cleanup guard. Shared cache paths address the known read-only module-cache leak. The broad chmod walkers and permission-dependent cleanup tests need their own isolated validation if other leaks recur. |
| Source A | `1a90165720` | Outside trim. Generic owner routing for federation mutations. |
| Source A | `37736aa711` | On main. `a202f794ec` verifies that tracker commits land in the owning mode's repository. |
| Source A | `8e6dea54fc` | Mixed. Main already retries typed empty review results. The stranded concrete harness fallback violates FEAT-006 routing authority. Treat any remaining local review disposition separately. |
| Source A | `cbc6d586e3` | Outside trim. Live federation spoke write tests. |
| Source A | `fd80798ea6` | Outside trim. Federation hub lease correctness and tests. |
| Source A | `3a04d30f3f` | Outside trim. Federation lease fencing and release wired to local try. |
| Source A | `2269eb9ae2` | Outside trim. Dead field cleanup in the stranded federation lease implementation. |
| Source A | `0bdcf58ce8` | Outside trim. Federation forwarded write replay and idempotency. |
| Source A | `52231ae2ee` | Missing and wanted in part. Adapted root-field withdrawal in `34aa7c39be`, adding both queued mutations and retaining the six document browser candidates. |
| Source A | `f33191f78a` | Mixed. The concrete Claude/Sonnet pin is outside FEAT-006. Reducing watch's attempted window to just the previous bead could reintroduce retry churn; evaluate fairness together with typed retry and parking policy. |
| Source A | `a263362e52` | Missing and wanted. Ported the TestMain cache policy to cmd, agent and server. The runner fixture now uses that shared policy in `34aa7c39be`. |
| Source A | `b63b7de6c7` | Outside trim for this pass. Expands the document API and adds a process-global per-root metadata cache with no eviction. The browser design owns search and its caching contract. |
| Source A | `df8f896565` | On main by stronger implementation. `e5a66ddb69` removes unsupported controls and asserts their absence, while this version documents a queued placeholder. |
| Source A | `966163bcda` | Outside trim. Promotes the July contradiction ledger and route-neutral evaluation design since superseded by the December scope cut. |
| Source A | `8d536efb61` | Missing and wanted as an independent dependency candidate. 0.17.5 includes upstream trust-dialog and keyboard handling. Revalidate the current Go module graph and Fizeau public contract before changing the pin. |
| Source A | `cb5946f173` | Missing and wanted. Both command paths dropped the duration and explicit-zero bit before constructing the worker runtime. Adapted the fix and both tests in `34aa7c39be`. |
| Source A | `8849124d94` | Mixed. Main bounds retries inside the attempt and preserves large-deletion cases. Parking after exhausted pre-land empty reviews and additional failed gate outcomes is still missing. Port using typed outcomes and test watch-mode reclaim and evidence on a build host. |
| Source A | `8367399c7b` | Additional merge resolution. Artifact behavior is on main. The resolution also keeps the stranded Fizeau 0.17.5 and associated dependency selections, so it belongs to the separate module upgrade. |
| Source B | `c1b268a3da` | On main. `684fe83ecf` adds timing and headroom. |
| Source B | `48bdc1bf01` | Missing and wanted in docs. Removed templates examples in `15f07a1db3`; left the standalone lint package out. |
| Source B | `0023c46bed` | On main. `3a80c02b1c` implements inode high-water cleanup. |
| Source B | `07414010dc` | Missing and wanted. Ported doctor and manifest support with tests in `34aa7c39be`. The follow-up in `e96e413711` checks requirements declared in the first readable manifest and stays silent when it declares none. It uses DDx, HELIX, and easel-skills as defaults only when no manifest can be read. |
| Source B | `9b2c5d5192` | Outside trim as a separate lint package. Main already removed the phantom MCP examples in `a433cd4b6a`. |
| Source B | `ce4f7380cf` | Missing and wanted in active command docs. Adapted README, developer and HELIX examples in `15f07a1db3`. The published replay workflow and its bundled copies still teach the unsupported `--no-merge` option. Follow-up is tracked by `tracker-edit-3c66977c`. |
| Source B | `d7e0f22bec` | Outside trim. Revives a CI gate for the pre-consolidation skill copies. |

## Tracker and GraphQL disposition

- Marketplace checking and isolated runner caches have implementation and tests. The tracker records how the marketplace defaults meet both `ddx-39b8b2fd` and FEAT-011. `ddx-20e2148b` remains open for direct checks of runner cache and home cleanup. `ddx-0b627962`, `ddx-47e54cc9`, and `ddx-5f4d0ab5` are provenance references from stranded history.
- §5.1 withdraws the seven unsupported query fields and both queued mutations from the schema, GraphQL dispatch, and resolver surface. Existing UI absence assertions remain, and mock mutation responses were removed. The supported `workerDispatch(kind: "work")` stays.
- `doc`, `docDeps`, `docDependents`, `docHistory`, `docDiff`, and `search` remain pending the browser design. Working `documents`, `documentByPath`, `docGraph`, their routes, and the docgraph package remain available.
- The checked-in GraphQL dispatch was updated directly using the stranded deletion as a reference because gqlgen needs compilation. Verify with the generator on the build host. Historical response types remain in the schema, and the old evaluation record read path stays within the existing scope.
- Trim steps 2–4 remain outside this pass. They cover federation and managed-node call sites plus evaluation record writing, the parallel update command, and execution ownership and cleanup consolidation.

## Heavy commands still to run

Use a standalone clone, Ubuntu 24.04, Go 1.27.5, Bun, Playwright Chromium and system dependencies, Git, make, and lefthook. Start with a private home, temp directory, and Go caches. Run commands serially with at most eight jobs. Reserve 10 minutes for a cold focused Go gate, 10–15 minutes for Playwright, and up to 30 minutes for the full Go gate.

```sh
ddx_verify_root=$(mktemp -d /tmp/ddx-verify.XXXXXX)
mkdir -p "$ddx_verify_root"/{home,tmp,config,data,cache,go-mod,go-build}
export HOME="$ddx_verify_root/home" TMPDIR="$ddx_verify_root/tmp"
export XDG_CONFIG_HOME="$ddx_verify_root/config" XDG_DATA_HOME="$ddx_verify_root/data"
export XDG_CACHE_HOME="$ddx_verify_root/cache"
export GOMODCACHE="$ddx_verify_root/go-mod" GOCACHE="$ddx_verify_root/go-build"
export GOMAXPROCS=8 GOFLAGS=-p=8

(cd cli/internal/server/graphql && go tool gqlgen generate)
git diff --exit-code -- cli/internal/server/graphql/{generated.go,models.go,resolver.go}
(cd cli/internal/server/frontend && bun install --frozen-lockfile && bun run build)
(cd cli && go test ./cmd ./internal/agent ./internal/registry ./internal/server ./internal/server/graphql \
  -run 'TestDoctor|Test.*PackageManifest|TestIsolatedTestHomeKeepsGoCache|TestRunLMStudioDispatchesThroughEmbeddedAgent|TestRunOpenRouterDispatchesThroughEmbeddedAgent|TestServerHealthProbe|TestServerOutage|TestExecuteBeadLoopReleasesServerUnavailable|TestWorkAttemptWallClock|TestTryAttemptWallClock|TestUnsupportedGraphQLFieldsAreAbsent|TestAdvertisedMutationsDoNotQueue|TestIntegration_FEAT008BackendOperations|TestGraphQLDoc' -count=1)
(cd cli/internal/server/frontend && bunx playwright install --with-deps chromium && \
  bunx playwright test e2e/a11y.spec.ts e2e/actions.spec.ts e2e/app.spec.ts e2e/artifacts.spec.ts \
  e2e/beads.spec.ts e2e/efficacy.spec.ts e2e/palette.spec.ts e2e/workers-single-pane.spec.ts --workers=8)

# After fixing focused failures and resolving the existing cascade test.
(cd cli/internal/server/frontend && bun run test:unit -- --run && \
  bun run test:e2e:functional --workers=8)
(cd cli && go test -race -cover -timeout 30m ./...)
LEFTHOOK_EXCLUDE=go-test lefthook run pre-commit --all-files

# Separate non-race timing objective for ddx-a819bece, with a new build cache.
ddx_cold_cache=$(mktemp -d "$TMPDIR/ddx-cold-cache.XXXXXX")
(cd cli && GOCACHE="$ddx_cold_cache" go test ./internal/agent/... -count=1 -timeout 600s)
```

If gqlgen reports a diff, review and commit its canonical output before running the gates. Validate focused results before closing beads. The release and the cascade decision from the previous review are still pending.

## Local queue gate on December 12

The run started from the December queue snapshot and used `da1e52ad49` as the main baseline. The full runs used Go 1.27.5, Bun 1.4.5, Node 24.24.0, and Playwright's pinned Chromium 147 on the Linux build host. Scratch stayed on disk. The final pass used a private disk-backed mount for `/tmp` so the browser fixtures could resolve their own project roots. Playwright used two workers and Go used four package jobs in the final pass.

| Gate | Initial result | Final result |
| --- | --- | --- |
| gqlgen | 50.16s, regenerated bindings differed | 2.94s, canonical output |
| Frontend build and bundle integrity | 28.66s build, integrity passed | 14.60s build, integrity passed |
| Svelte check | 15.65s, zero errors and 22 warnings | 8.40s, zero errors and 22 warnings |
| Vitest | 34.04s, 79 passed | 17.66s, 79 passed |
| Functional Playwright | 4m 47s, 251 passed, 10 skipped, 6 failed | 3m 38s, 255 passed, 10 skipped, 2 failed |
| Full Go race and coverage | 21m 9s, 62 packages passed, 5 failed, 1 had no tests | 17m 58s, 66 packages passed, 1 had no tests, and cmd failed one test |

A browser attempt that pointed TMPDIR directly inside the checkout selected the parent Git repository instead of the fixture. The corrected Playwright result above uses the private mount. The initial Go run also used CPU affinity, which made DDx count six host CPUs and triggered host-load backoff. The final job limits left host CPU detection intact.

### Fixes verified

The code split carries these gate fixes in `34aa7c39be`.

- Regenerated the trimmed GraphQL bindings and restored the unrelated ready-field complexity hooks.
- Moved the Go analyzers to the first checked x/tools release that decodes Go 1.27.5 export data.
- Decoded the GraphQL validation response before asserting its error code and field name.
- Gave the bead ID and wrapping actions separate header space with scoped styles.
- Isolated worker dispatch fixtures from host load backoff and stopped workers before releasing their test stubs.

The tracker split records the cascade follow-up `queue-411a1b59` as blocked pending a design decision.

### Main comparison and release decisions

The six focused Playwright cases on main took 1m 28s. Main reproduced US-085c, the truncated artifact template snapshot, and the bead header width matrix failure. The corrected branch passes both bead header cases, the scale fixture, and the provider endpoints timing test.

- US-085c fails at the same missing cascade checkbox on both refs. The assertion is intact. The detail route supplies zero children and the close API closes one bead. Opt-in closing of active direct children and the decision to release with this gap remain open under `queue-411a1b59`.
- The artifact snapshot produced byte-identical actual images and diffs on both refs under the local browser setup. The expected image and assertion are unchanged.
- The 1m 48s focused Go comparison on main reproduced both export-data analyzer errors and two worker intake timeouts. The Ctrl-C fixture timed out once during the focused comparison and is flaky under load. The worker fixture teardown on main also raced the service-stub reset. The old GraphQL unsupported-field test passed on main and the decoded replacement assertion passed on the branch.
- The staged hook passed its checks other than golangci-lint v2.13.2, whose importer cannot decode local Go 1.27.5 export data. With the workflow's declared Go 1.27.1 toolchain, v2.13.2 reported zero issues across the affected Go packages in 1m 14s.

### Pull request summary

This branch tidies the December bead queue, removes unsupported GraphQL fields and worker actions, and fixes worker deadline, health-check, and test isolation issues. The gate fixes restore analyzer compatibility, stabilize worker fixtures, and keep long bead IDs clear of the detail actions. The release still needs a decision on child-bead cascade behavior, and the local artifact snapshot mismatch reproduces on main.

The final Go run failed only `TestWork_CtrlC_ExitsCleanlyNoUsageNoRawError`, which is flaky under load. It timed out waiting for its executor to start. The later review saw both passes and timeouts on the branch and 18 passes in 18 runs on main. The assertion and deadline were retained.

## Fixture scratch cleanup after the queue gate

Go test processes now release their fixture roots on exit or a catchable interrupt. The agent test process also owns the roots of nested helpers that are intentionally killed. The browser fixture server builds one DDx executable for the run and shares it with the auxiliary servers. Its teardown removes the run directory.

| Focused workload | Before peak | After peak | DDx fixture folders left, before → after |
| --- | ---: | ---: | ---: |
| Go passing tests | 362 MiB | 352 MiB | 3 → 0 |
| Go intentional assertion failures | 303 MiB | 292 MiB | 2 → 0 |
| Playwright passing graph tests | 2,039 MiB | 135 MiB | 2 → 0 |
| Playwright intentional assertion failure | 1,188 MiB | 135 MiB | 2 → 0 |

Peak disk use was sampled every 0.3 seconds in disk-backed scratch. The baseline browser failure probe reused a warmed copy of the baseline build cache. The after runs used two Go package jobs. Both browser probes recorded two DDx builds before the cleanup and one afterward. The SIGTERM probe exited with status 143 after test setup and left zero fixture folders. The server cache check and frontend type check passed. Verification used focused cases after the cleanup.

The separate provider tripwire cherry-pick `e80c333ede` passed its one targeted race-enabled `TestServerNeverSignalsProviderProcess` run in 11.35s.
