---
ddx:
  authoring:
    home: repo
  id: MET-001
  depends_on:
    - ADR-031
---
# Metric: ddx test wall time

The Test Timing job runs `go test -json -race -cover -timeout 30m ./...` and
publishes the JSON and package timing summary as workflow artifacts. Locally,
measure the elapsed time of `cd cli && go test ./...`. Report the runner,
cache state and test flags alongside the result.

The proposed DDx execution definition and historical target are available in
Git history. The measurements are collected by the Go test workflow.
