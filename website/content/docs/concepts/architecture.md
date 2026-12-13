---
title: Document Graph
weight: 3
---

DDx reads the Markdown and YAML files in your checkout. A document’s
`ddx.id` identifies it, and `depends_on` links it to other documents.
`ddx doc validate` checks these links and reports missing documents and cycles.

`ddx doc browse` opens a read-only browser served by the CLI on the local
machine. Its index is derived from the checkout. Git provides document
revision history for `ddx doc history`, `ddx doc diff`, and `ddx doc changed`.

## Document folders

`ddx doc browse` and `ddx doc unresolved` use `docs/` when no roots are
configured. To include other folders, put `roots: [path/to/documents]` in
`.ddx/graphs/project.yml` using project-relative paths. Both commands also
read HELIX roots from `.helix.yml`. Commands such as `ddx doc validate`
search the whole project when no graph roots are configured.

Project settings live in `.ddx/config.yaml`. Plugins add documents, templates,
prompts, and personas. Use the CLI to review and write document metadata,
and use Git to commit the changes.
