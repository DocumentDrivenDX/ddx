#!/usr/bin/env bash
# DDx Document Quickstart — initialize a project and inspect its document graph.
set -e

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
source "$SCRIPT_DIR/_lib.sh"
export DDX_DISABLE_UPDATE_CHECK=1

DEMO_DIR=$(mktemp -d)
register_demo_cleanup
cd "$DEMO_DIR"
GIT_TEMPLATE_DIR="" git init -q

echo "DDx Document Quickstart"
type_command ddx init

mkdir -p docs
printf '%s\n' '---' 'ddx:' '  id: PRD-001' '---' '# Document Library' > docs/prd.md
printf '%s\n' '---' 'ddx:' '  id: FEAT-001' '  depends_on:' '    - PRD-001' '---' '# Search' > docs/search.md

type_command ddx doc validate
type_command ddx doc graph
type_command ddx doc deps FEAT-001
