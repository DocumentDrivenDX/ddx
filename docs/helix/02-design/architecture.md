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
    - FEAT-007
    - FEAT-011
    - FEAT-012
    - FEAT-015
    - FEAT-030
    - ADR-031
---
# DDx Architecture

[ADR-031](adr/ADR-031-ddx-is-a-document-tool.md) defines the product boundary.
The DDx CLI manages documents, their relationships and review state, and the
skills, personas and plugins that accompany them.

## Level 1 System Context

Developers and agents invoke DDx in a project directory. Plugins can contribute
documents, skills and templates. Git provides the project root and document
history. Developers run agents through their own harnesses.

## Level 2 Container Diagram

- The Go CLI reads project files and configuration and runs document checks.
- `ddx doc browse` opens a local, read-only browser served by the same binary
  over loopback. The browser build lives in `cli/internal/docbrowser/web`.
- The browser uses a derived index. The checkout remains the source of truth.

The browser design and release bundle are described in
[SD-026](solution-designs/SD-026-document-browser.md).

## Data Flow

The document graph reads YAML frontmatter and links downstream documents to
their dependencies. Validation checks that graph. Staleness compares review
hashes with current content. History, diff and changed read from Git.

Commands that install, update, initialize or stamp files use the safe writer.
Its lock and backups cover file changes described in
[FEAT-015](../01-frame/features/FEAT-015-installation-architecture.md).

## Deployment

Release jobs build the browser from its locked Bun dependencies, verify its
asset references and embed the verified bundle in the Go binaries.

## Migration

The [scope plan](plan-2026-12-12-ddx-scope.md) sequences the tracker removal.
Older execution worktrees and records stay on disk through the upgrade.
Tracker records and evidence committed by earlier releases remain in Git
history. The document browser keeps its separate loopback listener.
