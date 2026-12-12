---
ddx:
  id: helix.workflow.principles
  authoring:
    home: repo
  depends_on:
    - RSCH-001
    - RSCH-002
    - RSCH-003
    - RSCH-004
    - RSCH-007
    - RSCH-008
    - RSCH-009
---
# DDx Domain Principles

> For internal engineering principles, see [docs/dev/engineering-principles.md](../../dev/engineering-principles.md).

These are the choices that shape DDx as a document tool. Each names what DDx does
about it. Version 2, 12 December 2026 (ADR-031), removed "Work is a DAG",
"Right-size the model" and "Inspect and adapt": they described the work loop and the
tracker. Their research (RSCH-005, RSCH-006 and RSCH-010) stays on file.

## Principles

### Specifications come first

The specification is what a team maintains. Code is one rendering of it. When intent
lives only in chat history or pull request text, nobody can later say whether the
code is right, because the reason is gone.

**DDx response:** governing documents live beside the code, have an id, and name what
they depend on.

### A specification can be checked

A requirement nobody can check is a wish. Write it so that a command, a test or a
named observation can answer "is this true?".

**DDx response:** `ddx doc validate`, `ddx doc audit` and `ddx doc prose` give the
same answer for the same files. No model judges a document.

### History is the audit trail

Anyone must be able to see what a document said before, what changed, and when. Git
already records that. A second record inside DDx drifts from the first and fills the
repository.

**DDx response:** `ddx doc history`, `ddx doc diff` and `ddx doc changed` read git.
DDx keeps no log of its own.

### Give the reader the right context

A person or an agent works better with the few documents that matter than with all of
them. Links between documents are what make a small selection possible.

**DDx response:** short documents, explicit links, `ddx doc deps` and
`ddx doc dependents`, and a browser that follows those links.

### Depend on nobody's product

Vendors change prices, names and interfaces. A document tool that names one agent,
model, tracker or host gives that vendor a say in every project that uses it.

**DDx response:** plain files and standard git. DDx calls no agent, names no tracker,
and needs no account.

### Drift is debt

When one document changes and those that depend on it do not, the next reader must
guess which is right. Finding that must be mechanical, because nobody remembers to
look.

**DDx response:** `ddx doc stale` compares each document with the version of its
upstream it was last reviewed against.

### Touch only what was asked

A tool that commits, merges or repairs on a person's behalf will one day do it at the
wrong moment, and the loss is theirs.

**DDx response:** DDx writes only the files a command names, shows what it would
overwrite, and stops when the old content exists nowhere else. It never writes to
git.

## Tension Resolution

When principles conflict, apply the one whose violation would cause the worse outcome,
and note the choice where it was made.

- **Touch only what was asked** against **Drift is debt**: DDx reports a stale document
  and does not fix it.
- **Give the reader the right context** against **Specifications come first**: split a
  long document rather than leave out a requirement.
