#!/usr/bin/env bash
set -euo pipefail

run_root=${DDX_E2E_RUN_ROOT:?Playwright run directory is required}
binary=${DDX_E2E_BINARY:?Playwright binary path is required}
fixture="$run_root/ddx-e2e-fixture"
port=$1
server_pid=

mkdir -m 700 -- "$run_root"
cleanup() {
  if [[ -n "$server_pid" ]]; then
    kill "$server_pid" 2>/dev/null || true
    wait "$server_pid" 2>/dev/null || true
  fi
  rm -rf -- "$run_root"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

bun run build >&2
mkdir -- "$fixture"
cp -R e2e/fixtures/. "$fixture/"
# The main fixture and auxiliary servers all use this build.
(cd ../../.. && go build -buildvcs=false -o "$binary" .)

cd "$fixture"
export DDX_PROJECT_ROOT="$fixture" XDG_DATA_HOME="$fixture/.xdg-data"
DDX_OPERATOR_PROMPT_ALLOWLIST=localhost "$binary" server --tsnet=false --addr=127.0.0.1 --port="$port" &
server_pid=$!
wait "$server_pid"
