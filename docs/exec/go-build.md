---
ddx:
  id: EXEC-GO-BUILD
  depends_on:
    - FEAT-001
---
# Build the DDx CLI

From the `cli/` directory, run `go build -buildvcs=false ./...` to compile
all Go packages without embedding Git metadata.
