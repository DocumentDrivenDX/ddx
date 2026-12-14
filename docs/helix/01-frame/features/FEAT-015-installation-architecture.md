---
ddx:
  id: FEAT-015
  authoring:
    home: repo
  depends_on:
    - FEAT-001
    - FEAT-009
    - FEAT-011
---
# Feature Specification: DDx Installation Architecture

**ID:** FEAT-015
**Status:** In Progress
**Priority:** P0
**Owner:** DDx Team

**Covered PRD Subsystem(s)**: Install
**Covered PRD Requirements**: FR-10
**Cross-Subsystem Rationale**: None — single subsystem.

> **Update 2026-05-12 (single forward install model):** This feature is
> amended to remove all global/home plugin and skill installation behavior.
> The only DDx-managed file under a user's home directory is the DDx binary at
> `~/.local/bin/ddx` (plus shell PATH/completion setup when performed by the
> binary installer). DDx must not create or manage `~/.ddx`, `~/.agents`, or
> `~/.claude`.
>
> Plugin lifecycle commands are project-scoped and live under the `plugin`
> noun: `ddx plugin install`, `ddx plugin list`, `ddx plugin upgrade`, and
> `ddx plugin uninstall`. Top-level `ddx install <plugin>`, `ddx update
> <plugin>`, `ddx installed`, `ddx uninstall <plugin>`, `ddx outdated`,
> `ddx verify`, and generic `ddx update` are not part of the forward public
> interface.
>
> Registry plugin installs write real project files for clone portability.
> Local developer plugin installs use symlinks intentionally: `.ddx/plugins/<name>`
> links to the local checkout, and `.agents/skills/<skill>` plus
> `.claude/skills/<skill>` link directly to that checkout's skill directory.
> Local overlays never update the plugin version pin and never auto-commit.
>
> **Update 2026-04-17:** The skill roster referenced throughout this
> document (ddx-bead, ddx-agent, ddx-install, ddx-status, ddx-review,
> ddx-run, ddx-doctor) reflects the pre-consolidation layout. Per
> FEAT-011, DDx now ships a **single portable `ddx` skill** with
> `SKILL.md` + `reference/*.md` (progressive disclosure, agentskills.io
> standard). The installation flow described below is still accurate
> in structure — binary separate from library, `ddx init` copies skills
> as real files, `ddx plugin install <plugin>` adds plugin-scoped content —
> but any reference to the 7-skill roster should be read as historical
> context. Sections that specifically describe the bootstrap
> allowlist are now ["ddx"] instead of ["ddx-doctor", "ddx-run"], and
> the stale-skill cleanup removes all old ddx-prefixed dirs (ddx-bead,
> ddx-run, ddx-agent, ddx-review, ddx-status, ddx-doctor, ddx-install,
> ddx-release) on init and update. See FEAT-011 for the current skill
> architecture.

## Overview

Redesign the DDx installation architecture with a clean separation of concerns:

- **install.sh** — binary only: installs `ddx` to `~/.local/bin/ddx` and may
  perform shell PATH/completion setup. It creates no DDx state directories.
- **ddx upgrade** — binary only: upgrades `~/.local/bin/ddx`. It never mutates
  project files, plugins, skills, beads, or docs.
- **ddx init** — project bootstrap only: writes `<projectRoot>/.ddx/`,
  `<projectRoot>/.agents/skills/`, `<projectRoot>/.claude/skills/`,
  `AGENTS.md`, and `CLAUDE.md` as project files.
- **ddx plugin install <name>** — registry plugin install: writes real project
  files under `<projectRoot>/.ddx/plugins/<name>/`, installs plugin skill
  project files, and records plugin state in `<projectRoot>/.ddx/plugins.yaml`.
- **ddx plugin install <name> --local <path>** — developer overlay: symlinks
  project-local plugin and skill paths to the local checkout. It never updates
  the registry version pin and never auto-commits.
- **ddx plugin list / upgrade / uninstall** — project plugin lifecycle only.

DDx does not install skills, plugins, or plugin state into `$HOME`.

## Scope Invariant

**Machine scope:** `install.sh` and `ddx upgrade` may write only the DDx binary
to `~/.local/bin/ddx` and installer-owned shell integration. They must not
write `~/.ddx`, `~/.agents`, or `~/.claude`.

**Project scope:** DDx-managed project content lives under the repository:
`.ddx/` (plugins, config, versions), `.agents/skills/`, `.claude/skills/` (installer outputs),
`AGENTS.md`, and `CLAUDE.md`.

**Registry plugin installs:** install real files for clone portability and
cross-platform safety.

**Local plugin overlays:** intentionally use symlinks because they are
machine-local developer state. Local overlays are detected by
`.ddx/plugins/<name>` being a symlink.

**Manifest validation:** Plugin manifests whose install targets begin with
`~` are invalid. Targets must be project-relative paths under `<projectRoot>/`.

## No Legacy Home Compatibility

DDx does not migrate or read legacy home plugin state. Old `~/.ddx`,
`~/.agents`, and `~/.claude` layouts are outside the forward contract and may
be removed manually by users.

## Problem Statement

Legacy behavior this feature replaces:
- `install.sh` does too much (creates `~/.ddx/`, sets up symlinks)
- Top-level `ddx install helix` clones to user home (`~/.ddx/plugins/`), not project-scoped
- Symlinks aren't tracked by git, so project-local `.agents/skills → .ddx/skills` breaks on clone
- No separation between global installation and project-scoped plugin management

Desired behavior:
- `install.sh` does one thing: get the binary into PATH
- `ddx upgrade` upgrades only the DDx binary
- `ddx init` manages project bootstrap files
- `ddx plugin install/list/upgrade/uninstall` owns plugin lifecycle
- `ddx plugin install --local` creates a project-local symlink overlay for
  developer iteration

## Requirements

### Functional

#### install.sh (curl script)

1. **Binary-Only Installation**
   - Downloads `ddx` binary to `~/.local/bin/ddx`
   - Installs a prebuilt local development binary with
     `./install.sh --from-build [path]`, defaulting to `cli/build/ddx`
   - Sets up PATH in shell rc file
   - Sets up shell completions
   - Does NOT create `~/.ddx/`, `~/.agents/`, or `~/.claude/`

#### Repository Initialization (`ddx init`)

3. **Project Structure Creation**
   - Creates `.ddx/` directory with config.yaml, library structure, and versions.yaml
   - Installs the default `ddx` plugin through the embedded package installer
   - Produces `.agents/skills/ddx/` and `.claude/skills/ddx/` as **real files** (no symlinks)
   - All files are git-trackable for project portability

3a. **Bootstrap Skill Cleanup (Stale ddx-* Removal)**
   - Before copying bootstrap skills, scans each target directory (`.ddx/skills/`, `.agents/skills/`, `.claude/skills/`) for existing `ddx-*` subdirectories
   - Any `ddx-*` directory containing a `SKILL.md` that is **not** in the current bootstrap allowlist (`ddx`) is removed
   - Purpose: removes skills from older DDx versions that are no longer part of the bootstrap set
   - Only removes `ddx-*` prefixed directories; plugin skills (e.g., `helix-*`) are never touched
   - Silent: no user-visible output on cleanup; errors are ignored (non-fatal)
   - Runs on every `ddx init` invocation, including `ddx init --force`

4. **Pre-flight Check**
   - Verify `ddx` binary exists in PATH
   - If missing: warn user, suggest running install.sh

#### Plugin Installation (`ddx plugin install <plugin>`)

5. **Project-Scoped Plugin Install**
   - Default: downloads released tarball from plugin's GitHub releases
   - Version resolution for the default `ddx` plugin: a released binary
     installs it from its own release tag (the tag provably exists), and a dev
     build resolves the latest GitHub release. A failed lookup is a clear
     error rather than a fallback to the registry pin, because a pin can name
     a tag that was never published (0.4.7 once did, and the download 404'd).
     Other plugins resolve through the latest-release lookup and fall back to
     their builtin registry version if that lookup fails
   - Extracts real files to `$PROJECT/.ddx/plugins/<name>/`
   - Copies plugin skills as project files into `.agents/skills/<skill>` and
     `.claude/skills/<skill>`
   - Records project-local plugin state in `.ddx/plugins.yaml`
   - `ddx install <plugin>` is not the forward public interface and is not
     retained as a compatibility alias

5a. **Local Plugin Overlay (`ddx plugin install <plugin> --local <path>`)**
   - Validates the local plugin checkout before writing project paths
   - Replaces `.ddx/plugins/<name>` with a symlink to the absolute local
     checkout path
   - Replaces `.agents/skills/<skill>` and `.claude/skills/<skill>` with direct
     symlinks to the local checkout skill directory
   - Does not update `.ddx/plugins.yaml` version pin/state
   - Never auto-commits, and changes no git index flag or exclude file. The links
     appear in `git status` unless the project ignores them
   - Changes nothing in the checkout: scripts that the manifest declares executable
     are no longer marked so there, and the developer must do it
   - A declared script that cannot be prepared is an error, not a warning
   - Broken links in the checkout outside the linked skills are ignored
   - Local overlay detection is `os.Lstat(".ddx/plugins/<name>")` returning a
     symlink

5b. **Plugin Skill Stale Entry Pruning**
   - Before installing release skills, scans plugin-owned target skill entries
     and removes entries absent from the new plugin release
   - Removes only entries owned by the plugin being installed
   - Real bootstrap skills and other plugins' skills are never removed

5c. **Stale Install File Removal**
   - The plugin registry tracks the set of files written by each install
   - On registry reinstall or plugin upgrade, files from the previous install
     that are absent from the new install's file list are removed
   - Cleanup must use `os.Lstat` and must not follow symlinked plugin roots into
     a developer checkout

5d. **Safe Writes (`ddx init`, `ddx update`, `ddx plugin install`, `ddx doc stamp`, `ddx doc migrate`, `ddx artifact check-in`, `ddx artifact check-out`, `ddx persona`, `ddx config`)**
   - One writer (`cli/internal/safewrite`) changes every file, with and without
     `--global`. It never asks git, never stops because of git, and never commits
   - It protects against an ordinary user's mistakes, two ddx commands at once, and
     a kill or full disk at any moment. It does not protect against another program
     that keeps an old file open and writes to it during the replacement, or a
     hostile local process that swaps folders during the run
   - Downloads packages first, without the lock, so a slow download blocks nobody and
     a failed one changes nothing. Then takes the lock, reads what the write depends
     on, checks every destination, and writes. If another run has changed the install
     meanwhile, the command stops only when that run installed a different version
   - Writes only the files that the package or binary ships. Removes a file only
     when the install record names its exact path and the new package drops it.
     Other files in the same folders stay, and no folder is deleted or replaced
   - Leaves a file alone when its bytes and execute bits are already right
   - Replaces a file or link in this order: copy the old content to the backup
     under a partial name, sync and compare it, give it its final name; write the
     new content to a temporary file beside the target and sync it; compare the
     target with the backup and stop if it changed; rename the temporary file over
     the target. The target is never missing. A new file is created only if the
     path is still free
   - Never moves or deletes a file because its name looks like one of its own. A
     kill can leave a `.ddx-new-*` file beside the target, or a `partial-*` file in
     the backup folder that may be incomplete. Both are safe to delete
   - Keeps the permission bits of a replaced file, except that the execute bits
     follow the new one
   - Accepted limits: do not edit a file while ddx is replacing it, because a save
     in the last moment before the rename is lost. Extended attributes are not kept.
     A rename that changes only upper and lower case keeps the old spelling when the
     content is the same. A line break in a file name also breaks the displayed
     line. A disk without hard links cannot take new regular files, and the command
     stops
   - Resolves the project root, or the global and home skill folders, to real paths.
     Refuses a root or target inside `.git`, and below the root any link, nested
     repository, folder where a file belongs, or the reverse. A project may be
     reached through a link. A folder that ddx derives itself, such as
     `~/.agents/skills`, or that a package manifest names, may not lead into another
     checkout, neither to its top nor to a folder in it
   - An `AGENTS.md` or `CLAUDE.md` that is itself a link, dangling or not, is not read
     or changed. The command names it and goes on, and `--check` says the same
   - Backups go to a new folder per run,
     `${XDG_DATA_HOME}/ddx/backups/<time>-<random>/` (default
     `~/.local/share/ddx/backups/`). Only the user can read them, and they stay until
     the user deletes them. The command prints the folder when the first copy is
     done, so also when it fails later
   - One lock serves every ddx command of a user that changes project or settings
     files: `~/.local/share/ddx/write.lock`, also when `XDG_DATA_HOME` is set. It must
     be a regular file, never a link. A run waits up to 30 seconds
   - The exception is the server (`ddx server`): its plugin, document and role binding
     actions do not take the lock. Until the server is removed, do not use them while a
     ddx command runs. `ddx artifact regenerate` does not take it either and goes too
   - `ddx persona edit` without `--body` opens a copy in the editor. The result goes
     through the writer only when it is valid and the persona has not changed
     meanwhile. Otherwise the persona stays, and the message names the edited copy
   - Looking up the state folder of a project creates nothing. Tracker, run and server
     commands still create a git repository there until they are removed
   - `ddx persona load` stops with an error when `CLAUDE.md` is a link
   - Refuses a backup folder or lock inside `.git` or inside a folder that the
     command writes to, also in `--check`. The home folder itself can therefore not
     be a DDx project
   - If the home folder is a Git repository, backups and the lock show up there as
     untracked files. Add `.local/share/ddx/` to its `.gitignore`
   - A recorded file that cannot be removed safely stays in place and on record
   - `ddx update` refreshes the DDx block in `AGENTS.md` only when the block exists
     and no single plugin was named. It never adds the block
   - `ddx update --check` lists the same files and writes nothing
   - `ddx init --force` keeps every setting it was not told to change

6. **Plugin Manifest**
   - Records registry-installed plugins in `.ddx/plugins.yaml`
   - Tracks name, version, install source (release vs source), install date
   - Enables `ddx plugin list` to show project-scoped plugins
   - Enables `ddx plugin upgrade` to check for newer released versions
   - Local overlays are discovered from symlinked `.ddx/plugins/<name>` paths
     and shown as `local` even when no state entry exists

#### Version Tracking & Staleness Detection

9. **Project Version Stamp (`.ddx/versions.yaml`)**
   - System-managed file, separate from user config. Users never edit.
   - Written by `ddx init`. The person commits it alongside config.yaml; DDx does not
   - Contains single field: `ddx_version` — the binary version that initialized/last updated the project
   - Schema:
     ```yaml
     ddx_version: "0.3.0"
     ```

10. **Version Gate (pre-run, every command)**
    - If `.ddx/versions.yaml` does not exist → skip (not a DDx project, or pre-versioning)
    - If binary version is `"dev"` → skip (development builds bypass gate)
    - If binary version < project's `ddx_version` → **hard error, block execution:**
      ```
      Error: This project requires DDx v0.4.0 or newer (you have v0.3.0).
      Run 'ddx upgrade' to update your DDx binary.
      ```
    - Exempt commands: `upgrade`, `version`, `doctor`, `init` (must work even when binary is too old)
    - Runs in `PersistentPreRunE`, after config init, before update check
    - Pure string compare — no network, no disk beyond the config read

11. **Staleness Hints (post-run, every command)**
    - If binary version > project's `ddx_version` → soft hint:
      ```
      💡 Project skills from DDx v0.3.0 (you have v0.4.0). Run 'ddx init --force' to update.
      ```
    - Plugin staleness: compare `.ddx/plugins.yaml` entries vs `BuiltinRegistry()` → soft hint:
      ```
      💡 helix 1.0.0 installed, 2.0.0 available. Run 'ddx plugin upgrade helix' to update.
      ```
    - Runs in `PersistentPostRunE`, after existing update-available banner
    - Pure local comparisons — no network

12. **Force Refresh (`ddx init --force`)**
    - Overwrites `.ddx/versions.yaml` with current binary version
    - Overwrites existing skill files (currently `registerProjectSkills` skips existing files — must add `force` parameter)
    - Preserves user config in `.ddx/config.yaml`

#### Updates

7. **Binary Update (`ddx upgrade`)**
   - Checks GitHub for new ddx release (async, 24h cache via `~/.cache/ddx/last-update-check.json`)
   - Uses GitHub `releases/latest`, so prereleases do not trigger normal update detection unless intentionally promoted as the latest release
   - Version comparison must treat any hyphenated prerelease suffix as older than the matching stable release, with channel ordering `alpha < beta < rc < stable` and numeric ordering within the same channel (`rc2 < rc10`)
   - Downloads and replaces binary
   - After upgrade, next command in project shows staleness hint (correct: new binary > old `ddx_version`)
   - Dogfood installs of prereleases remain possible via explicit version selection, e.g. `DDX_VERSION=v0.3.0-rc1 curl -fsSL https://raw.githubusercontent.com/DocumentDrivenDX/ddx/main/install.sh | bash`

8. **Plugin Update (`ddx update [plugin]`)**
   - Checks plugin's GitHub releases for newer version; for the default `ddx`
     plugin a released binary instead moves onto its own release tag, and a
     failed lookup is an error when no valid registry pin exists
   - With a plugin name, updates that one registry-installed plugin
   - Without a plugin name, updates all registry-installed plugins and refreshes shipped skills; lookup failures are reported after the local refresh
   - Downloads new release tarball to `.ddx/plugins/<name>/` as real files
   - Reinstalls plugin skills as project files
   - Skips symlinked local overlays with explicit output:
     `helix is local-linked; skipped`

### Non-Functional

- **No Repo Bloat:** plugins live in `.ddx/plugins/` (gitignored or committed per user preference)
- **Git-Trackable Skills:** `ddx init` copies real files, not symlinks
- **Git-Trackable Versions:** `.ddx/versions.yaml` committed to git — teammates get version gate on clone
- **Local-Only Execution Evidence:** `.ddx/executions/<attempt-id>/` is the
  machine-local execute-bead attempt bundle defined in FEAT-006
  §"Execute-Bead Evidence Bundle". Per ADR-026, `ddx init` and runtime safety
  keep `.ddx/executions/` untracked; bundles are retention-bounded locally and
  survive beyond one machine only through an operator-configured external
  mirror. They are never committed merely to survive clones.
- **Local Symlinks Only:** symlinks are used only for `ddx plugin install --local`
- **Offline-First:** bootstrap skills work without network; version gate is local-only
- **Idempotent:** multiple runs of same command produce same result
- **Separation of Concerns:** `.ddx/config.yaml` for user preferences,
  `.ddx/versions.yaml` for DDx binary compatibility, `.ddx/plugins.yaml` for
  project-local plugin state

## Architecture

### Directory Structure

```
# Machine (via install.sh / ddx upgrade)
~/.local/bin/ddx

# Project (via ddx init + ddx plugin install helix)
project/
├── .ddx/
│   ├── config.yaml       (user preferences)
│   ├── versions.yaml     (system-managed: ddx_version)
│   ├── plugins.yaml      (project plugin state)
│   ├── library/
│   ├── executions/       (machine-local execute-bead attempt bundles; see ADR-026)
│   │   └── <attempt-id>/ (prompt.md, manifest.json, result.json, ...)
│   └── plugins/
│       └── helix/        (registry install: real files; local install: symlink)
│           └── skills/helix/
├── .agents/skills/
│   ├── ddx/              (real files, installed by package installer)
│   └── helix/            (registry: real files; local: symlink to checkout)
├── .claude/skills/
│   ├── ddx/              (real files, installed by package installer)
│   └── helix/            (registry: real files; local: symlink to checkout)
└── ...
```

### Command Matrix

| Command | Scope | What It Does |
|---------|-------|--------------|
| `curl install.sh \| bash` | Machine | Binary to `~/.local/bin/ddx` + PATH/completions |
| `ddx upgrade` | Machine | Upgrade only the DDx binary |
| `ddx init [--force]` | Project | `.ddx/` structure + built-in `ddx` skill + AGENTS/CLAUDE guidance |
| `ddx plugin install <name>` | Project | Install registry plugin as real project files |
| `ddx plugin install <name> --local <path>` | Project/dev | Symlink project plugin and skill paths to a local checkout |
| `ddx plugin list` | Project | List project plugins and local overlays |
| `ddx plugin upgrade [name]` | Project | Upgrade one or all registry-installed plugins; skip local overlays |
| `ddx plugin uninstall <name>` | Project | Remove plugin root, plugin skills, and project plugin state |

### Key Design Decisions

1. **Binary-only machine install**: The only DDx-owned home path is
   `~/.local/bin/ddx`. Plugins, skills, and state are project-local.

2. **Copy for project bootstrap and registry plugins**: `ddx init` and
   registry plugin installs write real files so clones and CI are portable.

3. **Symlink only for local plugin overlays**: `ddx plugin install --local`
   symlinks to a developer checkout for live iteration. This is machine-local
   state and is never a registry install artifact.

4. **Project-scoped plugins**: Plugins install to the project, not globally.
   This lets different projects use different plugin versions and keeps plugin
   state in `.ddx/plugins.yaml`.

5. **Noun-owned plugin lifecycle**: `ddx plugin *` owns plugin install, list,
   upgrade, and uninstall. `ddx upgrade` owns the DDx binary.

## Out of Scope

- Windows-specific installation (future)
- System package manager integration (apt, brew, etc.) (future)
- Plugin publishing to registry (future)
- Global plugin or skill installation
- Home-scoped DDx plugin state

## Acceptance Criteria

### AC-001: Clean Machine Installation
```bash
# In Docker container with nothing installed
curl -fsSL https://raw.githubusercontent.com/DocumentDrivenDX/ddx/main/install.sh | bash
which ddx            # → ~/.local/bin/ddx
ddx version          # → shows version
ls ~/.ddx/ 2>&1      # → no such directory (install.sh doesn't create it)
```

### AC-002: No Home DDx State
```bash
# After AC-001
test ! -e ~/.ddx
test ! -e ~/.agents
test ! -e ~/.claude
```

### AC-003: Repository Initialization
```bash
# In empty project directory
ddx init
ls .agents/skills/ddx/      # → real files (installed by package installer)
ls .claude/skills/ddx/      # → real files (installed by package installer)
git add .agents/ .claude/     # → works (real files tracked by git)
```

### AC-004: Plugin Installation (Project-Scoped)
```bash
# In initialized project
ddx plugin install helix
test -d .ddx/plugins/helix
test ! -L .ddx/plugins/helix
test -f .agents/skills/helix/SKILL.md
test ! -L .agents/skills/helix
test -f .claude/skills/helix/SKILL.md
test ! -L .claude/skills/helix
test -f .ddx/plugins.yaml
```

### AC-004a: Local Plugin Overlay
```bash
# In initialized project with ../helix checked out locally
ddx plugin install helix --local ../helix --force
readlink .ddx/plugins/helix                    # → absolute path to ../helix
readlink .agents/skills/helix                  # → absolute path to ../helix/skills/helix
readlink .claude/skills/helix                  # → absolute path to ../helix/skills/helix
git diff --cached --quiet                      # → local install does not auto-commit
```

### AC-005: Missing DDx Detection
```bash
# Clone a project with .agents/skills/ddx/ and .claude/skills/ddx/ but no ddx binary
# ddx skill guidance detects missing binary and prompts install
```

### AC-006: Version Tracking
```bash
# ddx init writes versions.yaml
ddx init
cat .ddx/versions.yaml  # → ddx_version: "0.3.0" (current binary version)
git log --oneline -1     # → commit includes .ddx/versions.yaml
```

### AC-007: Version Gate (binary too old)
```bash
# Simulate: edit versions.yaml to require newer version
echo 'ddx_version: "99.0.0"' > .ddx/versions.yaml
ddx bead list            # → Error: This project requires DDx v99.0.0 or newer...
ddx version              # → works (exempt command)
ddx upgrade              # → works (exempt command)
```

### AC-008: Staleness Hint (binary newer)
```bash
# Simulate: edit versions.yaml to older version
echo 'ddx_version: "0.0.1"' > .ddx/versions.yaml
ddx bead list            # → normal output + hint: "💡 Project skills from DDx v0.0.1..."
```

### AC-009: Force Refresh
```bash
# After staleness hint
ddx init --force
cat .ddx/versions.yaml   # → ddx_version updated to current
cat .agents/skills/ddx/SKILL.md  # → overwritten with latest
```

### AC-010: Dev Build Bypass
```bash
# Dev build (version="dev") should not trigger gate
# Even if versions.yaml says v99.0.0
ddx bead list            # → works normally, no error
```

### AC-011: Docker Test Coverage
All above scenarios run in Docker containers:
- `tests/docker/Dockerfile.clean` — minimal image for AC-001
- `tests/docker/Dockerfile.with-ddx` — pre-installed for AC-002, AC-003, AC-004
- `tests/docker/Dockerfile.no-binary` — ddx removed for AC-005

### AC-012: Bootstrap Skill Cleanup on `ddx init`
```bash
# Simulate a stale bootstrap skill from an older DDx version
mkdir -p .agents/skills/ddx-old-skill
echo "---" > .agents/skills/ddx-old-skill/SKILL.md
ddx init
ls .agents/skills/ddx-old-skill 2>&1  # → no such file or directory (removed)
ls .agents/skills/ddx/                # → present (in bootstrap allowlist)
# Plugin skills are untouched
ls .agents/skills/helix 2>&1          # → unchanged (not a ddx-* prefix)
```

### AC-013: Plugin Skill Stale Entry Pruning on `ddx plugin install`
```bash
# Install plugin, then re-install after a skill is removed upstream
ddx plugin install helix
# Simulate a skill removed in a new version (re-install with fewer skills)
ddx plugin install helix --force
ls .agents/skills/removed-skill 2>&1      # → no such file or directory
ls .agents/skills/helix/SKILL.md          # → present
# Bootstrap skills are not removed
ls .agents/skills/ddx/                    # → unchanged
```

### AC-014: Plugin Upgrade
```bash
ddx plugin install helix
ddx plugin upgrade helix
# Files from the prior version that do not exist in the new version are gone
# Files in the new version are present
```

### AC-015: Plugin List
```bash
ddx plugin list
# Output includes name, version or "local", source/path, and status
```

### AC-016: Plugin Upgrade Skips Local Overlays
```bash
ddx plugin install helix --local ../helix --force
ddx plugin upgrade helix
# Output: helix is local-linked; skipped
readlink .ddx/plugins/helix  # → still points at ../helix
```

### AC-017: Plugin Uninstall Removes Overlay Only
```bash
ddx plugin install helix --local ../helix --force
ddx plugin uninstall helix
test ! -e .ddx/plugins/helix
test ! -e .agents/skills/helix
test ! -e .claude/skills/helix
test -d ../helix             # local checkout target is untouched
```

## Edge Cases and Error Handling

- **Missing project state**: The command reports that DDx is not initialized instead of writing a partial record.
- **Deferred or demoted surface**: Callers do not treat this spec as P0 acceptance criteria. See the status line.

## Constraints and Assumptions

- HELIX v0.26.0 is the artifact standard this header follows.
- Exact command syntax already in this document stays here until a Contract artifact takes it. PRD 4.4.0 Open Questions records that move.

