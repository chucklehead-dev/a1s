#!/usr/bin/env bash
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/common.sh"

repo_root="$(resolve_bombadil_repo_root)"
cd "$repo_root"
mkdir -p .tmp

export GOCACHE="${GOCACHE:-/tmp/a1s-go-cache}"
export XDG_CACHE_HOME="${XDG_CACHE_HOME:-/tmp/a1s-xdg-cache}"
export XDG_DATA_HOME="${XDG_DATA_HOME:-/tmp/a1s-xdg-data}"

bombadil_bin="$(resolve_bombadil_bin)"
a1s_exe="$(build_or_resolve_a1s_exe)"
output_path="${BOMBADIL_OUTPUT_PATH:-$(mktemp -d .tmp/bombadil-sdk-mock.XXXXXX)}"
output_path="$(absolute_path "$output_path")"
mkdir -p "$output_path"

seed="${A1S_BOMBADIL_SWARM_SEED:-1}"
profile="${A1S_BOMBADIL_SWARM_PROFILE:-list-basic}"
scenario_dir="${A1S_BOMBADIL_SCENARIO_DIR:-$output_path/scenario}"
scenario_dir="$(absolute_path "$scenario_dir")"
calls_path="$output_path/aws-mock-calls.jsonl"
call_report="$output_path/aws-mock-call-report.json"
port_file="$output_path/aws-mock-port.json"
mock_exe="$output_path/aws-mock"
mkdir -p "$scenario_dir" "$scenario_dir/cache"

go run ./internal/testworld/cmd/gen-scenario \
  --seed "$seed" \
  --profile "$profile" \
  --out "$scenario_dir" > "$output_path/scenario-summary.json"

go build -o "$mock_exe" ./internal/testworld/cmd/aws-mock
: > "$calls_path"

mock_pid=""
cleanup() {
  if [[ -n "$mock_pid" ]]; then
    kill "$mock_pid" 2>/dev/null || true
    wait "$mock_pid" 2>/dev/null || true
  fi
}
trap cleanup EXIT

"$mock_exe" \
  --scenario "$scenario_dir/scenario.json" \
  --port-file "$port_file" \
  --calls "$calls_path" &
mock_pid="$!"

for _ in {1..100}; do
  if [[ -s "$port_file" ]]; then
    break
  fi
  sleep 0.05
done

if [[ ! -s "$port_file" ]]; then
  echo "AWS mock did not write $port_file." >&2
  exit 1
fi

base_url="$(node -e 'const fs = require("fs"); console.log(JSON.parse(fs.readFileSync(process.argv[1], "utf8")).baseUrl)' "$port_file")"

export A1S_BOMBADIL_ORACLE="$scenario_dir/oracle.json"
export A1S_BOMBADIL_SCENARIO="$scenario_dir/scenario.json"
export A1S_BOMBADIL_SWARM_PROFILE="$profile"
export AWS_CONFIG_FILE="$scenario_dir/aws/config"
export AWS_SHARED_CREDENTIALS_FILE="$scenario_dir/aws/credentials"
export AWS_PROFILE="a1s-mock"
export AWS_SDK_LOAD_CONFIG="1"
export AWS_EC2_METADATA_DISABLED="true"
export AWS_REGION="us-east-1"
export AWS_DEFAULT_REGION="us-east-1"
export AWS_ENDPOINT_URL="$base_url"
export AWS_ENDPOINT_URL_STS="$base_url"
export AWS_ENDPOINT_URL_CLOUDCONTROL="$base_url"
export AWS_ENDPOINT_URL_CLOUDFORMATION="$base_url"
export AWS_IGNORE_CONFIGURED_ENDPOINT_URLS="false"
export EDITOR="${A1S_BOMBADIL_EDITOR:-true}"
export VISUAL="${A1S_BOMBADIL_VISUAL:-true}"

set +e
"$bombadil_bin" terminal test \
  --specification "$repo_root/tests/bombadil/a1s-sdk-mock.ts" \
  --exit-on-violation \
  --time-limit "${BOMBADIL_TIME_LIMIT:-45s}" \
  --output-path "$output_path" \
  -- "$a1s_exe" \
    --config-dir "$scenario_dir/config" \
    --cache-dir "$scenario_dir/cache" \
    --page-size 2 \
    --prefetch-pages 0 \
    --prefetch-ahead 2 \
    --detail-fetchers 1 \
    --rate 20
bombadil_status="$?"
set -e

cleanup
mock_pid=""

set +e
go run ./internal/testworld/cmd/check-calls \
  --scenario "$scenario_dir/scenario.json" \
  --calls "$calls_path" \
  --report "$call_report"
check_status="$?"
set -e

if [[ "$bombadil_status" -ne 0 ]]; then
  exit "$bombadil_status"
fi
exit "$check_status"
