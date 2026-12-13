# build-fixture-repo

Reusable clean ddx-initialized git repo for tests, integration runs, and
acceptance demos. Avoids polluting the main DDx project when an example
workspace is needed.

## Usage

```bash
scripts/build-fixture-repo.sh <dest> [--profile minimal|standard|multi-project|federated]
```

Cleanup is the caller's responsibility (`rm -rf <dest>`).

## Profiles

| Profile | Layout | Seeded data |
| --- | --- | --- |
| `minimal` | `<dest>/.ddx/` | Configuration only |
| `standard` | `<dest>/.ddx/` | One feature document |
| `multi-project` | `<dest>/proj-a/` and `<dest>/proj-b/` | One feature document in `proj-a` |
| `federated` | `<dest>/hub/` and `<dest>/spoke/` | One feature document in `hub` |

Each project is its own git repo (`git init`, initial commit on `main`).

## Examples

```bash
# Operator walkthrough.
scripts/build-fixture-repo.sh /tmp/ddx-demo --profile standard
cd /tmp/ddx-demo && ddx doc graph

# Cross-project smoke.
scripts/build-fixture-repo.sh /tmp/ddx-mp --profile multi-project
ls /tmp/ddx-mp   # proj-a proj-b
```

## Go test helper

Tests should use `testutils.NewFixtureRepo` instead of calling the script
directly. The helper cleans up via `t.Cleanup`.

```go
import "github.com/DocumentDrivenDX/ddx/internal/testutils"

func TestX(t *testing.T) {
    projA := testutils.NewFixtureRepo(t, "minimal")
    // ... use projA as a real ddx-initialized project root.
}
```

For `multi-project` / `federated`, the returned path is the parent dir;
sub-projects live underneath (`proj-a`, `proj-b` / `hub`, `spoke`).
