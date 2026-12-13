#!/bin/sh
# Targeted pre-commit Go tests for staged packages.
#
set -u

if [ "$#" -eq 0 ]; then
  exit 0
fi

# Resolve every path physically (-P) so a symlinked temp/parent dir (e.g.
# macOS /var -> /private/var) can never produce a canonical path on one side
# of a comparison and a non-canonical path on the other. Relying on plain
# `pwd`/`cd` here is unsafe: it trusts the inherited $PWD when it matches the
# physical cwd and silently falls back to the resolved physical path when it
# doesn't (e.g. when a caller chdirs via exec without exporting PWD, as Go's
# os/exec does) — producing exactly that inconsistency.
script_dir=$(CDPATH= cd -P -- "$(dirname -- "$0")" && pwd -P)
repo_root=$(CDPATH= cd -P -- "$script_dir/.." && pwd -P)
module_root="$repo_root/cli"
cwd_root=$(pwd -P)

packages_file=$(mktemp)
trap 'rm -f "$packages_file"' EXIT HUP INT TERM

status=0
for input in "$@"; do
  normalized=${input#./}
  resolved=""
  for candidate in "$cwd_root/$normalized" "$repo_root/$normalized" "$module_root/$normalized"; do
    if [ -e "$candidate" ]; then
      resolved=$candidate
      break
    fi
  done
  if [ -z "$resolved" ]; then
    printf 'lefthook-go-test: cannot map Go path %s to a package under %s\n' "$input" "$module_root" >&2
    status=1
    continue
  fi

  case "$resolved" in
    "$module_root"/*)
      rel=${resolved#"$module_root"/}
      pkg=$(dirname "$rel")
      case "$pkg" in
        */testdata|*/testdata/*)
          continue
          ;;
      esac
      printf '%s\n' "$pkg" >>"$packages_file"
      ;;
    *)
      printf 'lefthook-go-test: cannot map Go path %s to a package under %s\n' "$input" "$module_root" >&2
      status=1
      ;;
  esac
done

if [ "$status" -ne 0 ]; then
  exit "$status"
fi

packages=$(sort -u "$packages_file")
if [ -z "${packages:-}" ]; then
  exit 0
fi

status=0
for pkg in $packages; do
  [ -d "$module_root/$pkg" ] || continue
  if ls "$module_root/$pkg"/*_test.go >/dev/null 2>&1; then
    if ! (cd "$module_root" && go test -short -race -timeout 30m "./$pkg"); then
      status=1
    fi
  fi
done

exit "$status"
