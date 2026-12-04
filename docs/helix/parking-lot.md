---
ddx:
  id: parking-lot
  authoring:
    home: repo
  depends_on:
    - helix.prd
---
# Parking Lot

**Last Updated**: 2026-12-03

## Purpose

This list holds deferred product ideas that stay visible and stay out of
the active acceptance criteria.

## Policy

An item here is not scheduled work. It returns only when its revisit
trigger is true and the operator accepts it into the PRD. Demoted
server, website, and UI work is listed in the feature registry, not here.

**Source**: PRD 4.4.0 and the feature registry.

**Revisit Trigger**: the operator asks to expand past the local CLI, and
the CLI contract in FEAT-001 is the one operators use.

## Deferred Future Items

| Item | Record | Why it waits |
|------|--------|----------------|
| Online plugin registry | FEAT-009 | `ddx plugin install` of a known project-local plugin is enough |
| Multi-agent coordination feature | FEAT-013 | Claims and locks on FEAT-004 and FEAT-010 cover one machine |
| Plugin compatibility promise | FEAT-018 | The install surface is still moving |
| Evaluation product in Go or the server | FEAT-019 | Compare, replay, and benchmark stay skills |
| Multi-node dashboard | FEAT-021 | The active product is one local CLI |
| Federation | FEAT-026 | No hub or spoke in the active product |
| Non-local storage backends | FEAT-028 | Files in git are the store |
| Managed-node remote control | FEAT-029 | No remote control plane in the active product |
| `ddx runs`, `ddx tries`, `ddx work workers` | FEAT-001, FEAT-010 | Attempt evidence stays in `.ddx/executions/<attempt-id>/` |
| Epic branches `ddx/epics/<epic-id>` | FEAT-012 | Epic landing is a workflow concern |
