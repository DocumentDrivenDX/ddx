---
title: Features
description: "DDx platform capabilities — stable, beta, and planned."
---

DDx is a focused set of platform primitives for AI-assisted development. Each capability below carries a maturity badge so you can tell what is solid today from what is still in motion.

## Artifact Graph {#artifact-graph} {{< maturity "beta" >}}

![Artifact graph view](/ui/feature-artifact-graph.png "Artifact graph — planned UI")

Documents are not the only thing a project ships. Diagrams, screenshots, schema files, fixtures, generated assets — all of them carry meaning, and all of them drift. DDx treats every artifact as a first-class node in a single graph: markdown documents directly, and non-markdown files (graphics, diagrams, binaries) through a `.ddx.yaml` sidecar that records kind, provenance, and links.

The graph exists to answer two questions:

- **Drift visibility** — which artifacts have moved out from under the documents that reference them, and which references now point at stale or missing targets?
- **Impact analysis** — if you change this spec, which features, beads, diagrams, and downstream artifacts are implicated?

```
ddx doc graph         # show the artifact graph
ddx doc audit         # surface drift and broken references
```

This is the spine the rest of the platform hangs from. Beads reference artifacts; executions produce artifacts; reviews assess artifacts. Keeping the graph honest keeps everything else honest.

## Beads & DAG {#beads-dag} {{< maturity "stable" >}}

![Bead list with dependency tree](/ui/feature-beads-dag.png "Beads and dependency DAG — planned UI")

Beads are the atomic unit of work. Each one carries a title, description, acceptance criteria, labels, state history, and a typed dependency edge to other beads. The dependency graph is a DAG, not a list: `ddx bead ready` returns only beads whose prerequisites are closed, so the queue is always a correct-by-construction work front.

```
ddx bead create "Add login endpoint" --ac "returns 200 on valid credentials"
ddx bead dep add <child> --on <parent>
ddx bead ready
ddx bead tree <id>
```

## Document Browser {#queue-drain}

Use `ddx doc browse` to browse documents, metadata and links in a local browser.

## Evidence Capture {#evidence-capture} {{< maturity "stable" >}}

![Execution evidence bundle](/ui/feature-evidence-capture.png "Evidence capture bundle — planned UI")

Every execution writes a bundle under `.ddx/executions/<timestamp>-<hash>/` with the prompt, the agent transcript, token and cost telemetry, the diff produced, and the merge outcome. Evidence stays in the repository, attached to the commit, so future reviewers (human or model) can reconstruct what happened without rerunning the agent.

```
ddx exec log <run-id>
ls .ddx/executions/
```

## Skills {#skills} {{< maturity "beta" >}}

![Skill listing](/ui/feature-skills.png "Skills — planned UI")

Skills are reusable, agent-invocable capabilities packaged alongside the project. They install under `.agents/skills/` and `.claude/skills/` and become available to any harness that supports skill discovery. Plugins ship skills the way they ship templates and prompts — versioned, project-local, no global state.

```
ddx plugin install <plugin-name>     # plugins can carry skills
ls .claude/skills/
```
