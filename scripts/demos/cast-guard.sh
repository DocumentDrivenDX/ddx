#!/usr/bin/env bash
# Guard demo casts against a near-instant failed recording.
#
# A script that dies on its first command (set -e, output discarded) produces
# an asciinema cast with a header and almost no "o" output events. agg then
# fails the whole render job with "Found no usable frames". These helpers
# retry that recording and let the render step skip a cast that stays empty.

CAST_MIN_OUTPUT_BYTES="${CAST_MIN_OUTPUT_BYTES:-64}"
CAST_RECORD_ATTEMPTS="${CAST_RECORD_ATTEMPTS:-3}"

# cast_output_bytes prints the total bytes of asciinema v2 "o" event payloads.
cast_output_bytes() {
  local cast="$1"
  python3 - "$cast" <<'PY'
import json
import sys

total = 0
with open(sys.argv[1], encoding="utf-8", errors="replace") as fh:
    for index, line in enumerate(fh):
        line = line.strip()
        if not line or index == 0:
            continue
        try:
            event = json.loads(line)
        except json.JSONDecodeError:
            continue
        if (
            isinstance(event, list)
            and len(event) >= 3
            and event[1] == "o"
            and isinstance(event[2], str)
        ):
            total += len(event[2])
print(total)
PY
}

# cast_is_usable is true when the cast has enough output to render.
cast_is_usable() {
  local cast="$1"
  local bytes
  [ -f "$cast" ] || return 1
  bytes="$(cast_output_bytes "$cast")"
  [ "$bytes" -ge "$CAST_MIN_OUTPUT_BYTES" ]
}

# record_cast runs asciinema up to CAST_RECORD_ATTEMPTS times and keeps the
# last file even when every attempt is below the output floor. The render
# step skips an unusable cast instead of failing the workflow.
record_cast() {
  local cols="$1"
  local rows="$2"
  local script="$3"
  local cast="$4"
  local attempt=1
  local name
  name="$(basename "$cast" .cast)"
  mkdir -p "$(dirname "$cast")"
  while [ "$attempt" -le "$CAST_RECORD_ATTEMPTS" ]; do
    echo "Recording ${name} attempt ${attempt}/${CAST_RECORD_ATTEMPTS}..."
    rm -f "$cast"
    asciinema rec --cols "$cols" --rows "$rows" --command "bash $script" "$cast" || true
    if cast_is_usable "$cast"; then
      return 0
    fi
    echo "Cast ${name} is below ${CAST_MIN_OUTPUT_BYTES} output bytes."
    attempt=$((attempt + 1))
  done
  echo "Cast ${name} stayed unusable after ${CAST_RECORD_ATTEMPTS} attempts."
  return 0
}
