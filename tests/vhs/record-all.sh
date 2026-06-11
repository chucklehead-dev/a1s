#!/usr/bin/env bash
#
# record-all.sh — record every demo GIF in one pass: start a single demo
# world, run each tape in tests/vhs/tapes/ against it, write GIFs to
# docs/demo/*.gif, and print a per-tape pass/fail summary. Idempotent — the
# world is regenerated on every run and GIFs are overwritten.
#
# Usage:
#   tests/vhs/record-all.sh [--seed N]
#
# Requires vhs (and its ttyd + ffmpeg dependencies) on PATH.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"
cd "$repo_root"

for tool in vhs ttyd ffmpeg; do
  if ! command -v "$tool" > /dev/null; then
    echo "$tool is required on PATH (vhs records the tapes; ttyd and ffmpeg are its backends)." >&2
    echo "Typical local installs: ~/go/bin/vhs, ~/.local/bin/ttyd." >&2
    exit 2
  fi
done

# Tape order matters: mutate.tape writes a new row into the (in-memory) mock
# world, so it records last; the fresh-config tapes (scopes, sso) never touch
# the shared scenario config.
tapes=(browse scopes sso edit-cancel mutate)

"$script_dir/start-demo-world.sh" "$@"
trap '"$script_dir/stop-demo-world.sh" > /dev/null 2>&1 || true' EXIT

mkdir -p docs/demo .tmp/vhs-demo/frames

declare -A results
failures=0
for tape in "${tapes[@]}"; do
  tape_path="$script_dir/tapes/$tape.tape"
  if [[ ! -f "$tape_path" ]]; then
    results[$tape]="MISSING"
    failures=$((failures + 1))
    continue
  fi
  echo "── recording $tape.tape"
  if vhs "$tape_path" > ".tmp/vhs-demo/$tape.vhs.log" 2>&1 && [[ -s "docs/demo/$tape.gif" ]]; then
    results[$tape]="ok"
  else
    results[$tape]="FAIL (see .tmp/vhs-demo/$tape.vhs.log)"
    failures=$((failures + 1))
  fi
done

echo
echo "tape summary:"
for tape in "${tapes[@]}"; do
  size=""
  if [[ -s "docs/demo/$tape.gif" ]]; then
    size=" ($(du -h "docs/demo/$tape.gif" | cut -f1))"
  fi
  printf '  %-12s %s%s\n' "$tape" "${results[$tape]}" "$size"
done

exit "$((failures > 0 ? 1 : 0))"
