---
ddx:
  id: FEAT-1
  depends_on: [a.prd, 'b:FEAT-1']
  inputs: ['node:a.prd', 'refs:b:FEAT-1', 'paths:x']
  links:
    - id: 'b:SD-1'
      kind: informed_by
---
# A Feature

[[a.prd]] [[No Such Page]]

![Figure](img/p.png)
