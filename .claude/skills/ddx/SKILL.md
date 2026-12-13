---
name: ddx
description: Operates DDx, a toolkit for document-driven development. Covers the document graph, staleness, validation, prose checks, document history, external-tool check-in and check-out, the document browser, personas, plugins, reviews, planning and spec alignment. Use when the user says "what's stale", "validate the docs", "review this", "review with fresh eyes", "fold in this guidance", "review again", "break this down into specs and tasks", "make this testable", "check against spec", "check the prose", "use a persona", "ddx doctor", or mentions any ddx CLI command.
---

# DDx

DDx (Document-Driven Development eXperience) is a CLI for document-driven
development. It keeps a library of documents and the dependency graph between
them, checks them, shows their history, and installs personas, skills and
plugins.

This skill is an overview and an intent router. The guidance lives in the
`reference/*.md` files.

**Before answering a DDx request, read the reference file the router names.**

## Vocabulary

- **Artifact** — a document with `ddx:` frontmatter: an `id` and, optionally,
  `depends_on`.
- **Document graph** — the artifacts and their `depends_on` edges.
  `ddx doc graph`.
- **Stale** — an artifact whose upstream changed after its last review stamp.
  `ddx doc stale`.
- **Stamp** — the record that an artifact was reviewed against its current
  upstream. `ddx doc stamp <path>`.
- **Governing artifact** — the document that authorizes a change or that a
  review checks against.
- **External-tool artifact** — an artifact authored outside Markdown, landed
  with `ddx artifact check-in`.
- **Persona** — a Markdown file (YAML frontmatter and body) that defines an AI
  role's standards.
- **Binding** — a project `role: persona` entry under `persona_bindings` in
  `.ddx/config.yaml`.
- **Plugin** — a package installed to `.ddx/plugins/<name>/`.
  `ddx plugin install <name>`. The default `ddx` plugin holds personas,
  prompts, patterns and templates.
- **Skill** — an agentskills.io directory (`SKILL.md` and optional
  `reference/`, `evals/`, `scripts/`).
- **Update** — refresh shipped skills and installed plugins. `ddx update`.
- **Upgrade** — replace the DDx binary. `ddx upgrade`.

## Intent router

| User says or asks about | Read this file |
|---|---|
| "what should I work on next", "review with fresh eyes", "fold in this guidance", "review again", "break this down", "make this testable", planning, spec alignment | `reference/interactive.md` |
| document graph, stale or invalid documents, dependencies, history, diff, stamp, prose, check-in, check-out, browsing | `reference/documents.md` |
| "review this", "check against spec", code or document review | `reference/review.md` |
| high-stakes critique by several independent reviewers | `adversarial-review/` |
| the same prompt compared across models, personas or wordings | `compare-prompts/` |
| "how big is this", effort and risk of a spec or plan | `effort-estimate/` |
| "use a persona", role bindings, installing plugins | `reference/personas.md` |
| health check, "ddx doctor", updates, upgrade | `reference/status.md` |

If a request spans several files, read each. If none matches, ask which the user
means.

## Policy

- **Commits are yours.** DDx commands change files and leave committing to the
  user or agent.
- **Stamp only what was reviewed.** `ddx doc stamp` asserts that a person or
  agent checked the document against its upstream.
- **Review and planning are read-only** until the user asks for changes.

## Install topology

DDx resolves package resources in three layers, first match wins: the project's
`.ddx/plugins/<name>/` (or its equivalent under
`${XDG_DATA_HOME}/ddx/projects/` in convention mode), the global cache at
`${XDG_DATA_HOME}/ddx/global/plugins/<name>/`, then, for `ddx` itself, the
package built into the binary. `ddx doctor` reports the active layers.

Agent-facing skills are distributed separately, as a plugin marketplace
package:

```bash
npx claude-plugins install @DocumentDrivenDX/ddx-library/ddx
```

Claude Code's native flow also works:

```text
/plugin marketplace add DocumentDrivenDX/ddx-library
/plugin install ddx@ddx-library
```

Do not tell users to run `ddx plugin install ddx --force` to get skills.

## Links

- Full CLI reference: `ddx --help`, `ddx <command> --help`.
- Skill standard: [agentskills.io](https://agentskills.io).
