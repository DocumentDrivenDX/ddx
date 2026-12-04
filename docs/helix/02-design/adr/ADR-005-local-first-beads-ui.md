---
ddx:
  authoring:
    home: repo
  id: ADR-005
  depends_on:
    - FEAT-008
    - FEAT-004
    - ADR-002
---
# ADR-005: Local-First Client-Side Data Layer for Beads UI

**Status:** Superseded by ADR-002 v2 (2026-04-14)
**Date:** 2026-04-04
**Revised:** 2026-04-07

This ADR is superseded by the SvelteKit + graphql-request stack decision recorded in ADR-002 (revised 2026-04-14). The client-side MiniSearch approach described here was a workaround for the absence of server-side pagination; the migration to GraphQL with Relay-style cursor connections (introduced in ADR-002 v2) solves this at the schema level, making a full client-side data load unnecessary. This file is retained as a historical record.


<!-- HELIX v0.26.0 required sections. The body above remains the record. -->

## Problem

The problem is the context already written in this ADR. This heading names that context for HELIX v0.26.0. It does not add a new problem.

## Decision

The decision is the status and the body above. This heading names that record. It does not add a new choice.

## Why We Chose This

The reason is the decision already recorded above. Where this ADR lists rejected options, those are the alternatives that lost.

## Consequences

The consequences are the effects already described in the body. This heading names that record. It does not add a new effect.
