---
ddx:
  authoring:
    home: repo
  id: TP-004
  depends_on:
    - FEAT-004
    - SD-004
    - TD-004
    - TD-027
---
# Test Plan: Bead Claims and Execution Evidence

## Scope

Validate the assignee-aware claim contract (specified in TD-027 §12 after the
2026-05-11 consolidation; previously in TD-004) and the append-only execution
evidence trail stored in `Extra["events"]` for `ddx bead` (specified in TD-004,
with the controlled `kind` vocabulary in TD-027 §13).

## Test Cases

### Claim Behavior

- `TestBeadClaimUsesExplicitAssignee`
- `TestBeadClaimFallsBackToCallerIdentity`
- `TestBeadClaimFallsBackToDefaultIdentity`
- `TestBeadUnclaimClearsClaimMetadata`
- `TestBeadClaimDoesNotDropUnknownFields`

### Evidence Behavior

- `TestBeadEvidenceAppendPreservesOrder`
- `TestBeadEvidenceAppendStoresActorAndTimestamp`
- `TestBeadEvidenceAppendAtomicWithConcurrentWriters`
- `TestBeadShowJSONIncludesEvidenceHistory`
- `TestBeadListIgnoresEvidenceForQueueSemantics`

### Compatibility

- `TestLegacyNotesRoundTripsWithEvents`
- `TestImportPreservesEventsAndUnknownFields`

### Fixtures

- `cli/internal/bead/testdata/legacy-notes.jsonl`
- `cli/internal/bead/testdata/evidence-history.jsonl`
- `cli/internal/bead/testdata/concurrent-append.jsonl`

## Exit Criteria

- All claim and evidence tests pass in `go test ./internal/bead ./cmd`.
- Concurrent append tests leave valid JSONL and preserve ordering.
- `show --json` and the server payloads include `Extra["events"]` without
  flattening or dropping entries.

## Notes

There is no separate automated `docs/helix/03-test` runtime layer in the
repository today, so this plan documents the intended test surface directly in
the artifact stack for traceability.


<!-- HELIX v0.26.0 required sections. The body above remains the record. -->

## Strategy

The strategy is the test approach already written above.

## Framework Selection Cost

Use the Go test tool already in this repository (`cd cli && go test`). This plan does not add a second test framework.

## Critical Paths (P0)

The P0 paths are the cases already called out in the body. Where the body does not rank them, the governing feature's acceptance criteria are the P0 set.

## Acceptance Criteria Layer Allocation

Allocate each acceptance criterion to the Go test or the command already named in the body.
