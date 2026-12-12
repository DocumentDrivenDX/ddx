---
ddx:
  id: product-vision
  authoring:
    home: repo
  depends_on:
    - REF-005
    - REF-006
    - REF-007
    - REF-008
    - REF-009
---
# Product Vision: DDx

**Version:** 3.0.0
**Date:** 2026-12-12
**Status:** Active

Version 3.0.0 narrows DDx to documents (ADR-031). Earlier versions also covered a
work loop, a tracker and a server.

## Mission Statement

DDx keeps the documents that describe a piece of software organized, connected and
honest, so that people and coding agents can rely on them.

## Positioning

For a developer who directs coding agents and loses intent between sessions, DDx is
a local command that manages the project's governing documents. Unlike a folder of
Markdown files, DDx knows which document depends on which, and says what is out of
date. Unlike a hosted documentation product, it keeps everything as plain files in
the project's own git repository.

## Vision

When DDx succeeds, a team trusts its documents again. A change in one document
shows which others need another look. A person or an agent can find the right
document, read it with its links, and see what changed, without asking its author.

**North Star**: A developer can tell from the repository alone what the software is
meant to do, and which of those statements are out of date.

## User Experience

A developer runs `ddx init` in a repository and installs a library, such as HELIX,
that brings templates and skills. They write a requirement and a design that
depends on it. Later the requirement changes. `ddx doc stale` names the design.
They open `ddx doc browse`, read both documents side by side with their links,
update the design, and mark it as reviewed with `ddx doc stamp`. They commit the
files themselves. A coding agent in the same repository uses the same commands.

## Target Market

| Attribute | Description |
|-----------|-------------|
| Who | A developer directing coding agents in local git repositories |
| Pain | Documents drift apart without anyone noticing, and agents act on the old ones |
| Current Solution | Folders of Markdown, a wiki, or instructions pasted into each session |
| Why They Switch | An agent followed a document that was wrong, and nothing had said so |

## Key Value Propositions

| Value Proposition | Customer Benefit |
|-------------------|------------------|
| Documents stay in git | Intent is reviewed and versioned like code |
| A graph of documents | A change shows what else it affects |
| Checks that need no model | The same input gives the same answer, at no cost |
| One local browser | Documents and their links are readable across projects |
| A shared library | Personas, skills and templates are installed, not rewritten |

## Success Definition

These are learning indicators, not delivery gates.

| Metric | Target |
|--------|--------|
| Primary KPI | A developer finds every document affected by a change with one command |
| Supporting metric | Documents can be read and checked with no server, account or network |

## Why Now

Coding agents shortened the time it takes to write code. The scarce thing is now
intent that stays clear and current from one session to the next. Agents read
documents literally, so a stale one does more harm than it used to.

## Lineage

- **Software factories.** Documents, templates and tools as a production line come
  from Greenfield, Short, Cook and Kent
  ([REF-007](references/REF-007-software-factories.md)).
- **Spec-driven development.** Specifications as the durable artifact is the stance
  of GitHub Spec Kit ([REF-005](references/REF-005-github-spec-kit.md)) and AWS Kiro
  ([REF-006](references/REF-006-aws-kiro.md)).
- **Small, relevant context.** Model output gets worse as the context fills
  ([REF-008](references/REF-008-lost-in-the-middle.md),
  [REF-009](references/REF-009-context-rot.md)). Short documents with explicit links
  let a reader load only what matters.

## Where DDx Sits

| Layer | Project | Owns |
|-------|---------|------|
| Documents | **DDx** (this repo) | Library, document graph, checks, document browser, personas, skill and plugin installation |
| Method | **HELIX** and others | Which documents exist, their templates, phases and gates |
| Agent runtime | **Fizeau** and others | Running an agent, choosing a model, recording a session |

These are neighbours, not parts of DDx. DDx calls neither of them. A method tool or
an agent calls DDx.

## What DDx Provides

- **Document library.** Personas, patterns, templates and other shared files, found
  and installed from one place.
- **Document graph.** Each document has an id and names what it depends on. A
  `.ddx.yaml` file beside a non-Markdown file gives it the same identity.
- **Checks.** What is stale, broken, duplicated or missing, and whether the prose is
  clear. They run without a model.
- **Document history.** What changed in a document, read from git.
- **Document browser.** A read-only local view of documents and their links across
  a few projects (FEAT-030).
- **Project installation.** `ddx init` and `ddx plugin install <name>` write to the
  project and not to the machine, unless the person asks for a shared install.
- **One `ddx` skill.** One place for an agent to learn DDx.

## What DDx Is Not

- **Not a workflow method.** It prescribes no phases, gates or document types.
- **Not an agent, and not a way to start one.** It knows no providers, models or
  accounts.
- **Not a tracker.** It stores, reads and recommends none. A document can link to
  work kept anywhere, with an ordinary link.
- **Not a git tool.** It reads history. It never commits, merges or changes git
  settings.
- **Not a server.** The document browser listens on the local machine while it is
  open. Nothing runs in the background.
- **Not a database.** Files in git are the source of truth. One exception is allowed:
  a local index that is derived from the files, can be deleted and rebuilt at any
  time, and is never read by the CLI to decide anything (ADR-030). It is a private
  PostgreSQL carried in the binary and a copy in the browser (PGlite), with nothing
  for the user to install. It exists to power the document browser (FEAT-030).
- **Not an editor.** People edit wherever they like.

## Design Philosophy

**Platform, not method.** A feature that needs an opinion about how a team works
belongs in a plugin.

**Changes travel in every direction.** A vision change moves down, a discovery in
code moves up. The document graph shows both.

**Plain files first.** A project that stops using DDx keeps everything it wrote, in a
form any editor can read.

**Remove before adding.** A feature without a known user is taken out.

## Strategic Fit

**Why us:** DDx came out of daily work with coding agents. The problems it solves are
the ones met there.

**Why now:** Document quality limits what agents can do well, and each team builds the
same small tools to manage it.

## Principles

See `docs/helix/01-frame/principles.md`.
