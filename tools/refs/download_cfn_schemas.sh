#!/usr/bin/env bash
#
# Download the full CloudFormation type description for every published AWS
# resource type into one file per type, keyed by type name.
#
# Output: <OUTDIR>/<Type_Name>.json   (colons in the type name -> underscores)
#
# Fetches run in parallel via xargs (-P). Re-run to retry: completed files
# are skipped and only failures (logged in <OUTDIR>/_failed.log) are refetched.
#
set -euo pipefail

REGION="${REGION:-us-east-1}"
OUTDIR="${OUTDIR:-cfn_schemas}"
PROFILE="${PROFILE:-sandbox-admin}"
PARALLEL="${PARALLEL:-8}"

# Let the AWS CLI ride out throttling on its own (there are ~1k+ types).
export AWS_RETRY_MODE="${AWS_RETRY_MODE:-adaptive}"
export AWS_MAX_ATTEMPTS="${AWS_MAX_ATTEMPTS:-10}"

# Exported so the parallel worker invocations (see --fetch-one below) inherit them.
export REGION OUTDIR PROFILE

FAILED_LOG="$OUTDIR/_failed.log"

# Fetch and save a single type's schema. Used by the xargs workers.
fetch_one() {
  local type_name="$1"
  [[ -z "$type_name" ]] && return 0

  # AWS::S3::Bucket -> AWS__S3__Bucket  (colons replaced with underscores)
  local safe_name="${type_name//:/_}"
  local outfile="$OUTDIR/${safe_name}.json"

  # Resume support: skip anything already downloaded with content.
  if [[ -s "$outfile" ]]; then
    echo "skip (exists): $type_name"
    return 0
  fi

  echo "fetching: $type_name"

  local errfile desc
  errfile="$(mktemp)"

  # Default --output json returns the full DescribeType response (Schema,
  # ProvisioningType, Documentation, etc.) as a single JSON object.
  if desc="$(aws cloudformation describe-type \
        --profile "$PROFILE" \
        --type RESOURCE \
        --type-name "$type_name" \
        --region "$REGION" \
        --output json 2>"$errfile")"; then
    # Keep only the fields we care about (jq required). Fall back to the raw
    # response if jq is unavailable or the filter fails.
    if command -v jq >/dev/null 2>&1 && printf '%s' "$desc" \
        | jq '{TypeName, Description, ProvisioningType, Schema}' >"$outfile" 2>/dev/null; then
      :
    else
      printf '%s\n' "$desc" >"$outfile"
    fi
  else
    echo "  FAILED: $type_name -- $(tr '\n' ' ' <"$errfile")"
    # Single short line; O_APPEND keeps concurrent worker writes from interleaving.
    echo "$type_name" >>"$FAILED_LOG"
  fi
  rm -f "$errfile"
}
export -f fetch_one
export FAILED_LOG

# Worker mode: invoked once per type by xargs.
if [[ "${1:-}" == "--fetch-one" ]]; then
  fetch_one "${2:-}"
  exit 0
fi

# ---- main ----
mkdir -p "$OUTDIR"
: > "$FAILED_LOG"

echo "Listing public AWS resource types in $REGION (profile: $PROFILE) ..."
# The AWS CLI auto-paginates, so this returns every type. --output text gives
# one type name per line.
mapfile -t TYPES < <(
  aws cloudformation list-types \
    --profile "$PROFILE" \
    --region "$REGION" \
    --type RESOURCE \
    --visibility PUBLIC \
    --filters Category=AWS_TYPES \
    --query "TypeSummaries[].TypeName" \
    --output text | tr '\t' '\n'
)

total="${#TYPES[@]}"
echo "Found $total resource types. Fetching with $PARALLEL workers ..."

printf '%s\n' "${TYPES[@]}" \
  | xargs -r -P "$PARALLEL" -I{} "$0" --fetch-one {}

failures="$(grep -c . "$FAILED_LOG" 2>/dev/null || echo 0)"
echo "Done. Type descriptions in '$OUTDIR/'."
if [[ "$failures" -gt 0 ]]; then
  echo "$failures type(s) failed; see $FAILED_LOG (re-run the script to retry — completed files are skipped)."
fi
