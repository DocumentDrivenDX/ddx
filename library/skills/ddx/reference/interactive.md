# Planning and Alignment

**Mode: `interactive-steward`.** Orient, plan, review, align and break down
work in conversation. Change no code. Change documents only when the user asks.

An explicit request to edit ("fix this", "implement this") is direct work, not
steward mode. "Review this" and "check against spec" go to
`reference/review.md`.

## Session brief

Note the goal, how much to get done, the constraints and whether the user wants
to plan, review, align or break down. Keep it in the conversation. Anything that
must persist goes in a document in the repository.

## Orient

Read the plan documents the user or project points to, then:

```bash
ddx doc stale
ddx doc validate
ddx doc changed --since <ref>
git log --oneline -20
```

Report what is done, what is open, what is stale and what blocks progress.

## Plan

Order the open items by priority and dependency. State what success looks like
and which steps need the user's consent.

## Fresh-eyes review

Re-read the branch or draft against its criteria and governing documents, as if
someone else wrote it. Return findings with file:line evidence and a verdict:
APPROVE, REQUEST_CHANGES or BLOCK. Suggest `adversarial-review` for high-stakes
changes; run it only if the user agrees.

## Fold guidance

For each item of feedback: accept it, reject it (name the conflicting document)
or mark it unresolved. Return the revised plan.

## Align specs

1. Find the governing artifact. If none is clear, ask.
2. `ddx doc deps <id>` and `ddx doc dependents <id>` for its neighbours.
3. Compare requirements with the documents and code.
4. Report each section as satisfied or diverged, and the change that would
   align it.

## Break down and make testable

Write the breakdown into a plan document in the repository. Each task must be
executable by someone who has only that task and the documents it cites:

- title that states the outcome
- governing artifact ids
- current state, with file:line for a defect
- files in scope, and what is out of scope
- acceptance criteria that name a test or command and its expected result
- tasks it depends on

Keep each task to one testable outcome in one subsystem, small enough for one
session.

Before calling a task ready, check that it is not too large, ambiguous,
unverifiable, missing a dependency, waiting on an unstated external blocker or
already done.
