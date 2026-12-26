# DDx Agent Instructions

Read governing documents before editing. Use read-only review or planning unless the user authorizes implementation.

## Comment and suppression contract

- Comments are only for URL-backed external quirks, Rust `// SAFETY:` notes, non-obvious `@covers`/`ADR-`/`CONTRACT-`/`TD-` references, public API docs for externally consumed libraries, license headers, and build or codegen directives.
- Every suppression must carry a reason.
- No comments about history, bead IDs, review findings, section dividers, commented-out code, or unlinked TODOs.
- Check added lines with `make check-comments` against the merge base.

## CI Green Policy (standing)

**Keep `main` CI green.** Upstream CI is a load-bearing gate for
this repo; a red main line is a regression to fix, not background noise.

- **Before landing changes that touch `cli/`:** run the packages you changed
  (`cd cli && go test ./<pkgs>/...`) and prefer `lefthook run pre-commit` on
  the staged set. Do not push knowing the suite is broken.
- **When CI is red on main or a PR you own:** diagnose the failing checks first
  (`gh run view <id> --log-failed`). Fix root causes; do not paper over with
  skipped suites or disabled hooks.
- **Known failure classes to watch:**
  - Latency-budget tests skip under `-race` and `-short`; the pollution-guard
    step must not re-enforce those budgets without race (shared runners flake).
- **Prevention over hope:** if a class of failure lands twice, add a
  pre-commit and/or CI lint/test so it cannot silently recur. Prefer the
  existing `cli/tools/lint/*` + lefthook patterns.
- **Do not merge with red CI checks** on the PR unless the operator
  explicitly waives it. Pre-existing Security/Demos reds on main are separate
  from the PR CI gate unless they block merge policy.

## CLI Development

- On agent/worker-only hosts, use `cd cli && make install-cli` to refresh the
  binary without rebuilding the embedded frontend.
- Keep `make install` for the full embedded build path.

## Skill Policy

- Treat `SKILL.md` frontmatter as a strict interface, not freeform metadata.
- Published DDx skills must use top-level YAML frontmatter fields `name` and `description`.
- Use `argument-hint` only when the skill accepts a trailing positional or shorthand invocation hint.
- Do not use nested `skill:` frontmatter for DDx repo skills.
- Run `ddx skills check [path ...]` for reusable validation across repo skills and plugin skills.
- Run `make skill-schema` after editing any file under `skills/*/SKILL.md` or `cli/internal/skills/*/SKILL.md`.

## Reviewer Mode

- When a task explicitly calls for no-tool reviewer mode, keep the pass
  read-only and evidence-based. That convention is the structured-evidence
  review mode described in TD-033; do not attach tools mid-pass.
- Prefer the supplied artifacts and repo files over exploratory tool use.
- If you need a factual citation, point to the smallest relevant file:line
  span and avoid broad re-reading of unrelated context.

<!-- DDX-AGENTS:START -->
<!-- Managed by ddx init / ddx update. Edit outside these markers. -->

# DDx

This project uses [DDx](https://github.com/DocumentDrivenDX/ddx) for
document-driven development. Use the DDx skill for documents, personas,
and review.

## Working with documents

- Read governing documents before editing. Use `ddx doc deps <id>`
  to find the documents a specification depends on.
- Review and plan without edits unless the user authorizes implementation.
- Run `ddx doc validate` to check the document graph and
  `ddx doc stale` to find documents that need review.
- Review changes and commit project settings and documents with Git.
- Preserve commit IDs on branches with historical execution audit trails.
<!-- DDX-AGENTS:END -->
