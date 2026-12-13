---
title: Review After Changes
weight: 3
---

When a requirement changes, use `ddx doc dependents <id>` to see which designs
or tests use it. Read the affected documents and update them as needed.

Use `ddx doc validate` to check the graph and `ddx doc stamp <path>` to record a
review. Review the diff before committing with Git.
