# Documents — Graph, Checks, History

## Frontmatter

```yaml
---
ddx:
  id: FEAT-001
  depends_on:
    - PRD-001
---
```

A command that takes `<id>` takes the `ddx.id` value.

## Read the graph

```bash
ddx doc graph [--json]        # every artifact and its edges
ddx doc show <id> [--json]    # one artifact's metadata and status
ddx doc deps <id>             # what it depends on
ddx doc dependents <id>       # what depends on it
```

## Check

```bash
ddx doc validate              # cycles, missing dependencies
ddx doc audit                 # duplicate ids, missing dependencies, broken paths
ddx doc unresolved            # references that do not resolve
ddx doc stale [--json]        # artifacts to re-review
ddx doc prose --changed       # prose quality of changed Markdown (advisory)
ddx doc prose <path>...
```

## Resolve staleness

1. `ddx doc stale` to list the artifacts.
2. For each one, `ddx doc deps <id>`, then `ddx doc diff <upstream-id>` to see
   what changed upstream.
3. Edit the artifact if the upstream change affects it.
4. `ddx doc stamp <path>` once it is reviewed. Commit the result.

Do not stamp an artifact to clear the list.

## History

```bash
ddx doc changed --since <ref> [--json]   # artifacts changed since a git ref
ddx doc history <id> [--since <ref>]     # commit log of one artifact
ddx doc diff <id> [<ref1>] [<ref2>]      # content diff
```

## External-tool artifacts

For an artifact with `ddx.authoring.home: external-tool`:

```bash
ddx artifact check-out <id>   # body is not dependable while edited in the tool
ddx artifact check-in <id>    # extract the committed export into the body
```

Check-in reads the file at `ddx.authoring.export` (`.pptx`). Export and commit
it first. Edit the content in the tool, not in the Markdown body.

## Browse

```bash
ddx doc browse [--port <n>] [--project name=path]
```

Serves a temporary copy of the documents on the loopback interface until
stopped.

## Other

`ddx doc migrate [path]` rewrites legacy `dun:` frontmatter to `ddx:`.
