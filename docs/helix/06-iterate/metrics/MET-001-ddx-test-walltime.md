---
ddx:
  authoring:
    home: repo
  id: MET-001
  depends_on:
    - FEAT-010
    - SD-005
metric:
  schema_version: 1
  unit: ms
  direction: lower-is-better
  goal: 250
  source: exec
  scope: per-attempt
---
# Metric: ddx test wall time

## What this measures

Wall-clock duration of `cd cli && go test ./...` on the reference runner,
as proposed for the `exec-ddx-test-walltime` execution definition. Excludes
build cache warm-up and post-test artifact upload. The value is the
wall-time delta between the runner reporting "test phase started" and
"test phase ended"; it does not include the Go build step that precedes
the test phase.

## Why it matters

Test wall time is the inner-loop cost of every contributor change. It
governs how often developers run the full suite locally and how long CI
holds up a merge. Slow test runs delay the FEAT-010 execution feedback loop and the contributor workflow described in SD-005.

## How it would be observed

The proposed `exec-ddx-test-walltime@1` definition would run the suite and emit
`result.metric.value` in milliseconds. The definition has no recorded
observations. The implemented package timing check is a separate measurement.

## Goal

The metric block retains the historical goal. The former 400 ms budget was removed because no gate reads MET-001.

<!-- HELIX v0.26.0 required sections. The body above remains the record. -->

## Name

Metric: ddx test wall time

## Description

The description is the "What this measures" section above.

## Unit

ms, as recorded in the metric block.

## Direction

lower-is-better. Lower means a smaller number is better.

## Command

No observation is recorded for this definition, so there is no last-verified date. The intended command for wall time is `cd cli && go test ./...`. The metric block records a historical target.
