# CLAUDE.md

Developer guidance for DDx command-line interface and frontend development.

## Development Commands

### Frontend Development (SvelteKit)

The web UI is a SvelteKit application built with Bun:

```bash
# Install dependencies and start dev server
cd cli/internal/server/frontend && bun install && bun run dev

# Run unit tests
bun run test

# Run e2e tests with Playwright
bun run test:e2e
```

Frontend build output is embedded into the Go binary.

### CLI Development

```bash
cd cli
make dev      # Start Go development server with air
make test     # Run Go tests
```

## Persona System

DDx personas are project-scoped bindings layered over the skill install
topology, not home-directory state.

- The role-to-persona map lives in `.ddx/config.yaml` under
  `persona_bindings`.
- The default `ddx` package resolves project-local installs first,
  then the global fallback under `${XDG_DATA_HOME}/ddx/global/plugins/ddx`,
  then the baked-in default package.
- The agent-facing skill outputs live in the project-local
  `.agents/skills/` and `.claude/skills/` directories.
- `ddx doctor` checks marketplace plugins declared in the package manifest.
  A readable manifest without requirements produces no marketplace output
  when no other layer declares requirements. If all manifests are
  unavailable, doctor reports that it is checking a default list.
- Home-directory skill installs are retired; do not add new ones.

Plugin and persona lookup follows a three-layer precedence: project-local
(`<project>/.ddx/plugins/<name>/`) → global
(`${XDG_DATA_HOME}/ddx/global/plugins/<name>/`) → baked-in binary default
(only for the `ddx` plugin). The project layer always wins when present. See
`docs/helix/02-design/adr/ADR-027-skill-install-topology.md` for the full
decision record.

<!-- PERSONAS:START -->
## Active Personas

<!-- PERSONAS:END -->
