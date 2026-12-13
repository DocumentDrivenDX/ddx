---
name: adversarial-review
description: Run an adversarial review of a plan, spec, document, code change or PR with several independent reviewers under critic-only framing, then aggregate the findings. Use when you want pressure-testing against a single model's blind spot, high-stakes review, or multi-round critique before committing to a direction.
---

# Adversarial Review

Pressure-test a target with independent critics and aggregate what they find.

## When to use

- Plans and specs before implementation.
- Migrations, auth, API contracts, security surface.
- A disputed design.

Routine work needs one reviewer, not this.

## 1. Prepare one prompt file

```markdown
You are a critic, not a validator. Find every way this could fail, every
constraint it leaves undefined, every assumption it does not state and every
interface it leaves ambiguous. BLOCKING means it would cause rework, a
migration hazard or two readers building different things. Do not praise.

## Target
<the plan, spec excerpt or diff>

## Governing artifacts
<ids and paths>

## Question
<what you want pressure-tested>

## Output
| Severity (BLOCKING, WARNING, NOTE) | Area | Finding | Evidence |
|---|---|---|---|

Verdict: APPROVE | REQUEST_CHANGES | BLOCK
Summary: <2-4 sentences>

Every finding cites a line, a section or a named gap.
```

For the strictest check, add the body of the `specification-enforcer` persona.

## 2. Run reviewers independently

Two or three reviewers, each in a fresh context, none seeing another's output,
from different model families where available: subagents, or other agents'
non-interactive CLIs (for example `claude -p` and `codex exec`). Save each
output to its own file. A reviewer that fails or returns nothing is reported as
failed, not dropped.

## 3. Aggregate

1. BLOCKING from any reviewer stops the change.
2. WARNING shared by two or more counts as BLOCKING.
3. WARNING from one: weigh it yourself.
4. NOTE: record it.

Show disagreements with both verdicts.

## 4. Iterate

Revise and re-run until no reviewer returns BLOCKING and every WARNING is fixed
or accepted by the user. Report the number of rounds and the final verdicts.
