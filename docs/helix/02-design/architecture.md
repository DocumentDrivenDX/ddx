---
ddx:
  id: architecture
  authoring:
    home: repo
  depends_on:
    - helix.prd
    - product-vision
    - FEAT-001
    - FEAT-004
    - FEAT-005
    - FEAT-006
    - FEAT-007
    - FEAT-010
    - FEAT-011
    - FEAT-012
    - FEAT-015
    - FEAT-030
---
# DDx Architecture

The active product is the `ddx` CLI. It reads and writes files in a git
checkout and calls Fizeau for an agent session. A server, a website, and a
multi-machine control plane are not part of this picture. Sections after
Quality Attributes retain earlier server detail and are historical where
they conflict with PRD 4.5.0. The document browser is a separate read-only
listener, not part of `ddx server`: SD-026 and ADR-030 own its design.

## Level 1 System Context

A developer or a coding agent uses the `ddx` CLI in one git repository.
HELIX, when installed, is a workflow plugin that calls that CLI. Fizeau is
outside DDx. It runs the agent session and returns a public outcome. DDx
does not call Claude, Codex, or Gemini itself.

## Level 2 Container Diagram

| Container | Technology | Role |
|-----------|------------|------|
| `ddx` CLI | Go binary, Cobra | Operator commands, bead tracker, doc graph, attempt orchestration |
| Project store | Git working tree, `.ddx/beads.jsonl`, `.ddx/executions/<attempt-id>/` | Durable artifacts, work items, and attempt evidence |
| Fizeau | External runtime pinned by CONTRACT-003 | One agent session per DDx request |

No database container and no required server container.

## Deployment

Ship one Go binary for macOS, Linux, and Windows. `ddx init` and
`ddx plugin install` write under the project root. The active product does
not require a host daemon.

## Data Flow

The operator or the `ddx` skill selects a bead or a prompt. `ddx try` or
`ddx run` builds a request, Fizeau runs the session, and DDx stores the
public outcome plus the attempt bundle under `.ddx/executions/<attempt-id>/`.
Bead status changes append to `.ddx/beads.jsonl`. Managed document and
tracker edits can be committed with git. `ddx sync` moves only the
managed-file allowlist.

## Quality Attributes

- Local commands for beads, docs, and doctor finish from the checkout, with no network round trip.
- A failed attempt leaves the previous evidence bundle and tracker readable.
- Plugin install does not write DDx state under the home directory.
- A Fizeau session success does not by itself close a bead.

## Decisions and Tradeoffs

PRD 4.4.0 keeps the CLI and demotes the server, website, and UI. Federation,
managed nodes, non-local storage, and evaluation-in-Go are deferred. The
tradeoff is a smaller product that matches what one operator can use. ADR-007,
ADR-028, and ADR-029 are superseded. The service-plane text below is not the
active deployment.

## Design Goals

- Keep runtime behavior deterministic and testable from filesystem fixtures.
- Minimize coordination overhead: one binary on one machine with project-scoped adapters and registry-backed server routing.
- Preserve feature boundaries from the existing spec set (docs, agents, beads, registry, server, web).
- Make governance explicit through `.ddx/config.yaml`, docs frontmatter, and tracker records.

## Logical Architecture

```text
                     +----------------------------+
                     |        CLI Entrypoint       |
                     |   (cobra command graph)     |
                     +--------------+-------------+
                                    |
                     +--------------v-------------+
                     |  Command Service Adapters  |
                     |   - doc                 |
                     |   - bead                 |
                     |   - agent                |
                     |   - exec                 |
                     |   - update/install/verify |
                     +--------------+-------------+
                                    |
        +---------------------------+---------------------------+
        |                           |                           |
        v                           v                           v
 +-------------+           +------------------+           +------------------+
 |  Doc Engine |           |  Tracker Engine   |          | Registry Engine  |
 | docgraph    |           | beads (JSONL)     |          | install/search   |
+-------------+           +------------------+           +------------------+
        |                           |                           |
        +-------------+-------------+-------------+-------------+
                      |                           |
                      v                           v
               +------------------+         +------------------+
               |   `.ddx/`        |         | `.ddx/lock.yaml` |
               | project artifacts |         | integrity state  |
               +------------------+         +------------------+
                      |
                      +------------------------> Server Adapter --> HTTP/MCP/UI
                                                (`cli/cmd/server.go`,
                                                 `cli/internal/server/*`)

```

## Command Plane

The CLI is the primary orchestration surface.

- `cli/cmd` defines command trees and option semantics.
- Each command delegates to internal services instead of doing heavy logic inline.
- `.ddx/config.yaml` is read once at run time by command adapters where relevant
  (for example, agent defaults and server binding).
- Server-related command (`ddx server`) reuses the same data adapters used by
  REST/MCP handlers.

This keeps CLI and server behavior aligned and reduces duplicated contract code.

## Execution Engines

### 1) Document graph engine (`internal/docgraph`)

`docgraph` computes deterministic document dependencies from frontmatter and
frontmatter hashes. It is the shared read model for:

- CLI doc commands (`ddx doc *`)
- Server document APIs (`/api/docs/*`)
- future web visualizations
- future migration and validation tooling

Engine duties:
- parse frontmatter and resolve `depends_on`
- compute full graph + transitive descendants
- compute staleness and stale frontier
- write/update doc stamps for repeatable incremental validation

### 2) Bead tracker engine (`internal/beads`)

Beads are append-only JSONL records with explicit dependency links and status.
The engine supports:
- ready/blocked derivation for automation ordering
- dependency closure queries
- tracker health summaries and status transitions
- persistence compatible with existing CLI workflows and server read APIs

### 3) Task execution engine (`taskexec` / legacy `internal/agent`)

Task execution remains CLI-owned at the orchestration layer:
- `ddx run`, `ddx try`, and `ddx work` construct execution requests from CLI
  args, bead metadata, environment, and `.ddx/config.yaml`
- DDx sets abstract `MinPower`; it forwards operator-supplied `MaxPower` and
  explicit harness/provider/model passthrough values unchanged
- Fizeau owns concrete route selection, provider/model discovery, alias
  matching, fallback, and route errors
- individual run detail may retain Fizeau-returned actual-route facts for audit;
  provider, capability, and catalog diagnostics remain Fizeau-owned rather than
  DDx proxy or execution-policy surfaces
- execution evidence is written through dedicated run/attempt bundles with
  prompt, response, transcript, and log attachments, and is surfaced read-only by
  server

### 4) Execution engine (`internal/exec`)

Execution remains artifact-generic:
- execution definitions and runs live in dedicated bead-backed collections
  (`exec-definitions` and `exec-runs`).
- for the JSONL backend, those collections map to `.ddx/exec-definitions.jsonl`
  and `.ddx/exec-runs.jsonl`; large result or log payloads live in
  `.ddx/exec-runs.d/<run-id>/`.
- other backends preserve the same logical collections while owning their
  physical storage layout.
- command handlers own validation, execution, result inspection, and history
  queries.
- artifact-linked specializations, such as metrics, project filtered read
  models over the shared execution store.

The execution engine does not interpret HELIX stage progression. It resolves
linked artifacts, loads the execution definition, invokes the configured
executor, and records the run with explicit references back to governing
artifact and definition IDs.

Both the agent and execution engines use the same storage pattern for durable
evidence: a bead-backed metadata collection plus named attachment files for
large captured bodies. This avoids forcing prompt, response, and log payloads
into one shared row while preserving a uniform inspection model and backend
family.

## Service Plane

`ddx server` is a one-process, three-surface, multi-project host:

- `/` serves embedded frontend assets (FEAT-008 runtime target).
- `/api/` exposes JSON REST endpoints backed by the same internal services as CLI.
- `/mcp/` exposes Streamable HTTP JSON-RPC tools for the same domain operations.
- `server.projects` or an implicit singleton cwd project determines which project context each request resolves against.

Server policy:
- JSON contracts are centralized so CLI and server share response/field expectations.
- Request handling is stateless per project context and filesystem-backed.
- Mutating actions are blocked by default unless explicitly intended by design.

## Deployment Topology

Default deployment is single-host, local-first:

- Local users run the binary directly.
- `ddx` and `ddx server` operate on the repository or registry of repositories being served.
- No central database is required for v1.
- Shared state lives in project-local `.ddx/` paths and local cache directories.
- One server process can serve multiple project roots on the same host, but a request is always resolved against exactly one project context.

```text
Developer Laptop
├─ repo-a/
│  ├─ .ddx/
│  └─ docs/
├─ repo-b/
│  ├─ .ddx/
│  └─ docs/
└─ ~/.cache/ddx/
   └─ server/
      ├─ repo-a/
      └─ repo-b/
```

## Data Governance and Integrity

- `ddx` docs and beads rely on explicit frontmatter and JSONL structure.
- Doc changes are validated against deterministic hash signatures to support drift detection.
- Registry operations record source, commit/tree references, and file hashes in
  `.ddx/lock.yaml`.
- Agent sessions, when enabled, remain append-only logs for auditability.
- Server registry state is derived from config plus explicit project roots and never inferred from sibling project caches.

## Security and Operability Boundaries

- CLI commands and server are expected to run under user context; high-impact actions are local-file scoped.
- Remote server access is opt-in and configurable (address + optional auth policy in config).
- Sensitive data (secrets, tokens) should stay outside committed project files; config supports environment override patterns.

## Failure Modes

- **Missing docgraph node dependency**: fail fast with actionable path and expected dependency id.
- **Graph/ tracker drift**: surface stale reasons with enough context to repair upstream docs first.
- **Registry mismatch**: fail install/search operations with explicit source and expected hash information.
- **Config schema mismatch**: reject unknown keys in known sections and suggest supported keys.
- **Project registry entry mismatch**: fail the affected project entry, keep sibling project contexts available, and report the invalid or missing root.
- **Project registry shape error**: duplicate project ids are a startup/configuration error and fail fast before serving partial context.

## Migration Path

- Current behavior uses existing CLI-first implementation and existing command surfaces.
- The first multi-project server step adds project-scoped routing on top of the current singleton model without changing repository-local data formats.
- The architecture incrementally supports moving from docgraph implementation parity to full FEAT-002 and FEAT-008 delivery without rewriting service internals.
- FEAT-007 migration tooling (`ddx doc migrate`) can operate against historical docs to convert `dun:` metadata toward `ddx:` without changing runtime semantics.
