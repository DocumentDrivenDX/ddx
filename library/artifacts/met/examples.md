# Metric document example

This document describes a measurement captured by CI.

```markdown
---
ddx:
  id: MET-001
  depends_on: [TP-001]
metric:
  schema_version: 1
  unit: ms
  direction: lower-is-better
  source: external
  scope: global
---
# Test suite wall time

Measure the elapsed time of the test command on the reference runner.
Record the runner, test flags, and cache state alongside the CI result.
Compare observations made under the same conditions.
```
