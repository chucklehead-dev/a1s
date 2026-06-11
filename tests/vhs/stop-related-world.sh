#!/usr/bin/env bash
#
# stop-related-world.sh — terminate the related-world mock servers.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"
cd "$repo_root"

related_root="${A1S_RELATED_DIR:-$repo_root/.tmp/vhs-related}"

for pid_file in "$related_root/aws-mock.pid" "$related_root/account-mock.pid"; do
  if [[ -s "$pid_file" ]]; then
    pid="$(cat "$pid_file")"
    kill "$pid" 2>/dev/null || true
    rm -f "$pid_file"
  fi
done
