---
ddx:
  id: feature-registry
  authoring:
    home: repo
  depends_on:
    - helix.prd
---
# Feature Registry

**Last Updated**: 2026-12-12

Standards: HELIX v0.26.0 feature-registry template. Priority on a spec is
P0, P1, or P2. Disposition (active, demoted, deferred) is this registry plus
the spec status line. PRD 4.4.0 owns the `FR-n` each active or demoted
feature covers.

## Active Features

| ID | Name | Description | Priority | Owner | Source | Updated |
|----|------|-------------|----------|-------|--------|---------|
| FEAT-001 | CLI | Local operator surface | P0 | DDx Team | FR-1 | 2026-12-03 |
| FEAT-004 | Beads | Local work-item tracker | P0 | DDx Team | FR-2 | 2026-12-03 |
| FEAT-005 | Artifacts | Identity, including sidecars | P0 | DDx Team | FR-3 | 2026-12-03 |
| FEAT-006 | Fizeau consumer | One session request and the public outcome | P0 | DDx Team | FR-4 | 2026-12-03 |
| FEAT-007 | Doc graph | Relationships and staleness | P0 | DDx Team | FR-5 | 2026-12-03 |
| FEAT-010 | Task execution | `run`, `try`, and `work` | P0 | DDx Team | FR-6 | 2026-12-03 |
| FEAT-011 | Skills | One project-local `ddx` skill | P0 | DDx Team | FR-7 | 2026-12-03 |
| FEAT-012 | Git | History and managed-file commits | P0 | DDx Team | FR-8 | 2026-12-03 |
| FEAT-014 | Usage | Store Fizeau-reported usage and cost | P1 | DDx Team | FR-9 | 2026-12-03 |
| FEAT-015 | Install | Binary upgrade, init, project-local plugin install | P0 | DDx Team | FR-10 | 2026-12-03 |
| FEAT-016 | Process metrics | Read-only `ddx metrics` | P1 | DDx Team | FR-11 | 2026-12-03 |
| FEAT-022 | Evidence caps | Size limits with a lint | P0 | DDx Team | FR-12 | 2026-12-03 |
| FEAT-023 | Sync | Managed-file allowlist sync | P1 | DDx Team | FR-13 | 2026-12-03 |
| FEAT-027 | Prose | `ddx doc prose` | P1 | DDx Team | FR-14 | 2026-12-03 |
| FEAT-030 | Document browser | Read-only one-project browser over a rebuildable graph index | P1 | DDx Team | FR-19 to FR-23 | 2026-12-12 |

## Product Lifecycle

PRD 4.4.0 (2026-12-03) cut the active product down to the local CLI. PRD 4.5.0
(2026-12-12) added the read-only document browser (FEAT-030); FEAT-002 and
FEAT-008 stay demoted except for the document endpoints and pages FEAT-030
owns. Demoted
features stay specified and are not current acceptance criteria. Deferred
features are not acceptance criteria. Implementation progress belongs in
AR-2026-12-03, not in this table.

## Feature Dependencies

| Feature | Depends On | Type | Notes |
|---------|------------|------|-------|
| FEAT-006 | Fizeau CONTRACT-003 | Required | Session runtime is upstream |
| FEAT-010 | FEAT-004, FEAT-006 | Required | Attempts need beads and a session boundary |
| FEAT-007 | FEAT-005 | Required | The graph reads artifact identity |
| FEAT-011 | FEAT-001 | Required | The skill guides the CLI |
| FEAT-014 | FEAT-006 | Required | Usage comes from the Fizeau result |
| FEAT-016 | FEAT-004, FEAT-014 | Required | Reports read beads and stored usage |
| FEAT-023 | FEAT-004 | Required | Sync includes the tracker allowlist |
| FEAT-030 | FEAT-007, FEAT-012, FEAT-002, FEAT-008 | Required | Graph parser, git history, and the existing server and page shells |

## Relevant References

- `docs/helix/01-frame/prd.md` — FR-1 through FR-23
- `docs/helix/00-discover/product-vision.md` — vision 2.5.0
- `docs/helix/06-iterate/alignment-reviews/AR-2026-12-03-feature-trim.md`

## Feature Categories

### Local product
- FEAT-001: CLI
- FEAT-004: Beads
- FEAT-005: Artifacts
- FEAT-006: Fizeau consumer
- FEAT-007: Doc graph
- FEAT-010: Task execution
- FEAT-011: Skills
- FEAT-012: Git
- FEAT-014: Usage
- FEAT-015: Install
- FEAT-016: Process metrics
- FEAT-022: Evidence caps
- FEAT-023: Sync
- FEAT-027: Prose
- FEAT-030: Document browser

### Demoted
- FEAT-002: Server
- FEAT-003: Website
- FEAT-008: Web UI
- FEAT-020: Server node state

## ID Rules

1. Sequential numbering: FEAT-XXX (zero-padded 3 digits)
2. Never reuse IDs, even for cancelled features
3. Do not encode category or priority into the ID
4. Keep full behavior in Feature Specifications, not in this registry

FEAT-017 was withdrawn earlier. The id stays unused.

## Deprecated Features

| ID | Name | Status | Reason | Date |
|----|------|--------|--------|------|
| FEAT-009 | Online registry | Deferred | Install of a known plugin stays on FEAT-015 | 2026-12-03 |
| FEAT-013 | Multi-agent coordination | Deferred | Claims and locks stay on FEAT-004 and FEAT-010 | 2026-12-03 |
| FEAT-017 | Adversarial review | Cancelled | Skill composition, not a feature | 2026-07-13 |
| FEAT-018 | Plugin API stability | Deferred | No compatibility promise while install is still moving | 2026-12-03 |
| FEAT-019 | Evaluation UX | Deferred | Compare, replay, and benchmark stay skills | 2026-12-03 |
| FEAT-021 | Multi-node dashboard | Deferred | Not part of the local CLI | 2026-12-03 |
| FEAT-026 | Federation | Deferred | Not part of the local CLI | 2026-12-03 |
| FEAT-028 | Storage abstractions | Deferred | Files in git are the store | 2026-12-03 |
| FEAT-029 | Managed nodes | Deferred | Not part of the local CLI | 2026-12-03 |

## Metrics

This registry does not store numeric goals. Read-only process metrics
belong to FEAT-016. Definitions live under `docs/helix/06-iterate/metrics/`.
