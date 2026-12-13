# Personas and Plugins

## Personas

A persona is a reusable statement of one role's standards. The default `ddx`
plugin ships:

- `code-reviewer` — security-first review with structured verdicts
- `test-engineer` — stubs over mocks, real end-to-end tests, baselined
  performance
- `implementer` — YAGNI, KISS; ships tests with code
- `architect` — opinionated on when to use each pattern
- `specification-enforcer` — refuses drift from governing artifacts

```bash
ddx persona list                # available personas
ddx persona show <name>         # formatted summary
ddx persona bind <role> <name>  # write a binding to .ddx/config.yaml
ddx persona bindings            # current role → persona map
```

To use a persona, put the body of its file in the agent's system prompt or at
the top of the prompt. `ddx persona show` prints a summary, so read the file
when the exact text matters. Default personas are in
`.ddx/plugins/ddx/personas/`; if `ddx persona list` shows none, run
`ddx plugin install ddx`.

Workflows name a role (`code-reviewer`); the project's binding picks the
persona.

Custom personas go in `.ddx/plugins/<plugin>/personas/<name>.md`, not in
`.claude/skills/` or `.agents/skills/`.

## Plugins

```bash
ddx search <term>               # find packages
ddx plugin install <name>       # personas, prompts, patterns, templates
ddx plugin list                 # installed plugins
ddx plugin show <name>          # inspect one
```

These install project package resources. Agent-facing skills come from the
plugin marketplace; see **Install topology** in `SKILL.md`.
