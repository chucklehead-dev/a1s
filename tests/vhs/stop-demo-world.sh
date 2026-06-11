#!/usr/bin/env bash
#
# stop-demo-world.sh — tear down the demo world started by
# start-demo-world.sh: kill the AWS mock and the account sidecar, then remove
# the pid files and the generated env file so stale sessions fail loudly.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"
demo_root="${A1S_DEMO_DIR:-$repo_root/.tmp/vhs-demo}"

stopped=0
for name in aws-mock account-mock; do
  pid_file="$demo_root/$name.pid"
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
rm -f "$script_dir/.demo-env.sh"

echo "demo world stopped ($stopped process(es) killed)"
