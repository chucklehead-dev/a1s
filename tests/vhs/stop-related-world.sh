#!/usr/bin/env bash
#
# stop-related-world.sh — terminate the related-world mock server (the Go
# aws-mock). account:ListRegions is now served by the Go mock directly; there
# is no longer a separate account-mock node sidecar.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"
cd "$repo_root"

related_root="${A1S_RELATED_DIR:-$repo_root/.tmp/vhs-related}"

stopped=0
for name in aws-mock; do
  pid_file="$related_root/$name.pid"
  [[ -f "$pid_file" ]] || continue
  pid="$(cat "$pid_file")"
  if [[ -n "$pid" ]] && kill -0 "$pid" 2> /dev/null; then
    kill "$pid" 2> /dev/null || true
    for _ in {1..40}; do
      kill -0 "$pid" 2> /dev/null || break
      sleep 0.05
    done
    kill -9 "$pid" 2> /dev/null || true
    stopped=$((stopped + 1))
  fi
  rm -f "$pid_file"
done
rm -f "$script_dir/.related-env.sh"

echo "related world stopped ($stopped process(es) killed)"
