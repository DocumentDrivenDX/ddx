#!/usr/bin/env bash
# Regression harness for install.sh release checksum verification (S5).
# Runs only under a disposable temp prefix; never touches the real HOME.

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
INSTALL_SH="${ROOT}/install.sh"

PASS=0
FAIL=0

ok()   { echo "  PASS: $*"; PASS=$((PASS + 1)); }
bad()  { echo "  FAIL: $*"; FAIL=$((FAIL + 1)); }

digest_file() {
  local file="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "${file}" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "${file}" | awk '{print $1}'
  else
    echo "sha256sum or shasum required for harness" >&2
    exit 1
  fi
}

link_runtime_tools() {
  local dest="$1"
  for cmd in git uname mkdir tar awk mktemp rm dirname basename bash; do
  local real
  real=$(command -v "${cmd}")
  ln -sf "${real}" "${dest}/${cmd}"
  done
}

setup_fixture() {
  WORK="$(mktemp -d)"
  PREFIX="${WORK}/prefix"
  HOME="${WORK}/home"
  BIN_STUB="${WORK}/bin"
  SHA_SHADOW="${WORK}/sha-shadow"
  mkdir -p "${PREFIX}/bin" "${HOME}" "${BIN_STUB}" "${SHA_SHADOW}"

  link_runtime_tools "${BIN_STUB}"

  ARCHIVE_DIR="${WORK}/archive"
  mkdir -p "${ARCHIVE_DIR}"
  printf '#!/bin/sh\necho fake-ddx\n' >"${ARCHIVE_DIR}/ddx"
  chmod +x "${ARCHIVE_DIR}/ddx"
  (cd "${ARCHIVE_DIR}" && tar -czf ddx-linux-amd64.tar.gz ddx)
  ARCHIVE_PATH="${ARCHIVE_DIR}/ddx-linux-amd64.tar.gz"
  ARCHIVE_HASH=$(digest_file "${ARCHIVE_PATH}")
}

write_curl_stub() {
  local mode="$1"
  cat >"${BIN_STUB}/curl" <<'STUB'
#!/usr/bin/env bash
set -euo pipefail
url=""
outfile=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) outfile="$2"; shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
if [ -z "${outfile}" ]; then
  echo "curl stub: missing -o outfile" >&2
  exit 1
fi
case "$url" in
  *".tar.gz")
    cp "${ARCHIVE_PATH}" "${outfile}"
    ;;
  *".tar.gz.sha256")
    if [ "${STUB_MODE}" = "missing_checksum" ]; then
      exit 22
    fi
    printf '%s  ddx-linux-amd64.tar.gz\n' "${ARCHIVE_HASH}" >"${outfile}"
    ;;
  *)
    echo "unexpected url: $url" >&2
    exit 1
    ;;
esac
STUB
  chmod +x "${BIN_STUB}/curl"
  export STUB_MODE="${mode}"
  export ARCHIVE_PATH ARCHIVE_HASH
}

hide_sha_tools() {
  for cmd in sha256sum shasum; do
    printf '#!/bin/sh\nexit 127\n' >"${SHA_SHADOW}/${cmd}"
    chmod +x "${SHA_SHADOW}/${cmd}"
  done
}

run_install() {
  local hide_sha="${1:-0}"
  if [ "${hide_sha}" = "1" ]; then
    hide_sha_tools
    env PATH="${SHA_SHADOW}:${BIN_STUB}" HOME="${HOME}" \
      "${INSTALL_SH}" --version v0.0.0-test --prefix "${PREFIX}" --no-shell
  else
    env PATH="${BIN_STUB}:${PATH}" HOME="${HOME}" \
      "${INSTALL_SH}" --version v0.0.0-test --prefix "${PREFIX}" --no-shell
  fi
}

assert_no_binary() {
  if [ -x "${PREFIX}/bin/ddx" ]; then
    bad "$1: binary was installed"
  else
    ok "$1: no binary installed"
  fi
}

echo "=== install.sh checksum fail-closed ==="

echo "-- missing checksum file"
setup_fixture
write_curl_stub missing_checksum
set +e
run_install >/dev/null 2>&1
status=$?
set -e
if [ "$status" -ne 0 ]; then
  ok "missing checksum exits non-zero (${status})"
else
  bad "missing checksum should exit non-zero"
fi
assert_no_binary "missing checksum"
rm -rf "${WORK}"

echo "-- missing SHA-256 tool"
setup_fixture
write_curl_stub ok_checksum
set +e
run_install 1 >/dev/null 2>&1
status=$?
set -e
if [ "$status" -ne 0 ]; then
  ok "missing sha tool exits non-zero (${status})"
else
  bad "missing sha tool should exit non-zero"
fi
assert_no_binary "missing sha tool"
rm -rf "${WORK}"

if [ "${FAIL}" -ne 0 ]; then
  echo "FAILED: ${FAIL} case(s)"
  exit 1
fi
echo "All ${PASS} checks passed."