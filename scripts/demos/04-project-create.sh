#!/usr/bin/env bash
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
type_command ddx doc graph
type_command ddx doc deps FEAT-001

cleanup_demo_dir
