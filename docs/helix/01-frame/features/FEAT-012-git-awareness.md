---
ddx:
  id: FEAT-012
  authoring:
    home: repo
  depends_on:
    - helix.prd
    - FEAT-001
    - FEAT-007
    - ADR-031
---
# Feature Specification: Git Awareness and Revision Control Integration

## Document history

- `ddx doc history <id>` lists the Git revisions of a graph document.
- `ddx doc diff <id> <ref>` compares a graph document with its contents at a Git ref.
- `ddx doc changed` finds graph documents changed in the selected Git scope.

These commands read Git history and working-tree contents. Git also provides
project identity for projects that store their state outside the checkout.

## Document and settings writes

`ddx init`, `ddx plugin install`, `ddx update`, `ddx doc stamp`,
`ddx doc migrate` and `ddx config` write files. The safe writer backs up files it
overwrites. The person reviews and commits those changes with Git.

## Tracker transition

The optional `git.auto_commit` setting still commits tracker changes made by
`ddx bead`. The tracker uses a shared write lock across linked worktrees.
`ddx init` includes guidance for committing DDx settings, documents, skills and
tracker data. Tracker-specific Git integration leaves with the tracker.

[ADR-031](../../02-design/adr/ADR-031-ddx-is-a-document-tool.md) withdrew the
execution worktrees, checkpoints, sync and automatic Git config repair. The
[upgrade notes](../../../../CHANGELOG.md) explain how to inspect leftover
worktrees and repair old Git settings.
