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
P0, P1, or P2. Disposition (active, demoted, deferred, retired) is this registry
plus the spec status line. PRD 5.0.0 owns the `FR-n` each active or demoted
feature covers.

## Active Features

| ID | Name | Description | Priority | Owner | Source | Updated |
|----|------|-------------|----------|-------|--------|---------|
| FEAT-001 | CLI | Local operator surface | P0 | DDx Team | FR-1 | 2026-12-12 |
| FEAT-005 | Artifacts | Identity, including sidecars | P0 | DDx Team | FR-3 | 2026-12-03 |
| FEAT-007 | Doc graph | Relationships and staleness | P0 | DDx Team | FR-5 | 2026-12-03 |
| FEAT-011 | Skills | One project-local `ddx` skill | P0 | DDx Team | FR-7 | 2026-12-03 |
| FEAT-012 | Document history | Reading history, differences and changes from git | P0 | DDx Team | FR-8 | 2026-12-12 |
| FEAT-015 | Install | Binary upgrade, init, project-local plugin install | P0 | DDx Team | FR-10 | 2026-12-03 |
| FEAT-027 | Prose | `ddx doc prose` | P1 | DDx Team | FR-14 | 2026-12-03 |
| FEAT-030 | Document browser | Read-only local document browser over a derived Truss index | P1 | DDx Team | FR-19 to FR-23 | 2026-12-12 |

## Product Lifecycle

PRD 5.0.0 (2026-12-12, ADR-031) made DDx a document tool. It retired the work loop,
the tracker, the server and everything around them. A retired feature's commands stay
in the binary until the pull request that deletes them merges, and its specification
becomes a stub in that pull request. Nobody adds to a retired feature. The order is in
`docs/helix/02-design/plan-2026-12-12-ddx-scope.md`.

## Feature Dependencies

| Feature | Depends On | Type | Notes |
|---------|------------|------|-------|
| FEAT-007 | FEAT-005 | Required | The graph reads artifact identity |
| FEAT-011 | FEAT-001 | Required | The skill guides the CLI |
| FEAT-030 | FEAT-007, FEAT-012 | Required | Graph parser and git history |

## Relevant References

- `docs/helix/01-frame/prd.md` — FR-1 through FR-23
- `docs/helix/00-discover/product-vision.md` — vision 3.0.0
- `docs/helix/02-design/adr/ADR-031-ddx-is-a-document-tool.md`

## Feature Categories

### Local product
- FEAT-001: CLI
- FEAT-005: Artifacts
- FEAT-007: Doc graph
- FEAT-011: Skills
- FEAT-012: Document history
- FEAT-015: Install
- FEAT-027: Prose
- FEAT-030: Document browser

### Demoted
- FEAT-003: Website

## ID Rules

1. Sequential numbering: FEAT-XXX (zero-padded 3 digits)
2. Never reuse IDs, even for cancelled features
3. Do not encode category or priority into the ID
4. Keep full behavior in Feature Specifications, not in this registry

FEAT-017 was withdrawn earlier. The id stays unused.

## Retired Features

Retired on 2026-12-12 by ADR-031. The last column is the pull request in the scope
plan that deletes the code and turns the specification into a stub.

| ID | Name | Requirement | Deleted in |
|----|------|-------------|------------|
| FEAT-002 | Server | FR-15 | E |
| FEAT-004 | Beads | FR-2 | G |
| FEAT-006 | Fizeau consumer | FR-4 | F |
| FEAT-008 | Web UI | FR-17 | E |
| FEAT-010 | Task execution | FR-6 | E |
| FEAT-013 | Multi-agent coordination | none | E |
| FEAT-014 | Usage | FR-9 | F |
| FEAT-016 | Process metrics | FR-11 | F |
| FEAT-019 | Evaluation UX | none | F |
| FEAT-020 | Server node state | FR-18 | E |
| FEAT-021 | Multi-node dashboard | none | E |
| FEAT-022 | Evidence caps | FR-12 | F |
| FEAT-023 | Sync | FR-13 | F |
| FEAT-026 | Federation | none | E |
| FEAT-028 | Storage abstractions | none | G |
| FEAT-029 | Managed nodes | none | E |

## Deprecated Features

| ID | Name | Status | Reason | Date |
|----|------|--------|--------|------|
| FEAT-009 | Online registry | Deferred | Install of a known plugin stays on FEAT-015 | 2026-12-03 |
| FEAT-017 | Adversarial review | Cancelled | Skill composition, not a feature | 2026-07-13 |
| FEAT-018 | Plugin API stability | Deferred | No compatibility promise while install is still moving | 2026-12-03 |

## Metrics

This registry does not store numeric goals.
