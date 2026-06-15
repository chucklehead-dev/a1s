#!/usr/bin/env bash
#
# record-all.sh — record every demo GIF in one pass: start a single demo
# world, run each tape in tests/vhs/tapes/ against it, write GIFs to
# docs/demo/*.gif, and print a per-tape pass/fail summary. Idempotent — the
# world is regenerated on every run and GIFs are overwritten.
#
# Tapes that use the relation-pair world (related.tape) launch their own world
# via start-related-world.sh; both worlds run concurrently during that tape's
# recording and are torn down at exit.
#
# Usage:
#   tests/vhs/record-all.sh [--seed N] [tape ...]
#
# With tape arguments, only that subset is recorded. Canonical order is
# preserved regardless of argument order, so the ordering constraints
# documented below hold within any subset that keeps the mutating tapes
# together. The demos workflow uses this to shard recording across
# parallel runners, each with its own freshly started worlds.
#
# Requires vhs (and its ttyd + ffmpeg dependencies) on PATH.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_root="$(cd "$script_dir/../.." && pwd)"
cd "$repo_root"

world_args=()
requested=()
while [[ $# -gt 0 ]]; do
  case "$1" in
    --seed)
      world_args+=("$1" "${2:?--seed requires a value}")
      shift 2
      ;;
    *)
      requested+=("$1")
      shift
      ;;
  esac
done

for tool in vhs ttyd ffmpeg; do
  if ! command -v "$tool" > /dev/null; then
    echo "$tool is required on PATH (vhs records the tapes; ttyd and ffmpeg are its backends)." >&2
    echo "Typical local installs: ~/go/bin/vhs, ~/.local/bin/ttyd." >&2
    exit 2
  fi
done

# Tape order matters:
#   - theme, streams, tags, help, metrics, invoke use the shared demo world.
#   - service-specific tapes (s3, kinesis, dynamodb, sqs) also use the shared
#     demo world; they switch to the relevant type via the command palette.
#   - events-columns.tape is read-only (the pane-local column pick is
#     session-scoped, never persisted), so it records next to streams.
#   - metrics-custom.tape injects a metrics.custom view into the shared
#     config.yaml before launch (idempotent — record-all regenerates the
#     config on each run), then opens it with `:metrics <name>`; it records
#     next to metrics.
#   - aliases.tape mutates the shared config (adds/edits/removes resource-type
#     aliases persistently), so it records after the read-only browse tapes.
#   - mutate.tape writes a new row into the (in-memory) mock world, and
#     sqs-produce.tape sends a message into it (a `U` produce-from-file), so
#     both record LAST among demo-world tapes.
#   - fresh-config tapes (scopes, sso, picker-filter, profile-picker) never
#     touch the shared scenario config — each runs against its own
#     a1s_demo_fresh config.
#   - related.tape uses the separate relation-pair world.
demo_tapes=(browse theme streams events-columns stack-events eks-handoff help metrics metrics-custom invoke s3 kinesis dynamodb sqs scopes sso picker-filter profile-picker edit-cancel tags aliases mutate sqs-produce)
related_tapes=(related)

all_tapes=("${demo_tapes[@]}" "${related_tapes[@]}")

if [[ ${#requested[@]} -gt 0 ]]; then
  for tape in "${requested[@]}"; do
    if [[ " ${all_tapes[*]} " != *" $tape "* ]]; then
      echo "unknown tape: $tape (known: ${all_tapes[*]})" >&2
      exit 2
    fi
  done
  selected=()
  for tape in "${all_tapes[@]}"; do
    if [[ " ${requested[*]} " == *" $tape "* ]]; then
      selected+=("$tape")
    fi
  done
  all_tapes=("${selected[@]}")
fi

"$script_dir/start-demo-world.sh" ${world_args[@]+"${world_args[@]}"}
"$script_dir/start-related-world.sh" ${world_args[@]+"${world_args[@]}"}
trap '"$script_dir/stop-demo-world.sh" > /dev/null 2>&1 || true; "$script_dir/stop-related-world.sh" > /dev/null 2>&1 || true' EXIT

mkdir -p docs/demo .tmp/vhs-demo/frames

declare -A results
failures=0

for tape in "${all_tapes[@]}"; do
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
for tape in "${all_tapes[@]}"; do
  size=""
  if [[ -s "docs/demo/$tape.gif" ]]; then
    size=" ($(du -h "docs/demo/$tape.gif" | cut -f1))"
  fi
  printf '  %-12s %s%s\n' "$tape" "${results[$tape]}" "$size"
done

exit "$((failures > 0 ? 1 : 0))"
