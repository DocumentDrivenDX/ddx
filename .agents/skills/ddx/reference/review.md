# Review

Use for "review this" and "check against spec". For "review with fresh eyes" or
"fold in this guidance and review again", see `reference/interactive.md`.

Review is read-only. Edit only after the user asks for fixes.

## Steps

1. Identify the target: a document, a diff or a change set.
2. Identify what it must satisfy: acceptance criteria and the governing
   artifacts. `ddx doc deps <id>` lists a document's upstream.
3. For documents, run `ddx doc validate`, `ddx doc stale` and
   `ddx doc prose <path>`.
4. Grade each criterion with evidence.

## Output

```
## Review: <target>

### Verdict: APPROVE | REQUEST_CHANGES | BLOCK

### Per criterion
1. <criterion>
   Verdict: APPROVE | REQUEST_CHANGES | BLOCK
   Evidence: <file:line, test output, diff hunk, or "not verifiable">

### Summary
<1-3 sentences>

### Findings
<detail; omit when there are none>
```

**No verdict without evidence**, APPROVE included. REQUEST_CHANGES names the
change needed. BLOCK gives the reason. A criterion that cannot be checked is
marked "not verifiable" and reported as a defect of the criterion.

Review the diff or the document as it is, not what it was meant to be.

## Several reviewers

For migrations, security, API contracts, auth or a disputed design, use the
`adversarial-review` skill. One reviewer is enough for routine work. When
reviewers disagree, show both verdicts.
