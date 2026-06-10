#!/usr/bin/env bash
set -euo pipefail

source "$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/common.sh"

repo_root="$(resolve_bombadil_repo_root)"
cd "$repo_root"
mkdir -p .tmp

default_profiles=(
  list-basic
  detail-heavy
  columns-schema
  group-errors
  prompt-aliases
  resize-overlay
  export-prefetch
  mutation-cancel
)

profiles_text="${A1S_BOMBADIL_SWARM_PROFILES:-${default_profiles[*]}}"
profiles_text="${profiles_text//,/ }"
read -r -a profiles <<< "$profiles_text"

seeds_text="${A1S_BOMBADIL_SWARM_SEEDS:-${A1S_BOMBADIL_SWARM_SEED:-1}}"
seeds_text="${seeds_text//,/ }"
read -r -a seeds <<< "$seeds_text"

run_id="${A1S_BOMBADIL_SWARM_RUN_ID:-$(date +%Y%m%d-%H%M%S)}"
output_root="${A1S_BOMBADIL_SWARM_OUTPUT_ROOT:-.tmp/bombadil-sdk-mock-profiles.$run_id}"
output_root="$(absolute_path "$output_root")"
mkdir -p "$output_root"

export BOMBADIL_TIME_LIMIT="${BOMBADIL_TIME_LIMIT:-30s}"
export A1S_BOMBADIL_EXE="${A1S_BOMBADIL_EXE:-$(build_or_resolve_a1s_exe)}"

summary="$output_root/summary.tsv"
printf 'status\tprofile\tseed\tduration_seconds\toutput_path\n' > "$summary"

failures=()
total=0

for seed in "${seeds[@]}"; do
  for profile in "${profiles[@]}"; do
    if [[ -z "$profile" || -z "$seed" ]]; then
      continue
    fi
    total=$((total + 1))
    output_path="$output_root/${profile}-seed-${seed}"
    scenario_dir="$output_path/scenario"
    start="$(date +%s)"

    printf '== profile=%s seed=%s output=%s ==\n' "$profile" "$seed" "$output_path"
    set +e
    A1S_BOMBADIL_SWARM_PROFILE="$profile" \
      A1S_BOMBADIL_SWARM_SEED="$seed" \
      A1S_BOMBADIL_SCENARIO_DIR="$scenario_dir" \
      BOMBADIL_OUTPUT_PATH="$output_path" \
      bash "$repo_root/tests/bombadil/run-sdk-mock.sh"
    status="$?"
    set -e

    duration="$(($(date +%s) - start))"
    if [[ "$status" -eq 0 ]]; then
      printf 'PASS\t%s\t%s\t%s\t%s\n' "$profile" "$seed" "$duration" "$output_path" >> "$summary"
    else
      printf 'FAIL\t%s\t%s\t%s\t%s\n' "$profile" "$seed" "$duration" "$output_path" >> "$summary"
      failures+=("$profile:$seed")
      if [[ "${A1S_BOMBADIL_SWARM_FAIL_FAST:-0}" == "1" ]]; then
        break 2
      fi
    fi
  done
done

echo
echo "Swarm profile run summary: $summary"
cat "$summary"

if [[ "${#failures[@]}" -gt 0 ]]; then
  echo
  echo "Failed profile/seed pairs: ${failures[*]}" >&2
  exit 1
fi

echo
echo "All $total profile run(s) passed."
