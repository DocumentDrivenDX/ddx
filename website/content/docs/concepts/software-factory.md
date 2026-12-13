---
title: Documents in a Development Workflow
weight: 6
---

Keep requirements, designs, and tests in documents the team can review.
Use DDx IDs and dependency links to show which requirements a design
addresses and which design a test covers.

Run `ddx doc validate` to check those links. When upstream material changes,
run `ddx doc stale` to find what needs review, then `ddx doc stamp` after
reading the affected documents. The browser gives reviewers a shared view
of the project’s documents and their relationships.
