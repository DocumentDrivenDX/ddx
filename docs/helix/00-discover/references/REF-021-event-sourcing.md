---
ddx:
  authoring:
    home: repo
  id: REF-021
  status: published
id: REF-021
title: "Event Sourcing"
kind: reference
source_url: https://martinfowler.com/eaaDev/EventSourcing.html
source_author: Martin Fowler
accessed: 2026-05-01
summary: "Architectural pattern that records all state changes as an immutable, ordered event log; current state is a derived projection rebuildable at any time."
tags: [architecture, event-sourcing, foundational]
---

# Fowler — Event Sourcing

Reference for treating state as a replayable log of immutable events. Backs DDx's bead-update model and execution-evidence trail: the log is the truth; everything else is a projection.


<!-- HELIX v0.26.0 required sections. The body above remains the record. -->

## Source

https://martinfowler.com/eaaDev/EventSourcing.html

## Summary

Architectural pattern that records all state changes as an immutable, ordered event log; current state is a derived projection rebuildable at any time.

## Relevant Findings

The findings are the body above. Only the points already written there inform DDx.

## HELIX Usage

This reference informs framing. It does not change the PRD.

## Authority Boundary

This reference does not decide product scope, command names, or acceptance criteria.
