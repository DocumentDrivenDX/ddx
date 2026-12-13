---
ddx:
  id: helix.prd
  authoring:
    home: repo
  depends_on:
    - product-vision
kind: product
---
# Product Requirements Document: DDx

**Version:** 5.0.0
**Date:** 2026-12-12
**Status:** Active

Scope decision: [ADR-031](../02-design/adr/ADR-031-ddx-is-a-document-tool.md).
It replaces the scope of PRD 4.5.0 and of
[AR-2026-12-03-feature-trim](../06-iterate/alignment-reviews/AR-2026-12-03-feature-trim.md).

## Summary

DDx is one local command for governed documents. It installs a document library,
personas, skills and plugins into a project. It builds the graph of documents from the
headers in the files, says what is stale, broken or changed, checks prose, and shows
everything in a read-only browser on the local machine. It writes files and leaves
committing them to the person. It starts no agents, has no tracker, and runs no
server except the document browser's own local listener.

DDx is the base layer. Workflow tools such as HELIX build on it and own phases, gates
and document types.

Exact command contracts belong in the feature specifications. This document stays at
the level of people and abilities.

### Active capabilities

- FEAT-001: the command line: `init`, library and persona inspection, `doctor`,
  `update` and `upgrade`.
- FEAT-005: the identity of a document. A `.ddx.yaml` file beside a non-Markdown file
  makes that file a governed artifact.
- FEAT-007: the document graph and staleness, through `ddx doc`.
- FEAT-011: the one `ddx` skill for agents.
- FEAT-012: reading document history, differences and changes from git. DDx writes
  nothing to git.
- FEAT-015: installing: `ddx upgrade` for the binary, `ddx init` for a project,
  `ddx plugin install` for a known plugin.
- FEAT-027: prose checks on governing documents.
- FEAT-030: the read-only document browser. Its index is derived from the checkout, is
  optional, needs no installation by the user, and is read by no other command.

### Demoted

- FEAT-003, the website. The specification stays; it is not P0.

### Deferred

- FEAT-009, an online registry. FEAT-018, a compatibility promise for plugins. Neither
  is an acceptance criterion.

### Retired

ADR-031 retires FEAT-002, FEAT-004, FEAT-006, FEAT-008, FEAT-010, FEAT-013, FEAT-014,
FEAT-016, FEAT-019, FEAT-020, FEAT-021, FEAT-022, FEAT-023, FEAT-026, FEAT-028 and
FEAT-029. Their commands are still in the binary until the pull request that deletes
each one merges. Their specifications become short stubs in that same pull request.
Until then they describe existing code; nobody adds to it. The order is in
[the scope plan](../02-design/plan-2026-12-12-ddx-scope.md).

## Problem and Goals

### Problem

Coding agents act on what documents say. In most projects nobody can tell whether
those documents still agree with each other.

- **No structure.** Documents, prompts and personas pile up without names or stated
  relations.
- **Silent drift.** When one document changes, those that depend on it go out of date
  and nothing says so.
- **Hard to find.** People and agents cannot easily see which documents exist, what
  depends on them, or who cites a requirement.
- **Written again each time.** Personas, skills and templates that work in one project
  are rewritten in the next.

### Goals

1. **Keep a document library**: shared personas, patterns, templates and other files
   that a project can find and install.
2. **Know how documents relate**: identity, dependencies, citations and staleness.
3. **Check documents without a model**: structure, links, duplicates and prose.
4. **Show document history** from git.
5. **Let people read documents with their links** across a few local projects.
6. **Guide coding agents** with one `ddx` skill and installable plugins.
7. **Change only what was asked**: write files on request, never git, and never lose
   content that exists nowhere else.

### Success Metrics

| Metric | Target |
|--------|--------|
| Documents affected by a change | found with one command |
| `ddx doc stale`, `validate` and `audit` | work with no network, server or account |
| Git state after any `ddx` command | no new commits, branches, tags, worktrees or settings |

### Non-Goals

- Running an agent, choosing a model, or recording what an agent did
- A work-item tracker, reading one, or naming one
- Committing, merging, synchronizing, or repairing git
- A background service, a network interface for other programs, or a web page other
  than the document browser
- Running a project's tests, acceptance checks or metrics
- A workflow method, document types or templates of its own; those come from plugins
- An online plugin registry beyond installing a known package (FEAT-009)
- A compatibility promise for plugins (FEAT-018)
- An editor, a desktop application, a hosted service, or real-time collaboration
- A storage backend. The document browser's index (ADR-030) is derived from the files
  and is never authoritative

## Users and Scope

### Primary: Developer Using AI Agents

**Role:** Directs coding agents in local repositories
**Goals:** Keep documents current, reuse what works, see the effect of a change
**Pain:** Agents follow documents that are out of date

### Secondary: Workflow Tool Author

**Role:** Builds a method such as HELIX on DDx
**Goals:** Ship templates and skills as a plugin, and rely on one document graph
**Pain:** Every method tool builds its own document handling

### Tertiary: Coding Agent

**Role:** Reads documents through files and the `ddx` command
**Goals:** Find the right document, read what it depends on, check an edit
**Pain:** Relies on people to paste the right text

### User Segments

| User | Context | Needs | Evidence | Confidence | Status |
|------|---------|-------|----------|------------|--------|
| Developer directing agents | Local git repositories, one machine | Staleness, checks, reading with links | About half of the DDx commands in the kept transcripts are `ddx doc` | high | assumed |
| Workflow-tool author | Builds a plugin such as HELIX | Plugin install, document graph | HELIX installs through this CLI | medium | assumed |
| Coding agent | Reads the repository and the `ddx` skill | Find and check documents without pasted text | Most recorded commands were run by agents | medium | assumed |

### User Needs

| Need | Importance | Evidence | Confidence | Status |
|------|------------|----------|------------|--------|
| See which documents a change affects | high | `ddx doc stale` is the most used command | high | assumed |
| Keep documents and their relations in the repository | high | Document headers in several projects | high | assumed |
| Read documents and links across projects | medium | Owner request behind FEAT-030 | medium | assumed |
| Install a known plugin into a project | medium | HELIX install | medium | assumed |

## Requirements

### Must Have (P0)

**Command line**

- set up and maintain DDx in a project
- find and read library content and governed documents
- show relations, dependencies and staleness
- validate and audit documents
- read document history, differences and changes
- check that the installation is healthy
- install a known plugin, including HELIX
- preview every file that an install or update would overwrite or delete, and stop when
  its content exists nowhere else
- keep loading a project's settings after a feature they name is removed, without
  deleting those settings

**Release**

- continuous integration runs the tests on every push and pull request
- builds for several platforms with a changelog

### Should Have (P1)

- prose checks on governing documents (FEAT-027)
- a read-only local browser for the documents of a few projects, with dependency,
  citation, staleness, change and text-search questions answered from a local copy in
  the browser (FEAT-030)

### Not in this version

Deferred and retired features are not P2 work. Do not plan them from this section.

## Functional Requirements

Each `FR-n` belongs to one subsystem and one feature. Exact flags and output stay in
the feature. Numbers are never reused.

### Subsystem: Operator surface

- **FR-1** — A developer can set up a repository, check its health, and reach the active capabilities from one local CLI. Owned by FEAT-001.

### Subsystem: Artifact identity

- **FR-3** — A file with DDx identity is an artifact, including a non-markdown file with a sidecar. Owned by FEAT-005.

### Subsystem: Artifact graph

- **FR-5** — The developer can see artifact relationships and which documents are stale. Owned by FEAT-007.

### Subsystem: Agent skill

- **FR-7** — An agent can follow one project-local `ddx` skill for the active CLI. Owned by FEAT-011.

### Subsystem: Document history

- **FR-8** — The developer can read a document's history, its differences between revisions, and the documents changed since a revision. DDx writes nothing to git. Owned by FEAT-012.

### Subsystem: Install

- **FR-10** — The developer can upgrade the binary, bootstrap a project, and install a known project-local plugin, without losing local content. Owned by FEAT-015.

### Subsystem: Prose check

- **FR-14** — The developer can run a deterministic prose check on governing documents. Owned by FEAT-027.

### Subsystem: Promotion

- **FR-16** — A website may explain DDx after the CLI does. It is demoted and is not P0. Owned by FEAT-003.

### Subsystem: Document browser

- **FR-19** — A developer can open a read-only browser on one local project and, for any governed document, see it rendered with what it depends on, what depends on it, and the requirements it defines or cites (sections come later), including documents in other loaded projects that link to it. Owned by FEAT-030.
- **FR-20** — The developer can ask which documents are stale, what changed in a document, and which documents contain a phrase. Owned by FEAT-030.
- **FR-21** — The browser keeps a full local copy, derived from the git checkout and synced by the local `ddx` process, that stays readable with the server stopped. The page always says how fresh the copy is and whether Truss is serving it. No command but `ddx doc browse` needs the index, and every `ddx doc` result is the same with or without it. Owned by FEAT-030.
- **FR-22** — The browser binds to loopback only, serves an allowlist of routes, treats every document as untrusted content, reads only inside the opened project, writes nothing to it, and lets the person clear the local copy. Owned by FEAT-030.
- **FR-23** — Broken links, duplicate document ids, and unresolved references are shown as such, never hidden or guessed. A reference to another project is shown as not loaded when that project is not loaded, and as not found when it lacks the id. Owned by FEAT-030.

### Retired requirements

ADR-031 retires these. Their numbers stay reserved.

| Requirement | Subject | Feature |
|-------------|---------|---------|
| FR-2 | Work items | FEAT-004 |
| FR-4 | Fizeau sessions | FEAT-006 |
| FR-6 | Bounded execution | FEAT-010 |
| FR-9 | Usage record | FEAT-014 |
| FR-11 | Delivery report | FEAT-016 |
| FR-12 | Evidence limits | FEAT-022 |
| FR-13 | Managed-file sync | FEAT-023 |
| FR-15 | Read API | FEAT-002 |
| FR-17 | One-project browser | FEAT-008 |
| FR-18 | Project list | FEAT-020 |

## Acceptance Test Sketches

| Requirement | Scenario | Input | Expected Output |
|-------------|----------|-------|-----------------|
| FR-1 | Check a repository | A git checkout with `.ddx/` | `ddx doctor` reports health |
| FR-1 | Load old settings | A configuration that names a removed feature | Document commands work, and the file is unchanged on disk |
| FR-3 | Identify a sidecar artifact | A file plus its `.ddx.yaml` | The file is treated as an artifact |
| FR-5 | Find drift | An upstream artifact newer than a dependent | `ddx doc stale` names the dependent |
| FR-7 | Open the skill | A project after init | The `ddx` skill is present under the project skill paths |
| FR-8 | Read document history | A tracked markdown artifact | History for that file is available |
| FR-8 | Leave git alone | Any command that writes files | `HEAD`, branches, tags and git settings are unchanged |
| FR-10 | Install a plugin | A known plugin name and a project | The plugin lands under the project, not the home directory |
| FR-10 | Protect local edits | An update over a file with uncommitted changes | The file is listed and the command stops |
| FR-14 | Check prose | A changed governing document | `ddx doc prose --changed` reports findings |
| FR-19 | Open a document | A project with a document that has two dependents | The page shows the rendered body, the dependency list, and both dependents |
| FR-19 | Ask what cites a requirement | A requirement cited by three documents | The browser lists those three |
| FR-20 | Ask what is stale | One stamped document behind its upstream and one never stamped | The first is listed as behind, the second as unstamped |
| FR-21 | Name the store boundary | `ddx doc browse` on Intel Macs, Windows, or as root | The command stops with a reason naming the limitation; every other `ddx doc` command works unchanged and never touches Truss |
| FR-22 | Hostile document | A document with a script tag and a `javascript:` link | Nothing runs; the page shows inert text |
| FR-23 | Duplicate id | Two files with one `ddx.id` | The browser lists both and names the conflict |

FR-16 is demoted and has no P0 sketch.

## Technical Context

- **Language/Runtime**: Go for the CLI
- **Key Libraries**: Cobra. The document browser page is TypeScript built with Vite
- **Data/Storage**: Files in the git checkout. The document browser keeps derived, rebuildable copies in browser storage and outside the repository (ADR-030)
- **APIs**: None. The document browser has its own read-only loopback listener, P1 (FEAT-030)
- **Platform Targets**: macOS, Linux, and Windows for the CLI. The document browser's graph lives in Truss and its private PostgreSQL, carried in the binary; `ddx doc browse` starts on Linux (amd64, arm64) and Apple-silicon Macs running as a non-root user, and stops with the reason on Windows, Intel Macs and root sessions. Every other command, including the rest of `ddx doc`, works unchanged on all platforms

Stack choices are recorded in ADR-001 and ADR-002.

## Open Questions

- [ ] Should the command catalogs inside feature specs move into Contract artifacts so those specs stop defining exact CLI surface? Blocks the HELIX v0.26 `no_surface_leak` check. Ask the operator.

The question whether the cleanup may start is closed: ADR-031 authorizes it.

## Constraints

- **Technical:** File-based. Reads git, never writes to it. No external services. Go for the CLI.
- **Scope:** DDx manages documents. Workflow tools own the method. Agents and work tracking are outside DDx.
- **Platform:** macOS, Linux, Windows for the CLI.
- **License:** MIT, open source.

## Risks

| Risk | Probability | Impact | Mitigation |
|------|------------|--------|-----------|
| Documents go stale and get ignored | High | High | `ddx doc stale` and `ddx doc audit` can run in a project's own checks; the browser shows staleness on the page |
| A project still relies on a removed command | Medium | High | The last release that has it stays available. Project files are never deleted or converted. Release notes name each removed command |
| An update overwrites local work | Medium | High | Preview, refuse when content exists nowhere else, back up on request |
| Framework requires its author to explain it | High | High | `ddx init` writes agent guidance. The `ddx` skill is the operator surface |
| The document browser adds Truss and an embedded PostgreSQL to the binary, and the Truss Go module is not finished | High | Medium | The index is optional, needs no user install, and is never started by the CLI. The browser reads its own copy, synced through a two-operation Go interface that ddx implements first. Packaging is proven first (SD-026 slice 0); the Truss adapter waits for the module (slice 7) |
| Removed features return through old specifications | Medium | Medium | Retired specifications become stubs with the code's removal. Until then the registry marks them retired |

## Success Criteria

- [ ] A new checkout can run `ddx doctor` and read the `ddx` skill
- [ ] Upstream document changes surface through `ddx doc stale`
- [ ] `ddx plugin install` installs a known project-local plugin
- [ ] No `ddx` command writes to git
- [ ] The binary links no agent runtime and opens no listener except the document browser
- [ ] HELIX documents validate and install with DDx
- [ ] CI for the CLI is green on every merge to main

## Follow-up

The pull requests in [the scope plan](../02-design/plan-2026-12-12-ddx-scope.md) carry
this out. When the last one merges, remove the "Retired" notice about commands that
are still in the binary.
