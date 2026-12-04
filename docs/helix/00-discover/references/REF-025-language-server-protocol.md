---
ddx:
  authoring:
    home: repo
  id: REF-025
  status: published
id: REF-025
title: "Language Server Protocol (LSP)"
kind: reference
source_url: https://microsoft.github.io/language-server-protocol/
source_organization: Microsoft
accessed: 2026-05-01
summary: "Open protocol that decouples editors from language tooling: m editors × n languages collapses to m + n integrations via a shared JSON-RPC contract."
tags: [protocols, integration, foundational, tooling]
---

# Language Server Protocol

Canonical example of collapsing an m×n integration matrix to m+n via a stable contract. Cited to motivate DDx's contract-first surfaces (bead JSONL, agent harness contract, MCP) — keep the protocol stable, swap implementations freely.


<!-- HELIX v0.26.0 required sections. The body above remains the record. -->

## Source

https://microsoft.github.io/language-server-protocol/

## Summary

Open protocol that decouples editors from language tooling: m editors × n languages collapses to m + n integrations via a shared JSON-RPC contract.

## Relevant Findings

The findings are the body above. Only the points already written there inform DDx.

## HELIX Usage

This reference informs framing. It does not change the PRD.

## Authority Boundary

This reference does not decide product scope, command names, or acceptance criteria.
