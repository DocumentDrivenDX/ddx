---
title: Features
description: "DDx platform capabilities — stable, beta, and planned."
---

## Document browser

Put your documents in `docs/` and run `ddx doc browse` from the project.
Follow links between requirements, designs, and tests in the local browser.
The browser's index runs on the Truss store built into DDx; it starts on
Linux (amd64, arm64) and Apple-silicon Macs as a non-root user.

## Links and review

Give each document a `ddx.id` in its YAML frontmatter and list its upstream
documents in `depends_on`. Use `ddx doc validate` to catch graph errors and
`ddx doc stale` to find documents that need review.

## History and artifacts

Read revisions with `ddx doc history` and compare versions with `ddx doc diff`.
Use `ddx artifact check-in` and `ddx artifact check-out` for files edited in
external tools.

## Personas and plugins

Install reusable personas, prompts, and templates with `ddx plugin install`.
Use `ddx persona list` to find personas and `ddx persona --bind` to assign them
to project roles.
