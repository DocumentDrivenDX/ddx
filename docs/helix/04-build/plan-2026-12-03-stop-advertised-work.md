---
ddx:
  id: plan-2026-12-03-stop-advertised-work
  authoring:
    home: repo
  depends_on:
    - helix.prd
    - FEAT-001
    - FEAT-008
    - AR-2026-12-03
---
# Build Plan

## Scope

Stop the server and its UI from offering work that does not run.

**Governing Artifacts**:
- `docs/helix/01-frame/prd.md` (4.4.0)
- `docs/helix/01-frame/features/FEAT-001-cli.md`
- `docs/helix/01-frame/features/FEAT-008-web-ui.md`
- `docs/helix/06-iterate/alignment-reviews/AR-2026-12-03-feature-trim.md` §5 item 1

In scope:
- GraphQL queries that panic (`beadDepTree`, `docDeps`, `docDependents`, `docHistory`, `docDiff`, `doc`, `search`, `health`, `ready`, `metricsSummary`, `metricsCost`, `metricsCycleTime`, `metricsRework`) return an error.
- `workerDispatch` kinds `realign-specs` and `run-checks` return an error.
- `comparisonDispatch` returns an error and writes no record.
- `artifactRegenerate` returns an error and writes no record, after the existing not-found and missing-metadata checks.
- The project page, efficacy page, and artifact page no longer show those actions.

Out of scope:
- Deleting `ddx update`. FEAT-001 names `ddx plugin upgrade` as the replacement, and that command is not registered. The working refresh stays until that command exists.
- Deleting `cli/internal/federation` and the managed-node routes. They are called from the server, and this plan does not invent a replacement host.
- Replacing `cli/internal/agent` with one execution package.
- Changing the bead store format.
- Adding `ddx runs`.

## Shared Constraints

- A field that remains in the schema must not panic and must not persist `state: queued` for work that nothing executes.
- `workerDispatch` kind `work` still calls the configured dispatcher.
- Plugin install, persona bind, and bead close stay as they are.

## Implementation Slices

| Slice | Story / Area | Governing Artifacts | Depends On | Validation Gate | Notes |
|-------|---------------|---------------------|------------|-----------------|-------|
| B-001 | Unimplemented queries return an error | FEAT-008, AR §5.1 | None | `cd cli && go test ./internal/server/graphql/ -run 'TestUnimplemented|TestIntegration_FEAT008' -count=1` | Stops the panic |
| B-002 | Fake mutations do not queue | FEAT-008, FEAT-019 | B-001 | same package tests for artifact regenerate and FEAT-008 | No JSON record |
| B-003 | UI drops the fake actions | FEAT-008 | B-002 | the same Go tests, plus the edited Playwright specs no longer require the removed buttons | Drain queue stays |

## Execution Contract

The operator asked for this plan to be broken down and executed to its exit criteria. Token use for this session is unknown. There is no separate spending ceiling. Verification is the Go test gate in the slices. Federation removal, `ddx update` removal, and the agent-package consolidation are not slices of this plan.

## Continuation Evidence

B-001, B-002, and B-003 are done. `cd cli && go test ./internal/server/graphql/ -count=1 -run 'TestUnimplementedQueryReturnsError|TestAdvertisedMutationsDoNotQueue|TestArtifactRegenerate_RefusesWithoutWriting|TestArtifactRegenerate_ArtifactNotFound|TestIntegration_FEAT008BackendOperations'` passed. No remaining slice in this plan.

## Validation Plan

- [x] The named Go tests pass
- [x] No new `panic("not implemented")` in `resolver.go`
- [x] The three UI pages no longer render the removed actions
- [x] This plan's exit boxes are checked only after that evidence exists

## Risks and Rollbacks

| Risk | Impact | Response | Rollback |
|------|--------|----------|----------|
| A client still sends `comparisonDispatch` | Medium | The field returns an error and writes nothing | Restore the resolver body from git |
| Drain queue regresses | High | Leave kind `work` on the real dispatcher | Revert the project page action list |

## Exit Criteria

- [x] Unimplemented query resolvers return an error instead of panicking
- [x] `realign-specs`, `run-checks`, `comparisonDispatch`, and `artifactRegenerate` do not report `queued` and do not write a record
- [x] The project, efficacy, and artifact pages do not offer those actions
- [x] `cd cli && go test ./internal/server/graphql/ -count=1` passes for the touched tests
