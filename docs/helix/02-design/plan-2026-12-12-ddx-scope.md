---
ddx:
  id: plan-2026-12-12-ddx-scope
  authoring:
    home: repo
  depends_on:
    - ADR-031
  status: accepted
---
# Plan: make DDx a document tool

Written 12 December 2026 against `834e35dfb3`. It carries out
[ADR-031](adr/ADR-031-ddx-is-a-document-tool.md) and replaces two earlier drafts, one
for git, agents and the server, and one for the tracker. An independent review of both
is worked in.

## Scope

DDx keeps the document library and graph, checks, document history, the document
browser, personas, skills, plugins and installation. The work loop, the server, the
tracker, agent calls and every write to git go. DDx names no replacement for the
tracker and reads no tracker data.

| | Now | After | Change |
| --- | ---: | ---: | ---: |
| Go production lines in `cli/` | 218,503 | about 31,000 | −86% |
| Go test lines in `cli/` | 233,244 | about 37,000 | −84% |
| Web source lines | 40,678 | about 2,000 before pull request 72 | −95% |
| Go modules linked into `ddx` | 73 | 24 before pull request 72 | −49 |
| npm packages named directly | 40 | about 12 | −28 |
| Run records in the checkout | 9,723 files, 2.2 GB | 0 | −2.2 GB |
| Specifications turned into stubs | – | 78 documents, about 25,900 lines | |

"After" is a sum over packages and command files, not a measured build.

## Data that must not be lost

These rules come before the order of work.

1. **DDx never touches another project's records.** No pull request here deletes,
   converts or rewrites `.ddx/beads.jsonl`, its archive, attachments, metrics or run
   records in a project that uses DDx. There is no converter and no migration command.
   After the upgrade those files are ordinary files that DDx ignores.
2. **The last release with the tracker must stay available.** The newest published one
   is `v0.6.2-alpha164` from 21 August 2026. Projects that still work from a tracker
   stay on it. The release note says this first.
3. **History holds what was committed and nothing else.** Ignored and uncommitted files
   exist only on disk. Two private checkouts have broken git folders, and copies of one
   project hold different trackers. Pull request I therefore waits for a checked private
   copy of every tracker, as described there.
4. **Stop the writers before removing their locks.** `ddx work --watch` fetches, merges
   and pushes tracker state by itself (`cli/cmd/work.go:99-100`). Tracker commits and
   `internal/gitlock` therefore stay until the loop and `ddx sync` are gone.
5. **Keep the merge protection.** The `merge-policy` hook and the rule against rewriting
   commits stay. Old records point at commit ids.
6. **Old settings are kept on disk.** The settings schema refuses unknown keys. Retired
   keys must load, be ignored, and survive a save. A key that never existed still fails.
   Test project and machine-wide settings, and state kept outside the checkout.
7. **An update may not destroy local work.** `ddx update` used to ignore untracked files
   and git errors, and then clean folders (`cli/cmd/update.go:102-113`, `:383-396`).
   Nobody should be told to run it again in a project until pull request C ships.

## Implementation slices

Nine pull requests. Each leaves `main` working, carries its own specifications,
generated command pages, tests and dependency files, and can be reverted alone. Line
counts are production/test Go.

| | Pull request | Size | Waits for | Model |
| --- | --- | ---: | --- | --- |
| **A** | Record the decision | specifications only | – | Large |
| **B** | Take the run records out of the checkout | −9,723 files | A | Small |
| **C** | DDx stops writing to git when it sets up, installs, updates or stamps. **Built, not merged yet** | about +1,740/−2,100 | – | Large |
| **D** | Give the document browser its own folder | 18 files moved, about 200 lines | pull request 72 | Medium |
| **E** | Delete the server, its pages and the work loop commands | −98,700/−58,900 and −38,700 web lines | C, D | Medium |
| **F** | Delete the agent package and the remaining commands around it | −69,400/−109,400 | E | Medium |
| **G** | Delete the tracker | −17,300/−22,700 | F and the updated acceptance-check callers | Medium |
| **H** | Shrink what is left, fix the public text | −2,100/−5,000 or more | G | Large |
| **I** | Take DDx's own tracker data out of the checkout | about 2,200 files, 47 MB | G, and the three gates listed there | Small, after a person checks the gates |

**At the same time:** A, B, C and D touch different files. B is reviewed on top of A. D
only waits for pull request 72. I can run beside H once its gates are met. E, F and G
must follow each other, because each removes the last importer of the next.

**Reviewing a large deletion.** E, F and G each have two commits. The first changes the
callers and is read line by line; expect a few hundred lines. The second deletes whole
folders and is checked by a file list and a build.

### A. Record the decision

- **Files:** ADR-031, vision 3.0.0, PRD 5.0.0, feature registry, principles, this plan.
- **Proof:** `ddx doc validate` and the specification check report nothing new.

### B. Run records

- **Files:** remove `.ddx/executions`, `.ddx/runs` and `.ddx/plugin-dispatches`. Ignore
  the last one too, so that none comes back. Change the references in ADR-023, the
  failed-attempt reviews and the bead authoring template to permanent links into
  history. Three audit files that ADR-023 cites left `main` on 10 May 2026 already, so
  their links name an older commit. ADR-031 gains a section on reading an old record.
- **Proof:** no tracked file under those folders. A sample record read from history has
  the same content as before. Every changed link names a path that exists at the linked
  commit.
- **No archive gate:** every deleted file is committed, so history keeps it, and ignored
  files stay on disk.
- **Note:** history is not rewritten, so clones stay at about 635 MB.

### C. No git writes on set-up, install, update and stamp

- **Files:** the new writer `cli/internal/safewrite`; `cli/cmd/init.go`, `install.go`,
  `update.go`, stamp and migrate in `doc.go`, `cli/internal/registry`, settings loading and saving; FEAT-012, FEAT-015, SD-012.
- **Rule:** never ask git, always back up, one writer. These commands do not ask git
  whether a file may be replaced, and git never stops them. One writer makes every
  change under one lock. It copies the old file to a backup folder outside the project
  before it replaces or removes it. FEAT-015, Safe Writes, has the details.
- **Scope:** no commits and no `extensions.worktreeConfig`; settings round trip for
  retired keys. Tracker commits stay until G (rule 4). The server's own plugin and
  document actions do not use the writer; E deletes them in the same release.
- **Proof:** in a test repository, each command leaves `HEAD`, branches, tags and
  `.git/config` unchanged. Every replaced file has a whole backup, whatever git knows
  about it. A failed backup, a failed write or a kill at any step leaves the old file
  whole, and two runs at once do not mix. A settings file with every retired key is
  loaded and saved.

### D. Document browser in its own folder

- **Files:** move `frontend/browser`, `frontend/src/browse`, their packages and the embed
  code out of `cli/internal/server` into `cli/internal/docbrowser/web`. Move
  `release_workflow_test.go`, which guards the release and not the server. Amend ADR-002.
- **Not before pull request 72 merges.** It owns `doc_browse.go`, FEAT-030 and SD-026.
- **Proof:** `go list -deps ./internal/docbrowser` shows no server package. The browser
  tests pass, and `ddx doc browse` opens from a release-style build.

### E. Server, pages and work loop commands

- **Why together:** the two depend on each other. The loop commands import the server
  (`try.go:20`, `coordination_bootstrap.go:12`, `execute_loop_shared.go:22`), and the
  server starts `ddx work` and imports the agent package. Server first would mean
  rewriting loop code that goes next. Loop first would leave a server whose workers
  cannot start. Together, those files are deleted whole and nothing is rewritten.
- **Folders:** `cli/internal/server` with the Svelte pages and GraphQL,
  `internal/federation`, `service`, `serverreg`, `artifacttypes` (only GraphQL imports
  it).
- **Commands:** `server`, `worker`, `try`, `work`, `run`. Their files in `cli/cmd` go
  whole: `server*.go`, `worker.go`, `try.go`, `work*.go`, `run.go`,
  `execute_loop_shared.go`, `coordination_bootstrap.go`, `active_work.go`,
  `startup_housekeeping.go`, `doctor_unjam.go` and the worker self-healing check.
- **Callers to change:** the background registration in `doc`, `bead` and `artifact`;
  `shared_helpers.go`; command registration and a version helper in
  `command_factory.go`; two checks in `doctor.go`; one helper used by `bead.go`. A trial
  compile without the command files found no other caller.
- **Left without a caller, so delete:** the binding manager in
  `internal/persona/binding.go`, and `SaveState` and `UninstallPackage` in
  `internal/registry`. All three write files without the safe writer. Tests in `cmd` and
  `registry` that prepare an install record with `SaveState` need another way.
- **Stays until F:** `internal/agent`, because `bead`, `exec` and `ac` still use it.
- **Stubs:** FEAT-002, 008, 010, 013, 020, 021, 026, 029; ADR-005, 006, 007, 021, 022,
  028, 029; SD-013, 019 to 022, 025; TD-029, 035, 038, 039, 040; API-001, 002; TP-002,
  021; four design notes on server pages; the bounded context concept. Amend FEAT-001 and
  the architecture document.
- **Dependencies:** `gqlgen`, `gqlparser`, `gorilla/websocket`, `tailscale.com`. Svelte,
  Tailwind, D3, the GraphQL packages, icons and fonts. Their steps in `ci.yml`,
  `heavy.yml`, `release.yml`, `security.yml` and the Makefile.
- **Browser build before deleting `cli/internal/server`:**
  - In `.github/workflows/release.yml`, give the browser a build step in
    `cli/internal/docbrowser/web` with a frozen Bun install. Publish only
    `cli/internal/docbrowser/web/build` and download to that path in both the
    release test job and the build matrix.
  - In `cli/Makefile`, remove the server’s `FRONTEND_*` variables and rules.
    Keep the browser build and asset checks in `frontend-build` and
    `frontend-verify`. In `web/release_workflow_test.go`, update
    `releaseFrontendPath`, `releaseArtifactRoot`, and the two-path upload
    rule for a single browser bundle. Remove the server verification fixtures
    and keep the checks for incomplete browser bundles.
  - In `.github/workflows/heavy.yml`, give the browser tests their own job
    with a frozen Bun install. Remove the legacy frontend steps and keep the
    release’s heavy-suite check. In `security.yml`, run the Bun audit from
    `cli/internal/docbrowser/web`. In `ci.yml`, keep the dedicated release
    workflow test pointed at `./internal/docbrowser/web`.
  - In `scripts/verify-full.sh`, revise the recorded command and the suite to
    run the browser tests from `cli/internal/docbrowser/web`. In
    `cli/cmd/doctor.go`, keep the browser’s `node_modules` check and remove
    the server path. Remove the server build exceptions in `.gitignore`
    and `lefthook.yml`.
  - In root `package.json`, remove the server design-token export and point the
    E2E script at the browser. Update the frontend instructions in `README.md`,
    `CLAUDE.md`, and `cli/cmd/CLAUDE.md` for the browser’s build and tests.
- **Proof:** `go list -deps .` shows none of those modules. A `doc` command opens no
  network connection. `ddx --help` lists no server or loop command. Tests in `cmd`,
  `docgraph`, `docbrowser` and `bead`.
- **Users:** the release note says to run `ddx server uninstall` with the old version
  first. A host that still has `.ddx/tsnet` must also remove that node from its network.
- **Implementation notes.** Demo 07 moved forward from G because its recording
  invoked the removed work command. It now validates and displays a document graph.
  The `server` settings block is retired through C's settings loader. The
  remaining `workers` settings are still used by agent code in F. The tracker
  status command still reads active-work evidence through `internal/activework`;
  F must remove that dependency before deleting the package.
- **Dependency validation.** The optional Truss browser build in D uses an
  external Go workspace with local replacements. The default release module
  was tidied with a temporary overlay excluding the Truss-tagged graph-store
  files. The source and build tags for the optional workspace stay in the tree.

### F. Agent package and the commands around it

- **Folders:** `cli/internal/agent` and its helpers (`activework`, `workerstatus`,
  `escalation`, `ratelimitpolicy`, `triage`, `agentmetrics`, `attemptmetrics`,
  `processmetrics`, `trackerpaths`, `scratchowner`), `exec`, `metric`, `checks`,
  `gitrepohealth`, three linters, `docker/attempt-runner`.
- **Commands:** `exec`, `metric`, `metrics`, `ac`, `log`, `status`, `sync`, `checkpoint`,
  `project`, `cleanup`, `artifact regenerate`. From the tracker: `replay`, `replay-bench`,
  `review`, `routing`, `metrics`, and the part of `bead doctor` that looks at attempts.
- **Acceptance checks stay.** Published skills call `bead lint`, `bead validate-ready` and
  `bead ac-check`. The first two need `internal/agent/preclaim_ac_quality.go` (164 lines);
  move it beside `internal/bead/accheck`. They go in G, after those skills have changed.
  If the skills have already changed when F starts, delete them here and skip the move.
- **Left without a caller, so delete:** `Install` and its helpers in
  `internal/skills/install.go`.
- **Keep:** `ddx doc history`, `ddx doc diff`, `ddx doc changed`, `ddx artifact check-in`
  and `check-out`.
- **Watch:** `command_factory.go:11-13` and `processmetrics` import the agent package in
  ways a search for command names misses. `scripts/test-doc-snippets.sh:36` calls
  `ddx status`.
- **Stubs:** FEAT-006, 014, 016, 019, 022, 023; ADR-024, 026; SD-005, 006, 014, 016, 023,
  024; TD-005, 006, 010, 024, 028, 032, 033, 037; TP-005, 006, 010, 014, 019, 020; two
  FEAT-006 test executions; MET-002. Amend FEAT-001, FEAT-012, MET-001 and the
  architecture document.
- **Dependencies:** `easel/fizeau` and all it brings (agent clients, telemetry, terminal
  emulation).
- **Proof:** no Fizeau line in `go.mod`. Every command in `ddx --help` runs its help.
  `doc history` and `doc diff` give the same output as before on fixed input. `bead lint`
  and `bead validate-ready` do too, if they stay. A search for code that starts a program
  finds only this list: git, the installer in `ddx upgrade`, the editor in `ddx persona`,
  Vale in `ddx doc prose`, the tool and network checks in `ddx doctor`, the document
  browser's own database, and the tracker's checks and hooks until G.

**Release gate: publish compatible skills.** The reviewed ddx-library changes
can be copied into Part G before publication. Publish the updated callers of
`bead lint`, `bead validate-ready`, `bead ac-check`, and `bead review` with
the combined release. These are the locations in the previously published
versions checked for Part F.

| Repository | File | Lines |
| --- | --- | --- |
| `DocumentDrivenDX/ddx-library` | `skills/ddx/reference/review.md` | 6, 22, 28, 145–146, 154 |
| `DocumentDrivenDX/ddx-library` | `skills/ddx/bead-breakdown/SKILL.md` | 85 |
| `DocumentDrivenDX/ddx-library` | `skills/ddx/SKILL.md` | 135, 153 |
| `DocumentDrivenDX/ddx-library` | `skills/ddx/adversarial-review/SKILL.md` | 23, 181, 201–202 |
| `easel/easel-skills` | `skills/sloptimizer/references/adapters-ddx.md` | 9–12 |
| `easel/easel-skills` | `plugins/all/skills/sloptimizer/references/adapters-ddx.md` | 9–12 |
| `easel/easel-skills` | `plugins/sloptimizer/skills/sloptimizer/references/adapters-ddx.md` | 9–12 |

**Part F implementation.** The tracker write lock moved to `internal/gitlock`
until G. Old worktree-root lookup remains for tracker claim reconciliation and
the init guard. `ddx doctor --fix` and the default Git repo health diagnostic
were retired. The independent Git config health hook stays. Earlier DDx
settings and execution data remain on disk. Fizeau already runs agents and
no code transfers to it under ADR-031. The currently recorded demos do not
invoke Part F commands. Demo 06 already requires the older `ddx agent` CLI and
is skipped in the recording workflow.

### G. Tracker

- **Skills:** the document-tool branch of ddx-library removes the old command
  calls. Sync the copies here. Publication gates the combined release.
- **Folders:** `cli/internal/bead`, `cmd/bead*.go`, `internal/gitlock`, `lockmetrics`,
  `jsonl`, the lock linter.
- **First move the file lock.** The safe writer uses it and stays. `lock_unix.go` and
  `lock_windows.go`, and `TryLock` with `errLockHeld` from `append.go`, move from
  `internal/jsonl` into `internal/safewrite` before `jsonl` is deleted.
- **Callers to change:** the `init` template and `AGENTS.md` block, `doctor`, the
  `.gitattributes` rules `init` writes, `bead` settings and `DDX_BEAD_BACKEND`, the DDx
  skill and its mirrored copies, the tracker hooks and scripts, the schema step in CI,
  `library/checks/go-production-reachability` and demos 04 to 07.
- **This repository's own rules:** `AGENTS.md` and `CLAUDE.md` tell agents to file and
  close beads. That text goes here, with the authoring template and the drain playbook.
- **Stubs:** FEAT-004, 028; ADR-004, 023; SD-004; TD-004, 027, 030, 031, 034, 041; TP-004.
- **Proof:** a search finds no tracker word in commands, help, settings, generated files
  or skills, outside the list of retired settings. `ddx init` creates no tracker file. A
  project that has `.ddx/beads.jsonl` passes `doctor`, `doc validate` and `install`, and
  the file's hash does not change.

**Part G implementation.** The shared advisory lock moved to `safewrite`.
The repository's historical data and merge guard stay in place. The optional
production reachability check detects unreachable functions without reading
old project records. Demos 04–06 now use the document graph and Git history,
and demo 07 remains the document quickstart. The pre-Part-C binary also
reports no personas after plain init in a fresh home. Installing the default
project plugin remains a separate step.

### H. The rest

- **Files:** `config`, `ddxroot` (no repositories or worktree list in the user's data
  folder: after G nothing calls `Path` and `JoinProject`, which create them), `doctor`, `evidence` (one constant moves to `docgraph`), unused parts of
  `internal/git`; hooks and scripts that guard deleted code; README, website,
  library skills, personas and prompts.
- **Release blockers.** Remove server guidance in `website/content/docs/concepts/_index.md`,
  `website/content/docs/concepts/architecture.md`, `website/content/docs/concepts/software-factory.md`
  and `website/content/docs/ecosystem/_index.md`. Update the recording at
  `website/static/demos/08-helix-quickstart.cast` only if the DDx quickstart
  runs on the document tool. The HELIX DDx install guide still requires the
  old commands, so H removes this recording. Update shipped skills that
  teach the retired commands before release.
- **Part F review found additional release blockers.** Update or retire
  `docs/exec-consumer-guide.md`, `docs/agent-execute.md`,
  `docs/docker-attempt-build-environments.md`, `docs/prose-quality.md:121`,
  `library/artifacts/met/{template,prompt,examples}.md`,
  `library/artifacts/operator-prompt/template.md:28`,
  `website/content/docs/concepts/architecture.md:187-190`,
  `website/content/docs/skills.md:40,57`, `website/content/features/_index.md:50`,
  `scripts/test-doc-snippets.sh`, `scripts/capture-omlx-fixture.sh`, and
  `scripts/eval-skill.sh`, and the former full-journey prompts in
  `scripts/demos/prompts/`. Clean up stale comments in
  `cli/cmd/artifact_authoring.go:254`, `.gitignore:480`, and `lefthook.yml:31`.
  Part G removed the retired worktree diagnostic in `cli/cmd/doctor.go:1043`
  and the acceptance settings in `cli/internal/config/types.go:57` identified
  by the Part F review.
  Drop the unused evidence helpers in `caps.go`, `diff.go`, and
  `DelimitUntrustedData`, plus `ddxroot.SetMasterWorktree` and the unused config
  helpers `ResolveLibraryResource`, `NewConfigLoader`, and `DetectConfigFormat`.
- **Keep:** `internal/git/exec.go`, the repository lookup, and the `merge-policy` hook.
- **Part G review follow-up.** Refreshing shipped skills removes only retired
  paths confirmed in the old skill inventory. The safe writer backs them
  up, the preview lists removals, and custom additions and links stay put.
  The named release blockers also include the old tracker-only guides,
  `.helix/context.md`, `docs/dev/engineering-principles.md`, and persona examples.
- **Proof:** the site builds and has no command page for a removed command. The three trial projects below pass.

### I. DDx's own tracker data

- **Files:** `.ddx/beads.jsonl`, `beads-archive.jsonl`, `attachments`, `metrics`,
  `lifecycle-schema.json`, and the matching `.gitattributes` lines.
- **Gate 1, the copy.** A private copy, kept outside every repository, holds every
  tracker found: DDx's own and those of other projects, with archives, attachments and
  ignored files. Where copies of one project differ, each copy is kept. The writers were
  stopped while it was made. Every file's hash matches its source. One tracker record and
  one attachment were restored from the copy and compared.
- **Gate 2, the readers.** Everything known to read a live tracker file has switched to
  something else or been removed: DDx's own document index and demo checks, hooks and
  library check; HELIX's digest scripts, test and demo checks; and the document index
  check in one private project.
- **Gate 3, the open items.** Each of DDx's 12 open items is done, dropped, or written
  down in a document.
- **Proof:** the same record and attachment can be read from git history.

## Who has to change something

| User | Change | Before |
| --- | --- | --- |
| HELIX | Its context digest scripts and test read the tracker file directly, the recorded demos assert `ddx bead` commands, and its install document teaches the queue. The install tests keep working | pull request I |
| `ddx-library` | The `ddx` skill, its tracker and work pages, and `evals/routing.jsonl:7-14` | the release |
| `easel-skills` | Three copies of the sloptimizer adapter call `bead lint`, `validate-ready`, `ac-check` and `review`; `doc prose` stays. The adversarial-review adapter offers `ddx run` beside two other ways | the combined release |
| Private projects with a live queue | Two have large ones: 185 and 56 open rows with dependencies. They stay on the old release or move their work themselves | upgrading |
| One private project | Its CI checks an index kept in the tracker file. The check reads the file itself and does not need DDx. The project replaces the check or takes over the file | pull request I |
| `stemma` | Nothing found | – |

DDx changes none of these repositories. Someone must tell their maintainers before the
release.

`ddx persona show` prints a formatted summary and not the exact text that `ddx run` sent,
so a script that wants the exact persona reads the persona file.

**Separate follow-ups, not part of this plan:** permission and time-limit flags in Fizeau's
`fiz`, and Windows release builds.

## Execution contract

- One local test job at a time on the shared Mac. Test the affected packages locally and
  leave the full suite to CI.
- The separate work on the full test suite should not repair tests in folders that E,
  F or G delete. Its fixes in kept packages merge first. Deleting a test never counts as a
  fix for something that stays.
- If a deletion shows a user nobody knew of, stop and ask. Add no compatibility layer.
- Pull requests C to H ship as **one release**, after H. I changes only
  this repository's data and can follow later. Nobody should receive a state between E and
  H.

## Validation plan

Every pull request: build, tests of the affected packages, `go mod tidy` with no
difference, the pre-commit hooks, the specification check, `ddx doc validate`, and
regenerated command pages, then CI.

Before the release, run the old and the new binary on read-only copies of DDx, HELIX and
one private project with old settings. `doc stale`, `doc validate` and `doc audit` must
agree.

## Continuation evidence

Each pull request states its real line counts, linked modules and binary size beside the
numbers above, and explains a difference of more than a fifth.

## Exit criteria

- No `ddx` command creates a commit, branch, tag, worktree or git setting.
- The binary links no agent, GraphQL or Tailscale package, and listens only for
  `ddx doc browse`.
- No command, setting, skill or generated file offers or reads a tracker.
- Links into withdrawn specifications resolve to a stub.
- Old run records and tracker rows can be read from history with the written steps.

## Risks and rollbacks

- **An unknown user.** The old release stays. Revert in the order G, F, E.
- **Someone upgrades a project with a live queue.** Its files are untouched. Installing
  the old release brings the commands back.
- **Old text misleads agents.** Until H, the installed skill and `AGENTS.md` in other
  projects still mention removed commands. Only C's safe update may refresh them.
- **Run records are public.** Anything in them stays readable in history after B. Removing
  it would need a rewrite, which ADR-031 rules out.
