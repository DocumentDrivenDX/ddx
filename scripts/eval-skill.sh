#!/usr/bin/env bash
# eval-skill.sh — validate the DDx skill.
#
# Usage: scripts/eval-skill.sh [--validate]

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SKILL_DIR="$REPO_ROOT/library/skills/ddx"
SKILL_MD="$SKILL_DIR/SKILL.md"
case "${1:-}" in
  ''|--validate) ;;
  -h|--help) echo "Usage: scripts/eval-skill.sh [--validate]"; exit 0 ;;
  *) echo "Usage: scripts/eval-skill.sh [--validate]" >&2; exit 2 ;;
esac

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

info() {
  echo "$*"
}

# --- Validation (always) ---

info "==> Validating $SKILL_MD against agentskills.io spec"

[[ -f "$SKILL_MD" ]] || fail "SKILL.md not found at $SKILL_MD"

# Extract frontmatter (between first two --- lines)
frontmatter="$(awk '/^---$/{c++; if (c==1) next; if (c==2) exit} c==1' "$SKILL_MD")"
[[ -n "$frontmatter" ]] || fail "SKILL.md has no frontmatter"

# Check required fields
echo "$frontmatter" | grep -qE '^name:[[:space:]]*ddx[[:space:]]*$' \
  || fail "SKILL.md frontmatter missing or wrong 'name: ddx'"
echo "$frontmatter" | grep -qE '^description:[[:space:]]*' \
  || fail "SKILL.md frontmatter missing 'description:'"

# Check for Claude-Code-only fields that would break portability
for forbidden in argument-hint when_to_use disable-model-invocation user-invocable allowed-tools context: paths: hooks: model: effort: agent:; do
  if echo "$frontmatter" | grep -qE "^${forbidden}[[:space:]]*"; then
    fail "SKILL.md frontmatter contains non-portable field '$forbidden' (agentskills.io minimum is name + description only)"
  fi
done

# Body under 500 lines (per Anthropic progressive-disclosure guidance)
body_lines="$(awk '/^---$/{c++; if (c==2) { found=1; next }} found' "$SKILL_MD" | wc -l | tr -d '[:space:]')"
if [[ "$body_lines" -gt 500 ]]; then
  fail "SKILL.md body is $body_lines lines (>500). Move detail to reference/*.md files."
fi

# All reference/*.md files linked from SKILL.md must exist
missing_refs=""
while IFS= read -r ref; do
  if [[ ! -f "$SKILL_DIR/$ref" ]]; then
    missing_refs+="$ref "
  fi
done < <(grep -oE 'reference/[a-z0-9_-]+\.md' "$SKILL_MD" | sort -u)
[[ -z "$missing_refs" ]] || fail "SKILL.md links to missing reference files: $missing_refs"

info "✓ Validation passed ($body_lines body lines, portable frontmatter, refs exist)"
