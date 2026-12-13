---
name: compare-prompts
description: Run the same task across several agent setups (models, tools, personas or prompt wordings) and compare the results in one report. Use for prompt variants, model comparison, quorum or consensus checks, and re-running a prompt under changed conditions.
---

# Compare Prompts

## 1. Pick one axis

Vary one of model, agent tool, persona or prompt wording. Hold the rest fixed.
To vary two, list the full matrix and label each arm.

## 2. Write the prompt with an output contract

```markdown
## Task
<the ask>

## Output
Verdict: <one line>
Reasoning: <2-6 sentences>
Findings:
- <finding>
```

## 3. Run the arms

Each arm gets a fresh context: a subagent, or an agent's non-interactive CLI
(for example `claude -p` or `codex exec`). Save each output to a file named for
the axis value (`claude.md`, `architect.md`), and its errors separately. Run at
least two arms.

## 4. Check every arm

An arm that errored, returned nothing or broke the output contract is reported
as failed, not left out.

## 5. Aggregate

- **Quorum:** apply `unanimous`, `majority` or `any`, and show every verdict.
- **Variant comparison:** tabulate verdicts and findings, mark the outliers,
  and leave the quality judgment to a person.
- **Re-run:** compare with the baseline and report what changed.

## 6. Report

State the axis, the prompt, the fixed conditions, each arm's output and the
aggregate.
