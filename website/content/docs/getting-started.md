---
title: Getting Started
weight: 1
prev: /docs
next: /docs/concepts
---

Install DDx, initialize a project and inspect its document graph.

{{< asciinema src="07-quickstart" cols="100" rows="30" >}}

## Install

Run the install script to set up DDx globally:

```bash
curl -fsSL https://raw.githubusercontent.com/DocumentDrivenDX/ddx/main/install.sh | bash
```

This installs the `ddx` CLI binary to `~/.local/bin/ddx`. Nothing else is
written under `~/` by the binary installer.

### Agent-facing skills (marketplace)

Install the DDx Library skills through the plugin marketplace so coding
agents discover the `ddx` skill outside a single repository:

```bash
npx claude-plugins install @DocumentDrivenDX/ddx-library/ddx
```

Claude Code's native flow is equivalent:

```text
/plugin marketplace add DocumentDrivenDX/ddx-library
/plugin install ddx@ddx-library
```

Do not use the removed top-level install / installed / uninstall verbs for
skills or plugins.

Verify the installation:

```bash
ddx version
ddx doctor
```

## Initialize a Project

In your project directory, run:

```bash
ddx init
```

This creates:
- `.ddx/` - DDx configuration and project-local plugin tree
- `.agents/skills/` and `.claude/skills/` - copied skill files for
  coding agents (real files, no symlinks)

## Install HELIX Workflow

```bash
ddx plugin install helix
```

This installs the HELIX **project package** to `.ddx/plugins/helix/` and
copies its skills into the project's `.agents/skills/` and `.claude/skills/`
trees. Agent-facing DDx skills themselves still come from the marketplace
path above, not from a top-level install command.

## Inspect the document graph

Add a `ddx.id` to each document and list its upstream documents under
`ddx.depends_on` in YAML frontmatter. Then run:

```bash
ddx doc validate
ddx doc graph
ddx doc browse
```

## Update

Check for updates:

```bash
ddx update --check     # Check all
ddx update ddx         # Update DDx CLI
ddx update helix      # Update HELIX plugin
```

## Next Steps

- [Operator Loop](../concepts/operator-loop/) — the DDx Plan -> Execute ->
  Measure -> Adapt model
- [CLI reference](../cli) — all commands
- [Ecosystem](../ecosystem) — how DDx fits with HELIX and other tools
- [Creating plugins](../plugins) — add your own workflow to the registry
