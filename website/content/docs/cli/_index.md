---
title: CLI Reference
weight: 3
# hand-curated; do not auto-regenerate
# This page mirrors the CLI Command Overview in CLAUDE.md. The auto-generated
# per-command pages live under /docs/cli/commands/ and are regenerated from the
# Cobra command tree — this index is maintained by hand and must not be
# overwritten by that regeneration process.
---

<!-- hand-curated; do not auto-regenerate -->

This is a curated, noun-verb tour of the `ddx` CLI. For the full
auto-generated reference — one page per command with every flag and
subcommand — see the [Complete command reference](/docs/cli/commands/).

## Core

Lifecycle and health of a DDx-enabled project.

```bash
ddx init              # Initialize DDx in a project
ddx doctor            # Check installation health and diagnose issues
ddx upgrade           # Upgrade DDx binary to latest release version
ddx update            # Update toolkit resources from master repository
ddx version           # Show the installed version
```

## Documents

```bash
ddx doc validate
ddx doc graph
ddx doc changed
ddx doc browse
```

## Resource Commands

Browse and apply the document-library resources DDx ships and syncs.

```bash
ddx prompts list
ddx prompts show <name>

ddx persona list
ddx persona show <name>
ddx persona bind <role> <persona>
```

## Embedded Utilities

Utilities that ship inside the `ddx` binary so projects don't need extra
tooling on PATH.

```bash
ddx jq <filter> [file...]   # embedded jq processor (via gojq)
```

## Global Flags

| Flag | Description |
|------|------------|
| `-v` | Verbose output |
| `--config` | Config file path |
| `--help` | Show help |

For every command, subcommand, and flag, see the
[Complete command reference](/docs/cli/commands/).
