#!/usr/bin/env bash
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/common.sh"

if [[ "${A1S_BOMBADIL_LIVE:-}" != "1" ]]; then
  echo "Set A1S_BOMBADIL_LIVE=1 to acknowledge live AWS access." >&2
  exit 2
fi

if [[ -z "${A1S_LIVE_CONFIG_DIR:-}" ]]; then
  echo "Set A1S_LIVE_CONFIG_DIR to a directory containing config.yaml and credentials.yaml." >&2
  exit 2
fi

if [[ ! -f "$A1S_LIVE_CONFIG_DIR/config.yaml" ]]; then
  echo "Missing $A1S_LIVE_CONFIG_DIR/config.yaml." >&2
  exit 2
fi

if [[ ! -f "$A1S_LIVE_CONFIG_DIR/credentials.yaml" ]]; then
  echo "Missing $A1S_LIVE_CONFIG_DIR/credentials.yaml." >&2
  exit 2
fi

repo_root="$(resolve_bombadil_repo_root)"
config_dir="$(cd "$A1S_LIVE_CONFIG_DIR" && pwd)"

cd "$repo_root"

tmp_root="$(mktemp -d)"
tmp_config="$tmp_root/config"
tmp_cache="$tmp_root/cache"
mkdir -p "$tmp_config" "$tmp_cache" .tmp
trap 'rm -rf "$tmp_root"' EXIT

cp "$config_dir/config.yaml" "$tmp_config/config.yaml"
cp "$config_dir/credentials.yaml" "$tmp_config/credentials.yaml"

export EDITOR="${A1S_BOMBADIL_EDITOR:-true}"
export VISUAL="${A1S_BOMBADIL_VISUAL:-true}"

bombadil_bin="$(resolve_bombadil_bin)"
a1s_exe="$(build_or_resolve_a1s_exe)"
output_path="${BOMBADIL_OUTPUT_PATH:-$(mktemp -d .tmp/bombadil-live.XXXXXX)}"

exec "$bombadil_bin" terminal test \
  --specification "$repo_root/tests/bombadil/a1s-live-readonly.ts" \
  --exit-on-violation \
  --time-limit "${BOMBADIL_TIME_LIMIT:-2m}" \
  --output-path "$output_path" \
  -- "$a1s_exe" \
    --config-dir "$tmp_config" \
    --cache-dir "$tmp_cache" \
    --page-size 5 \
    --prefetch-pages 0 \
    --prefetch-ahead 5 \
    --detail-fetchers 1 \
    --rate 1
