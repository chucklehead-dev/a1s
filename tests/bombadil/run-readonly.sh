#!/usr/bin/env bash
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/common.sh"

repo_root="$(resolve_bombadil_repo_root)"
cd "$repo_root"
mkdir -p .tmp

bombadil_bin="$(resolve_bombadil_bin)"
a1s_exe="$(build_or_resolve_a1s_exe)"
output_path="${BOMBADIL_OUTPUT_PATH:-$(mktemp -d .tmp/bombadil-readonly.XXXXXX)}"

exec "$bombadil_bin" terminal test \
  --specification "$repo_root/tests/bombadil/a1s-readonly.ts" \
  --exit-on-violation \
  --time-limit "${BOMBADIL_TIME_LIMIT:-30s}" \
  --output-path "$output_path" \
  -- "$a1s_exe"
