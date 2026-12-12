---
ddx:
  id: FEAT-001
  authoring:
    home: repo
  depends_on:
    - helix.prd
---
# Feature Specification: DDx CLI

**ID:** FEAT-001
**Status:** In Progress

Active scope follows [ADR-031](../../02-design/adr/ADR-031-ddx-is-a-document-tool.md).
**Priority:** P0
**Owner:** DDx Team

**Covered PRD Subsystem(s)**: Operator surface
**Covered PRD Requirements**: FR-1
**Cross-Subsystem Rationale**: None — single subsystem.

## Overview

The `ddx` CLI manages the document library, graph, browser, history, skills,
plugins and personas. Tracker and execution primitives are pending retirement.

## Requirements

### Functional

**Document Library (implemented)**
1. `ddx init` — create `.ddx/library/` structure, generate config, optionally sync from upstream
2. `ddx list [type]` — browse documents by category with filtering and JSON output
3. `ddx prompts list/show` — browse and inspect AI prompts
4. `ddx persona --list/--show/--bind` — manage persona definitions and role
   bindings (flag-based interface: `--list`, `--show <name>`, `--bind <name>`,
   `--role <name>`, `--tag <name>`)
5. ~~`ddx mcp list/install`~~ — **deprecated**. Removed to avoid confusion
   with MCP hosts.
6. `ddx doctor` — validate library structure, config, git setup, dependencies
7. ~~`ddx update`~~ — **removed**. Use `ddx upgrade` for the binary,
   `ddx init --force` for shipped project skill/bootstrap refresh, and
   `ddx plugin upgrade` for plugins.
9. `ddx upgrade` — self-upgrade binary
10. `ddx status` / `ddx log` — show sync state and change history
11. Meta-prompt injection into CLAUDE.md during init
11b. Project version tracking via `.ddx/versions.yaml` — stamps `ddx_version` on init, gates old binaries from running against newer projects, hints when skills are stale (FEAT-015)
11c. Retired settings — `agent`, `cost`, `evidence_caps`, `executions`, `git`, `review_max_retries`, `server`, `triage` and `workers` remain valid in old files. After one leaves the schema, a project or global file that still has it loads, and every command that saves settings keeps its value on disk, with YAML aliases resolved. A key that was never valid still fails validation

**Bead Tracker (implemented — FEAT-004)**
12. `ddx bead create/show/update/close` — work item CRUD with `--set key=value` for custom fields
13. `ddx bead list/ready/blocked/status` — query and filter beads
14. `ddx bead dep add/remove/tree` — dependency DAG management
15. `ddx bead import/export` — JSONL interchange
15b. `ddx bead evidence` — attach execution evidence to a bead
16. Claim/unclaim semantics for agent coordination
17. Tracker schema includes issue_type, owner, created_at and dependencies
18. Configurable ID prefix (auto-detected from repo name)
19. Tracker storage backend abstraction

**Retired commands**

`ddx server`, `ddx worker`, `ddx try`, `ddx work` and `ddx run` report their
removal and an alternative in one line, then exit with a nonzero status.
`ddx doc browse` opens the document browser. Run agents directly.

**Execution Service (pending retirement)**
26. `ddx exec list [--artifact ID]` — list execution definitions
27. `ddx exec show <id>` — show one execution definition
28. `ddx exec validate <id>` — validate an execution definition and its linked artifacts
29. `ddx exec run <id>` — execute a definition and persist an immutable run record
30. `ddx exec log <run-id>` — show captured raw logs for one run
31. `ddx exec result <run-id>` — show structured result data for one run
32. `ddx exec history [--artifact ID] [--definition ID]` — inspect historical runs
32b. `ddx exec define <name> --artifact <id> --command <cmd>` — create an execution definition
32c. `ddx metric validate/run/history/compare/trend` — metric projections over execution substrate

**Document Graph (implemented — FEAT-007)**
33. `ddx doc graph` — show document dependency graph
34. `ddx doc stale` — list stale documents
35. `ddx doc stamp` — update review hashes
36. `ddx doc show/deps/dependents` — query artifact relationships
37. `ddx doc validate` — check frontmatter, deps, orphans
37b. `ddx doc history/diff/changed` — git-aware document history (FEAT-012)
37c. `ddx doc migrate` — convert dun: frontmatter to ddx:
37d. `ddx doc browse` — open the embedded read-only browser
37e. `ddx checkpoint <name> [--list] [--restore]` — lightweight git tag checkpoints (FEAT-012)

**Package Registry (in progress — FEAT-009)**
38. `ddx plugin install <name>` — install plugins from registries
39. `ddx search <query>` — search available resources
40. `ddx plugin list` — list installed project plugins and local overlays
41. ~~`ddx verify`~~ — **removed**. Plugin integrity checks are covered by
    `ddx doctor --plugins`.
42. ~~`ddx installed` / `ddx uninstall` / `ddx outdated`~~ — **removed**.
    Use `ddx plugin list`, `ddx plugin uninstall`, and staleness hints plus
    `ddx plugin upgrade`.

**Embedded Utilities**
47. `ddx jq <filter> [file...]` — embedded jq processor (powered by gojq), eliminating external jq dependency for HELIX and other workflow tools. Supports standard jq flags: `-r`, `-c`, `-s`, `-n`, `-R`, `-e`, `-j`, `-S`, `--tab`, `--indent`, `--arg`, `--argjson`, `--slurpfile`. Reads from stdin or file arguments. Pure Go, no CGo.

**DDx Skills (not started — FEAT-011)**
42. DDx ships one agent-facing `ddx` skill for its own CLI operations
43. Skills are installed project-locally to `<projectRoot>/.agents/skills/ddx` and `<projectRoot>/.claude/skills/ddx` (FEAT-015: home-directory targets retired)
44. Core skill: `ddx` routes bead, queue, review, execution, install, and status guidance
45. Skills validate inputs, suggest flags, and provide contextual guidance that the raw CLI doesn't
46. `ddx init` registers DDx skills alongside library content

### Non-Functional

- **Repo-root awareness:** On startup, `ddx` resolves the git repository root
  via `git rev-parse --show-toplevel` and uses it as the project working
  directory. All `.ddx/` operations (config, beads, agent logs, plugins) are
  anchored to the repo root regardless of which subdirectory the user invokes
  `ddx` from. If the current directory is not inside a git repository, `ddx`
  falls back to the current working directory. This prevents silent workspace
  duplication when `ddx init` or `ddx bead` are run from subdirectories.
- **Performance:** All local operations <1 second, with a startup ratchet on the hot paths. Current benchmarks: CLI startup 7.5ms, `ddx bead create` 10ms with async update checks, config load 0.46ms. Update checks run asynchronously and failures back off for 5 minutes instead of re-firing on every startup. Version gate and staleness hints are sync but zero-cost (local YAML read + string compare, no network). Ratchet coverage lives in `cli/bench_test.go` and `cli/internal/config/benchmark_test.go`; keep `ddx bead create` below 20ms and config load below 1ms on the local perf harness.
- **Portability:** Single binary, no runtime dependencies. macOS, Linux, Windows.
- **Installability:** `curl | bash` or `go install`
- **E2E smoke tests:** The install-to-use journey must be validated end-to-end in CI: `ddx init` → `ddx list` → `ddx doctor` → `ddx persona list` → `ddx persona bind` → `ddx bead create` → `ddx bead list`. Tests run against the real binary in a temp directory, not mocked. Lefthook orchestrates test execution; CI adds the E2E stage.

## Out of Scope

- Workflow enforcement (HELIX)
- Document editing UI
- Loop orchestration / supervisory dispatch (HELIX)

## Design References

- `docs/helix/02-design/solution-designs/SD-007-release-readiness.md` — release gating and version semantics
- `docs/helix/02-design/solution-designs/SD-011-agent-skills.md` — skill packaging and dispatch
- `docs/helix/02-design/solution-designs/SD-012-git-awareness.md` — auto-commit and history surfaces
- `docs/helix/02-design/solution-designs/SD-018-plugin-api-stability.md` — plugin manifest and extension surfaces
- `docs/helix/03-test/test-plans/TP-007-e2e-smoke-tests.md` — end-to-end CLI journey
- `docs/helix/03-test/test-plans/TP-015-onboarding-journey.md` — first-run onboarding
- `docs/helix/03-test/test-plans/TP-020-fizeau-boundary-and-pass-through.md` — DDx boundary behavior for raw routing constraint passthrough

## Problem Statement

- **Current situation**: Developers need one local CLI for the active DDx capabilities. The pain is a surface that advertises commands the product no longer owns. Success is that the kept commands match FR-1.
- **Pain points**: The behavior is unclear or broader than the active product.
- **Desired outcome**: The covered PRD requirement, and nothing outside this feature's status.

## Edge Cases and Error Handling

- **Missing project state**: The command reports that DDx is not initialized instead of writing a partial record.
- **Deferred or demoted surface**: Callers do not treat this spec as P0 acceptance criteria. See the status line.

## Constraints and Assumptions

- HELIX v0.26.0 is the artifact standard this header follows.
- Exact command syntax already in this document stays here until a Contract artifact takes it. PRD 4.4.0 Open Questions records that move.

