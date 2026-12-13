#!/usr/bin/env bash
# build-fixture-repo.sh — create a clean ddx-initialized git repo for tests / demos.
#
# Usage:
#   scripts/build-fixture-repo.sh <dest> [--profile minimal|standard|multi-project|federated]
#
# Cleanup is the caller's responsibility (rm -rf <dest>).

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROFILE="minimal"
DEST=""

usage() {
  cat <<'USAGE'
Usage: build-fixture-repo.sh <dest> [--profile minimal|standard|multi-project|federated]

Profiles:
  minimal        one project with DDx configuration
  standard       one project with a sample document
  multi-project  two projects (proj-a and proj-b); proj-a has a sample document
  federated      hub and spoke projects; hub has a sample document

USAGE
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --profile) PROFILE="$2"; shift 2;;
    --profile=*) PROFILE="${1#--profile=}"; shift;;
    -h|--help) usage; exit 0;;
    --) shift; break;;
    -*) echo "build-fixture-repo: unknown flag: $1" >&2; usage >&2; exit 2;;
    *)
      if [[ -z "$DEST" ]]; then
        DEST="$1"; shift
      else
        echo "build-fixture-repo: extra positional arg: $1" >&2; exit 2
      fi
      ;;
  esac
done

if [[ -z "$DEST" ]]; then
  echo "build-fixture-repo: <dest> is required" >&2
  usage >&2
  exit 2
fi

# Resolve to absolute path so cd-ing around doesn't break us.
mkdir -p "$DEST"
DEST="$(cd "$DEST" && pwd)"

# create_project <abs-dir>
create_project() {
  local dir="$1"
  mkdir -p "$dir/.ddx"
  (
    cd "$dir"
    # Scrub Git-local env vars so hook-context GIT_DIR / GIT_WORK_TREE /
    # GIT_INDEX_FILE do not redirect git operations to the outer repo.
    # This protects callers that invoke this script from inside a lefthook hook
    # or other git hook context where these vars are set by git itself.
    for _git_local_var in GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR \
        GIT_OBJECT_DIRECTORY GIT_ALTERNATE_OBJECT_DIRECTORIES GIT_PREFIX \
        GIT_SHALLOW_FILE GIT_NO_REPLACE_OBJECTS GIT_REPLACE_REF_BASE \
        GIT_CONFIG GIT_CONFIG_GLOBAL GIT_CONFIG_SYSTEM GIT_CONFIG_PARAMETERS \
        GIT_CONFIG_COUNT GIT_INDEX_VERSION GIT_LITERAL_PATHSPECS \
        GIT_GLOB_PATHSPECS GIT_NOGLOB_PATHSPECS GIT_ICASE_PATHSPECS \
        GIT_QUARANTINE_PATH GIT_INTERNAL_NEW_OBJECT_HOOK GIT_IMPLICIT_WORK_TREE; do
      unset "$_git_local_var" 2>/dev/null || true
    done
    unset _git_local_var
    git init -q -b main
    git config user.email "fixture@ddx.test"
    git config user.name  "DDx Fixture"

    cat > .ddx/config.yaml <<'YAML'
version: "1.0"
library:
  path: .ddx/plugins/ddx
  repository:
    url: https://github.com/DocumentDrivenDX/ddx-library
    branch: main
YAML

    cat > .gitignore <<'EOF'
.ddx/agent-logs/
.ddx/workers/
.ddx/exec-runs.d/
.ddx/.execute-bead-wt-*/
.ddx/executions/*/embedded/
.ddx/executions/**/scratch/
.ddx/executions/
.ddx/runs/
.ddx/*.lock
.ddx/*.tmp
.ddx/server.env
.ddx/server/
EOF

    git add .ddx/config.yaml .gitignore
    git commit -q -m "chore: init fixture project"
  )
}

# seed_document <abs-dir>: adds a sample document and commits it.
seed_document() {
  local dir="$1"
  mkdir -p "$dir/docs"
  printf '%s\n' '---' 'ddx:' '  id: FEAT-001' '---' '# Save a link' > "$dir/docs/feature.md"
  (
    cd "$dir"
    source "$SCRIPT_DIR/clear-git-local-env.sh"
    git add docs/feature.md
    git commit -q -m "Add sample feature document"
  )
}

case "$PROFILE" in
  minimal)
    create_project "$DEST"
    ;;
  standard)
    create_project "$DEST"
    seed_document "$DEST"
    ;;
  multi-project)
    create_project "$DEST/proj-a"
    create_project "$DEST/proj-b"
    seed_document "$DEST/proj-a"
    ;;
  federated)
    create_project "$DEST/hub"
    create_project "$DEST/spoke"
    seed_document "$DEST/hub"
    ;;
  *)
    echo "build-fixture-repo: unknown profile: $PROFILE" >&2
    usage >&2
    exit 2
    ;;
esac

echo "fixture ready: $DEST (profile=$PROFILE)"
