---
ddx:
  id: FEAT-005
  authoring:
    home: repo
  depends_on:
    - helix.prd
    - FEAT-007
    - FEAT-018
---
# Feature Specification: Artifact Convention

**ID:** FEAT-005
**Status:** In Progress
**Priority:** P1
**Owner:** DDx Team

**Covered PRD Subsystem(s)**: Artifact identity
**Covered PRD Requirements**: FR-3
**Cross-Subsystem Rationale**: None — single subsystem.

## Overview

An **artifact** is any file carrying DDx **identity** — a structured `id` plus
optional graph and provenance metadata. Identity may be embedded (in a
markdown file's YAML frontmatter under a `ddx:` block) or supplied via a
sidecar `<filename>.ddx.yaml` for non-markdown media (diagrams, wireframes,
images, prompts, audio, PDFs, binaries, etc.).

The `id` field identifies the artifact; the ID prefix conventionally
indicates the type (ADR-001, SD-003, MET-007, FEAT-012, etc.). DDx does
not hardcode artifact types — it manages the document graph generically.
Types are declared by plugins (see FEAT-018, Surface 6); the conventional
prefix table below is the fallback when no installed plugin claims a
prefix.

This replaces the previous approach of dedicated `ddx adr` and `ddx sd` commands. Those are removed in favor of the generic `ddx doc` commands (FEAT-007).

## Definition

### Authority rule

**Identity present → artifact.** A file is an artifact if and only if DDx can
resolve identity for it, by either of two mechanisms:

1. **Embedded identity** — markdown files with a `ddx:` block in YAML
   frontmatter:

   ```yaml
   ---
   ddx:
     id: <PREFIX>-<NNN>
     depends_on: [<other-ids>]
   ---
   # Content
   ```

2. **Sidecar identity** — any file `<path>/<name>.<ext>` accompanied by
   `<path>/<name>.<ext>.ddx.yaml` containing the identity block:

   ```yaml
   # diagram.excalidraw.ddx.yaml
   id: DIAG-007
   media_type: application/vnd.excalidraw+json
   depends_on: [SD-003]
   generated_by:
     run: <run-id>
     prompt: <input-selector>
     source_hash: <sha256>
   ```

There is no second-class "managed asset" concept. Either a file has identity
(and is an artifact), or it does not (and DDx ignores it for graph purposes).

DDx uses content-based discovery: it scans for embedded `ddx:` frontmatter
in markdown and for sidecar `*.ddx.yaml` files within the project's
configured roots, subject to exclusion of any hidden dot-prefixed subtree
plus tool-managed and storage directories (e.g. `.git/`, `.ddx/`,
`.ddx/plugins/`, `.claude/`, `.agents/`, and any `worktrees/` subtree).
Identity comes from frontmatter, not from file paths, but discovery is
bounded so plugin-shipped or agent-scratch copies of canonical docs do not
collide with the project's own artifacts.

### Common Artifact Types (by convention)

| Prefix | Type | Typical Location |
|--------|------|-----------------|
| `FEAT` | Feature specification | `docs/helix/01-frame/features/` |
| `ADR` | Architecture Decision Record | `docs/adr/` or `docs/helix/02-design/adr/` |
| `SD` | Solution Design | `docs/designs/` or `docs/helix/02-design/solution-designs/` |
| `TD` | Technical Design | `docs/helix/02-design/technical-designs/` |
| `TP` | Test Plan | `docs/helix/03-test/` |
| `MET` | Metric definition | `docs/metrics/` |
| `US` | User Story | `docs/helix/01-frame/user-stories/` |
| `DIAG` | Diagram (mermaid, excalidraw, svg) | `docs/diagrams/` |
| `WIRE` | Wireframe / mockup | `docs/wireframes/` |
| `IMG` | Image asset (hero, illustration) | `docs/images/` |
| `PRMT` | Prompt artifact | `docs/prompts/` |
| `RSCH` | Research note (IDs `RSCH-NNN`) | `docs/helix/00-discover/research/` |
| `REF` | Reference, external source capture (IDs `REF-NNN`) | `docs/helix/00-discover/references/` |

These prefixes are conventions — DDx treats them all the same. Workflows
(HELIX) may enforce that certain types exist or follow specific templates.

Projects may introduce additional conventions such as `AC-*` for acceptance
criteria or `TC-*` for test cases. DDx does not privilege those types; it only
tracks their IDs and relationships.

#### Prefix resolution

Prefix lookup is **plugin-defined**. At `ddx doc` time DDx consults the
artifact-type index built from installed plugins (per FEAT-018, Surface 6)
to resolve a prefix to its governing type, template, and prompts. The
conventional prefix table above remains valid as a fallback for prefixes
no installed plugin claims, so projects without a workflow plugin still
get sensible defaults. Plugin-declared types take precedence when both a
plugin entry and a conventional default exist for the same prefix.

### Identity Schema

Identity carries the same field set whether embedded under a markdown
`ddx:` block or stored in a sidecar `.ddx.yaml`.

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `id` | string | yes | Unique identifier with type prefix (e.g., `ADR-001`) |
| `media_type` | string | conditional | IANA-style media type. Required for sidecar identity; inferred from extension for embedded markdown (`text/markdown`). |
| `depends_on` | []string | no | IDs of artifacts this one depends on |
| `inputs` | []string | no | Input selectors for prompt context resolution |
| `generated_by` | object | no | Provenance for generated artifacts: `{ run, prompt, source_hash }`. Records the layer-1/layer-2 run that produced this artifact and the hash of its source inputs. |
| `review` | object | no | Staleness tracking (managed by `ddx doc stamp`) |
| `prompt` | string | no | Custom prompt for updating this document |
| `parking_lot` | bool | no | Skip in staleness checks |

Unknown fields are preserved on round-trip.

#### Type-specific metadata (outside `ddx:`)

Type conventions may carry additional metadata fields at the top level of
frontmatter, alongside (not inside) the `ddx:` identity block. The parser
treats these as inert pass-through fields. For example, a `REF-NNN`
reference artifact captures provenance about an external source:

```yaml
---
ddx:
  id: REF-007
  depends_on: [RSCH-003]
source_url: https://example.com/article
source_author: Jane Doe
accessed: 2026-05-01
---
# Reference: ...
```

Identity (`id`, `depends_on`, etc.) stays under `ddx:`; type-specific fields
like `source_url`, `source_author`, and `accessed` live at the top level.

#### Type-specific metadata example: MET

Metric artifacts (`MET-*`) carry a top-level `metric:` block alongside the
`ddx:` identity block. The block is type-specific metadata that the generic
parser passes through inert; metric tooling (`ddx metric`, `ddx doc validate`)
keys off it.

```yaml
---
ddx:
  id: MET-007
  depends_on: [FEAT-014, SD-016]
metric:
  schema_version: 1            # required; v1 is the only accepted value
  unit: ms                     # required; free-form (ms, bytes, USD, count, ...)
  direction: lower-is-better   # required; lower-is-better | higher-is-better
  goal: 250                    # optional; aspirational target (documentary)
  budget: 400                  # optional; machine-checkable hard line
  source: exec                 # required; v1 enum: exec | external
  scope: per-attempt           # required; per-attempt | per-bead | per-feature | global
---
# Metric: ...
```

Field semantics:

- `schema_version` — pins the metric block schema. v1 is the only accepted
  value; future versions extend rather than replace.
- `unit` — free-form unit string. Mixed-unit history is refused by
  comparison and trend projections (see TD-005).
- `direction` — must match the comparison constants used by the metric
  runtime (`lower-is-better`, `higher-is-better`).
- `goal` vs `budget` — `goal` is aspirational and documentary; `budget`
  is a machine-checkable hard line. When a gate's `thresholds.ratchet`
  observes this metric, the gate ratchet is authoritative for landing
  decisions; `ddx doc validate` emits a warning when `budget` and the
  observing ratchet disagree.
- `source` — `exec` for metrics emitted by `ddx exec` runs; `external`
  for metrics ingested from outside DDx (e.g. cost reports).
- `scope` — declares the granularity at which the value is meaningful.

`source: derived` is intentionally out of v1; it returns when a real
derivation schema exists. `MET-*` artifacts are project-local; multi-node
aggregation is deferred to a future MET v2.

> **MET v2 backlog (informational):** derived-source metrics with a real
> formula schema, multi-node aggregation semantics, structured acceptance-
> criteria comparators, and per-MET dashboard wiring are deferred. None of
> these are required by v1; they are tracked here so future work can pick
> them up without rediscovering the shape.

#### `media_type`

Identifies how an artifact's bytes should be interpreted. Examples:

- `text/markdown` (default for embedded identity)
- `image/png`, `image/svg+xml`
- `application/vnd.excalidraw+json`
- `application/pdf`
- `text/mermaid`
- `application/vnd.ddx.prompt+yaml`

Web UI rendering, regenerate flows, and tooling key off `media_type` rather
than file extension.

#### `generated_by`

Marks an artifact as the output of a DDx run. Carries the run id, the prompt
selector, and the `source_hash` used at generation time. Regeneration is
source-hash-driven: when inputs change, the source hash diverges and tooling
can offer to regenerate. `generated_by` creates a separate provenance edge in
the graph (FEAT-007) — it tracks origin, not authority, and does **not**
cascade staleness like `depends_on`.

## The Artifact Graph

All artifacts in a project — markdown and non-markdown alike — form a
**single directed acyclic graph** via `depends_on` edges. This graph is the
project's authority structure: it encodes which artifacts govern which.

```
Product Vision
  └─ PRD
       ├─ FEAT-001
       │    ├─ SD-001
       │    │    ├─ TD-001
       │    │    │    └─ TP-001
       │    │    └─ DIAG-001  (excalidraw, sidecar identity)
       │    └─ US-001
       ├─ FEAT-002
       │    └─ ADR-001
       └─ MET-001
```

Every artifact should be reachable from a root (typically the vision or PRD). Orphaned artifacts — those with no incoming or outgoing edges — are a smell that `ddx doc validate` flags.

### Graph Properties

- **Single graph per project.** All artifacts with identity participate in one graph regardless of media type. There are no separate "ADR graph," "diagram graph," or "feature graph" partitions.
- **Edges are explicit.** Only `depends_on` creates authority edges. `generated_by` creates a parallel provenance edge that is not authority. No implicit edges from directory structure or naming.
- **Direction is authority.** A `depends_on` edge from B to A means "A governs B" — if A changes, B may be stale.
- **Authority staleness cascades.** If a node is stale, all its `depends_on` descendants are transitively stale.
- **Provenance staleness does not cascade.** A `generated_by` source-hash mismatch flags only the generated artifact itself, offering regeneration; it does not propagate.
- **Types and media are orthogonal.** The graph doesn't care about artifact types or media. An ADR can depend on a feature spec; a metric can depend on a PRD; a wireframe can depend on a solution design. The graph is type- and media-agnostic.

## What DDx Does With Artifacts

All via `ddx doc` commands (FEAT-007):

1. **Discover** — scan for embedded `ddx:` frontmatter in markdown and for sidecar `*.ddx.yaml` files
2. **Graph** — build the single project-wide dependency DAG plus provenance edges
3. **Stale** — detect when upstream `depends_on` artifacts changed since last stamp; detect generated artifacts whose `source_hash` no longer matches
4. **Stamp** — record review hashes after updating a document
5. **List** — list artifacts with optional type or media filtering (`ddx doc list --type ADR`, `ddx artifact list --media-type image/png`)
6. **Show** — display artifact content/metadata; for non-markdown media, show the sidecar plus a media-typed pointer
7. **Validate** — check identity structure, dependency references exist, no circular `depends_on`, no orphans, sidecars match an existing target file

## What DDx Does NOT Do

- **Scaffold from templates** — agents and workflows create artifacts. DDx doesn't need `create` commands for each type.
- **Enforce type-specific structure** — "ADRs must have a Decision section" is a workflow concern. DDx validates the graph; dun validates content structure.
- **Hardcode artifact types or media** — no switch statements on type prefixes or media types. The graph treats all artifacts equally.
- **Partition the graph** — all artifacts are in one graph regardless of type, media, or directory.
- **Execute artifact files directly** — runtime execution belongs to DDx runs (FEAT-010), not the artifact graph itself.
- **Recognize a "managed asset" tier** — files without identity are not artifacts, period. There is no halfway state.

## Templates and Prompts

Artifact types are declared by plugins. The mandated layout (FEAT-018,
Surface 6) ships per-type definition directories under each plugin:

```
<plugin-root>/workflows/**/artifacts/<typeId>/
├── meta.yml          # Type metadata, prefix declaration, validation rules
├── template.md       # Structural template (frontmatter + sections), or sidecar template for binary types
├── prompt.md         # Generation/evolution prompt
└── example.md        # Optional worked example
```

For example, the bundled HELIX plugin ships
`workflows/phases/02-design/artifacts/adr/` with:
- `meta.yml` — declares `prefix: ADR`, validation rules, dependencies
- `template.md` — ADR skeleton with Context/Decision/Alternatives sections
- `prompt.md` — prompt instructing an agent how to write a good ADR
- `example.md` — a worked example

These are **plugin resources**, not CLI features. Agents and workflows
read them from the plugin's artifact-type index when operating on
artifacts. DDx ships the `ddx` plugin's defaults; other plugins (HELIX,
project-local) layer additional or overriding types on top.

The doc graph (FEAT-007) can resolve these prompts via input selectors:
- `artifact-prompt:ADR:generation` → the generation prompt for ADR artifacts
- `artifact-template:ADR` → the template for ADR artifacts

### Compat: legacy HELIX shape

The pre-FEAT-018 layout is supported as a compat path so existing
projects continue to work without migration:

```
.ddx/library/artifacts/<type>/
├── template.md
├── create.md          # → indexed as the generation prompt
├── evolve.md          # → indexed as the evolution prompt
└── check.md           # → indexed as the review prompt
```

DDx auto-imports legacy entries into the artifact-type index with the
type name inferred from the directory. When both a new-shape
(`workflows/**/artifacts/<typeId>/`) and a legacy entry exist for the
same prefix, the new-shape entry wins. New plugins MUST use the new
shape; the legacy shape is frozen — no new types should be added there.

## Artifacts and Runs

Artifacts stay declarative. They define meaning, authority, provenance, and
relationships in the graph. DDx does **not** execute artifact files directly.

Runtime invocation belongs to task execution (FEAT-010):
`ddx run` (layer-1 single agent invocation), `ddx try <bead>` (layer-2 bead
attempt), `ddx work` (layer-3 queue drain). Run records are file-backed and
linked to artifacts by ID via `generated_by`.

### Boundary

- Artifacts declare what matters, who governs it, where it came from, and how
  it relates to other artifacts in the graph.
- Runs describe one invocation that may produce or consume artifacts.
- Run records capture one immutable invocation: raw logs, structured result
  data, status, tokens/duration/exit, and provenance.
- Runs and run records are not artifacts and do not participate in document
  staleness or graph validation.
- DDx does not infer run semantics from an artifact type prefix.

### Examples

- A `MET-*` artifact may link to a layer-1 run definition that emits numeric
  observations over time.
- A `DIAG-*` excalidraw artifact may carry `generated_by` pointing at the
  layer-1 run that produced it; regenerating updates the file and refreshes
  the source hash.
- Metric comparison and trend views are projections over runs, not evidence
  stored in a separate metric-owned runtime backend.
- A project may model acceptance criteria or test cases as standalone
  artifacts and link them to runs that emit pass/fail or richer structured
  results.
- A run may evaluate multiple governing artifacts together as long as those
  links are explicit in the run record.

The shared rule is simple: artifact identity establishes meaning, authority,
and provenance; DDx runs establish repeatable runtime behavior and evidence.

## Migration

The dedicated `ddx adr` and `ddx sd` commands are removed. Their functionality is subsumed by:

| Old Command | Replacement |
|-------------|-------------|
| `ddx adr create` | Agent creates file from template |
| `ddx adr list` | `ddx doc list --type ADR` |
| `ddx adr show ADR-001` | `ddx doc show ADR-001` |
| `ddx adr validate` | `ddx doc validate` |
| `ddx sd create` | Agent creates file from template |
| `ddx sd list` | `ddx doc list --type SD` |
| `ddx sd show SD-001` | `ddx doc show SD-001` |
| `ddx sd validate` | `ddx doc validate` |

Existing markdown artifacts are unaffected by the multi-media broadening:
their embedded `ddx:` identity continues to work and `media_type` defaults
to `text/markdown` when absent. Adoption of sidecar identity is opt-in,
file by file.

## Dependencies

- FEAT-007 (Doc Graph) — provides the `ddx doc` commands, sidecar scanner,
  `media_type` handling, and `generated_by` provenance edges
- FEAT-010 (Task Execution) — provides the run records that `generated_by` references
- Document library with templates

## Out of Scope

- Type-specific CLI commands (use `ddx doc` generically)
- Content structure validation (that's dun/workflow-level)
- Template application commands (agents do this)
- A "managed asset" or any other second-class artifact tier

## Problem Statement

- **Current situation**: Files that carry intent need stable identity. The pain is ad-hoc files with no id or relationships. Success is that identity, including a sidecar, is enough to treat a file as an artifact.
- **Pain points**: The behavior is unclear or broader than the active product.
- **Desired outcome**: The covered PRD requirement, and nothing outside this feature's status.

## Requirements

### Functional Requirements by Area

The normative behavior is the body above this heading. Where that body and the PRD disagree, the PRD 4.4.0 status and the covered FR win.

### Non-Functional Requirements

- **Performance**: `ddx bead ready`, `ddx doc stale`, and `ddx doctor` finish using only the local checkout, with no network round trip.
- **Security**: The feature must not widen who can change project files beyond the existing local operator.
- **Scalability**: One repository on one machine.
- **Reliability**: A failed operation must leave the previous tracker and evidence records readable.

## Edge Cases and Error Handling

- **Missing project state**: The command reports that DDx is not initialized instead of writing a partial record.
- **Deferred or demoted surface**: Callers do not treat this spec as P0 acceptance criteria. See the status line.

## Constraints and Assumptions

- HELIX v0.26.0 is the artifact standard this header follows.
- Exact command syntax already in this document stays here until a Contract artifact takes it. PRD 4.4.0 Open Questions records that move.

