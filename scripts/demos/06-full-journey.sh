#!/usr/bin/env bash
# Walk through writing, validating, changing, and reviewing a design.
set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/_lib.sh"
export DDX_DISABLE_UPDATE_CHECK=1

setup_demo_dir
type_command ddx init

mkdir -p docs
printf '%s\n' '---' 'ddx:' '  id: PRD-001' '---' '# Reading List' > docs/prd.md
printf '%s\n' '---' 'ddx:' '  id: FEAT-001' '  depends_on: [PRD-001]' '---' '# Save a link' > docs/save.md
type_command ddx doc validate
type_command ddx doc stamp docs/save.md
git add docs
git commit -q -m "Review the reading-list feature"

printf '\nSupport saving links from a mobile browser.\n' >> docs/prd.md
type_command ddx doc stale
type_command ddx doc deps FEAT-001
type_command ddx doc diff PRD-001
type_command ddx doc stamp docs/save.md
type_command ddx doc validate

cleanup_demo_dir
