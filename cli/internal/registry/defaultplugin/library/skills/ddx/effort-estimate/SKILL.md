---
name: effort-estimate
description: Estimate the effort, complexity and risk of a spec, plan or task, with one or more independent estimators. Use before scheduling, breaking down or prioritizing work.
---

# Effort Estimate

## 1. Gather

The spec or task with its acceptance criteria, the governing artifacts
(`ddx doc deps <id>`) and the known constraints. Without them the estimate is a
guess; say so.

## 2. Ask with this contract

```markdown
Estimate this for a teammate. Lean pessimistic. Where an artifact is ambiguous,
say so instead of guessing.

| Dimension | Rating | Notes |
|---|---|---|
| Scope | XS / S / M / L / XL | |
| Novelty | Low / Medium / High | |
| Risk | Low / Medium / High | |
| Reversibility | Easy / Hard | |

Time: optimistic, likely, pessimistic.
Assumptions: every one the estimate depends on.
Risks: risk, likelihood, impact, mitigation.
Breakdown: steps, time and dependencies, if likely exceeds 4 hours.
Verdict: WELL_SCOPED | NEEDS_BREAKDOWN | UNDER_SPECIFIED
```

## 3. Cross-check large or novel work

For work over about a day, get a second estimate in a fresh context, from a
different model family if available.

- Time within one band: plan on the higher.
- Further apart: show both; do not average.
- Different risk or verdict: take the more cautious and record both reasons.

## 4. Record

Put the estimate next to the work in its plan document. NEEDS_BREAKDOWN: split
it (see the `ddx` skill, `reference/interactive.md`). UNDER_SPECIFIED: resolve
the gaps before scheduling.
