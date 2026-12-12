# DDx — Document-Driven Development eXperience

[![CI](https://github.com/DocumentDrivenDX/ddx/actions/workflows/ci.yml/badge.svg)](https://github.com/DocumentDrivenDX/ddx/actions/workflows/ci.yml)
[![Go Version](https://img.shields.io/github/go-mod/go-version/DocumentDrivenDX/ddx?filename=cli/go.mod)](https://github.com/DocumentDrivenDX/ddx)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

> Documents drive the agents. DDx drives the documents.

[Watch the document quickstart](https://DocumentDrivenDX.github.io/ddx/docs/getting-started/).

## Quick Start

```bash
# Install DDx
curl -fsSL https://raw.githubusercontent.com/DocumentDrivenDX/ddx/main/install.sh | bash

# Install agent-facing DDx skills (marketplace)
npx claude-plugins install @DocumentDrivenDX/ddx-library/ddx

# Initialize your project
cd your-project
ddx init

# Install HELIX workflow plugin (project package)
ddx plugin install helix

# Explore
ddx doctor
ddx persona list
ddx doc validate
ddx doc browse
```

## Upgrading from a release with the server

Remove any installed DDx background service to stop its automatic restarts.
Before upgrading, run `ddx server uninstall` with the old binary. After upgrading,
use the steps for your platform.

**macOS**

```bash
launchctl bootout "gui/$(id -u)/com.documentdrivendx.ddx-server"
rm -f "$HOME/Library/LaunchAgents/com.documentdrivendx.ddx-server.plist"
```

**Linux**

```bash
systemctl --user disable --now ddx-server.service
rm -f "$HOME/.config/systemd/user/ddx-server.service"
systemctl --user daemon-reload
```

If the host has `.ddx/tsnet`, remove its node from your network as well.
Browse documents with `ddx doc browse` and run agents directly.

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
| `ddx plugin install <name>` | Install a workflow plugin |
| `ddx doctor` | Validate installation health |
| [Prose quality support](docs/prose-quality.md) | Guidance for `ddx doc prose --changed` and prose config |
| `ddx bead create/list/ready` | Track work items |
| `ddx metric list/show/validate/run/history/compare/trend` | Inspect metric artifacts and run history |
| `ddx doc validate` | Check the document graph |
| `ddx doc browse` | Open the document browser |
| `ddx log` | View history |
| `ddx persona bind` | Assign personas to roles |

## Ecosystem

```
Workflow tools (HELIX, etc.)  →  opinionated practices
DDx (this project)            →  document infrastructure
AI agents (Claude, etc.)      →  consume docs, produce code
```

## License

MIT. See [LICENSE](LICENSE).
