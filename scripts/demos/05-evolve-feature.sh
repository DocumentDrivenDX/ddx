#!/usr/bin/env bash
set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/_lib.sh"
export DDX_DISABLE_UPDATE_CHECK=1

setup_demo_dir
ddx init --silent --skip-claude-injection

mkdir -p docs
printf '%s\n' '---' 'ddx:' '  id: PRD-001' '---' '# Reading List' > docs/prd.md
printf '%s\n' '---' 'ddx:' '  id: FEAT-001' '  depends_on: [PRD-001]' '---' '# Save a link' > docs/save.md
git add docs
git commit -q -m "Describe the reading list"

printf '\nKeep the original title when saving a link.\n' >> docs/save.md
type_command ddx doc diff FEAT-001
git add docs/save.md
git commit -q -m "Specify how titles are saved"
type_command ddx doc history FEAT-001
type_command ddx doc changed --since HEAD~1

cleanup_demo_dir
