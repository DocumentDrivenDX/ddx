# DDx — Document-Driven Development eXperience

[![CI](https://github.com/DocumentDrivenDX/ddx/actions/workflows/ci.yml/badge.svg)](https://github.com/DocumentDrivenDX/ddx/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/DocumentDrivenDX/ddx?filename=cli/go.mod)](https://github.com/DocumentDrivenDX/ddx)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

DDx keeps a project’s documents, their links, and its personas in order.
Use the document browser to explore the project and see which documents need review.

[Watch the document quickstart](https://DocumentDrivenDX.github.io/ddx/docs/getting-started/).

## Quick Start

```bash
# Install DDx
curl -fsSL https://raw.githubusercontent.com/DocumentDrivenDX/ddx/main/install.sh | bash

# Install agent-facing DDx skills (marketplace)
npx claude-plugins install @DocumentDrivenDX/ddx-library/ddx

# Initialize a new project
mkdir -p your-project
cd your-project
git init
ddx init

# Install the default personas and project resources
ddx plugin install ddx

# Add a document
mkdir -p docs
cat > docs/guide.md <<'EOF'
---
ddx:
  id: guide
---
# Guide
EOF

# Explore
ddx doctor
ddx persona list
ddx doc validate
ddx doc graph
ddx doc browse
```

## Upgrade notes

See the [upgrade notes](CHANGELOG.md#upgrade-notes-for-the-document-tool-release) for installation and data guidance.

## Development

### Local Install

The canonical local binary is `${HOME}/.local/bin/ddx`. Use the installer for
all local deployments:

```bash
make build
./install.sh --from-build
```

`make install` runs the same installer path after building. Avoid copying DDx
to other PATH directories by hand; add an installer mode when a different
deployment source is needed. Use `./install.sh --from-build --no-shell --prefix
"$TMPDIR/ddx-install-test"` for throwaway installer checks.

### Build and Test CLI

```bash
cd cli
make build    # Build the CLI and browser
make test     # Run all tests
```

### Document Browser Development

```bash
make -C cli build
cd cli/internal/docbrowser/web
bun install --frozen-lockfile
bun run test:unit -- --run
bunx playwright install chromium
DDX_BROWSER_ORDINARY_BINARY="$PWD/../../../build/ddx" bun run test:e2e --grep-invert '\(Truss\)'
```

## Key Commands

| Command | What it does |
|---------|-------------|
| `ddx init` | Initialize document library |
| `ddx plugin install <name>` | Install project resources |
| `ddx doctor` | Validate installation health |
| [Prose quality support](docs/prose-quality.md) | Guidance for `ddx doc prose --changed` and prose config |
| `ddx doc validate` | Check the document graph |
| `ddx doc browse` | Open the document browser; runs on Linux (amd64/arm64) and Apple-silicon Macs as a non-root user |
| `ddx doc history/diff/changed` | Inspect document history and changes |
| `ddx persona bind` | Assign personas to roles |

## Ecosystem

```
Workflow tools (HELIX, etc.)  →  opinionated practices
DDx (this project)            →  document infrastructure
AI agents (Claude, etc.)      →  consume docs, produce code
```

## License

MIT. See [LICENSE](LICENSE).
