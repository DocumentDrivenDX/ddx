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

The installer puts `ddx` in `~/.local/bin/`, installs shell completions,
and adds the binary directory to your shell’s PATH in its startup file.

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

Verify the installation:

```bash
ddx version
ddx doctor
```

## Initialize a Project

Start a new Git project with these commands. In an existing Git repository,
run only `ddx init` from its root.

```bash
mkdir -p your-project
cd your-project
git init
ddx init
```

On a new project, this writes `.ddx/config.yaml`, `.ddx/versions.yaml`,
`.gitignore`, and `AGENTS.md`. Install the plugin in the next step to add
the project’s personas and skills.

## Install personas

```sh
ddx plugin install ddx
ddx persona list
```

## Inspect the document graph

Create a sample document, then inspect the graph.

```bash
mkdir -p docs
cat > docs/guide.md <<'EOF'
---
ddx:
  id: guide
---
# Guide
EOF

ddx doc validate
ddx doc graph
ddx doc browse
```

The document browser keeps its graph in the Truss store carried inside the DDx
binary. It starts on Linux (amd64, arm64) and Apple-silicon Macs running as a
non-root user; on Windows, Intel Macs and root sessions `ddx doc browse` stops
with the reason while every other command above works unchanged.

## Update

Check for updates:

```bash
ddx update --check     # Check all
ddx upgrade            # Update the DDx binary
ddx update helix      # Update HELIX plugin
```

## Next Steps

- [Review after changes](../concepts/operator-loop/)
- [CLI reference](../cli) — all commands
- [Ecosystem](../ecosystem) — how DDx fits with HELIX and other tools
- [Creating plugins](../plugins) — add your own workflow to the registry
