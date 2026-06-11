#!/usr/bin/env bash
#
# sweep.sh — delete TEST-CREATED data left in the live-service fixtures by the
# opt-in mutation lane, without touching the terraform-managed fixtures
# themselves.
#
# The mutation lane creates artifacts under a recognizable convention so this
# sweeper can find and remove them deterministically:
#
#   - S3:        objects under the key prefix  a1s-mutation-test/
#   - DynamoDB:  items whose partition key is  a1s-mutation-test#<...>
#   - SQS:       messages — handled by teardown-sqs.sh (purge), not here
#                (SQS has no per-message tag/list-and-delete; purge is the sweep)
#
# Lambda invokes and Kinesis produces leave no durable resource to sweep
# (the invoke IS the test; Kinesis records age out of the 24h retention window).
#
# This sweeper is the SAFETY NET for the mutation lane's per-test always()
# cleanup: if a test crashes before its own cleanup runs, this removes the
# orphans. It NEVER deletes the seeded fixture data (customer#alice/#bob items,
# the sample S3 objects) — only the a1s-mutation-test* convention.
#
# Usage (from terraform outputs):
#   BUCKET=$(tofu -chdir=terraform/live-service-fixtures output -raw bucket_name) \
#   TABLE=$(tofu -chdir=terraform/live-service-fixtures output -raw dynamodb_table_name) \
#   REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
#     terraform/live-service-fixtures/scripts/sweep.sh
#
# Needs: s3:ListBucket + s3:DeleteObject, dynamodb:Query|Scan + dynamodb:DeleteItem
# on the a1s-* resources (poweruser covers these). Set DRY_RUN=1 to list only.

set -euo pipefail

REGION="${REGION:?set REGION to the fixture region}"
BUCKET="${BUCKET:-}"
TABLE="${TABLE:-}"
DRY_RUN="${DRY_RUN:-0}"
MUTATION_PREFIX="a1s-mutation-test"

if ! command -v aws >/dev/null 2>&1; then
  echo "aws CLI not found on PATH" >&2
  exit 1
fi

sweep_s3() {
  [[ -z "${BUCKET}" ]] && { echo "BUCKET unset; skipping S3 sweep"; return 0; }
  echo "Sweeping S3 s3://${BUCKET}/${MUTATION_PREFIX}/ ..."

  local keys
  keys=$(aws s3api list-objects-v2 \
    --region "${REGION}" \
    --bucket "${BUCKET}" \
    --prefix "${MUTATION_PREFIX}/" \
    --query 'Contents[].Key' \
    --output text 2>/dev/null || true)

  if [[ -z "${keys}" || "${keys}" == "None" ]]; then
    echo "  no test objects to sweep"
    return 0
  fi

  for key in ${keys}; do
    if [[ "${DRY_RUN}" == "1" ]]; then
      echo "  [dry-run] would delete s3://${BUCKET}/${key}"
    else
      aws s3api delete-object --region "${REGION}" --bucket "${BUCKET}" --key "${key}" >/dev/null
      echo "  deleted s3://${BUCKET}/${key}"
    fi
  done
}

sweep_dynamodb() {
  [[ -z "${TABLE}" ]] && { echo "TABLE unset; skipping DynamoDB sweep"; return 0; }
  echo "Sweeping DynamoDB ${TABLE} items with pk begins_with ${MUTATION_PREFIX}# ..."

  # Scan for the test items (the table is tiny; a scan is fine for a sweeper).
  local items
  items=$(aws dynamodb scan \
    --region "${REGION}" \
    --table-name "${TABLE}" \
    --filter-expression "begins_with(pk, :p)" \
    --expression-attribute-values "{\":p\":{\"S\":\"${MUTATION_PREFIX}#\"}}" \
    --projection-expression "pk,sk" \
    --query 'Items' \
    --output json 2>/dev/null || echo '[]')

  if [[ "${items}" == "[]" || -z "${items}" ]]; then
    echo "  no test items to sweep"
    return 0
  fi

  # Each item carries pk and sk; delete by key. jq parses the scan output.
  if ! command -v jq >/dev/null 2>&1; then
    echo "  jq not found; cannot parse scan output for delete. Install jq or delete manually." >&2
    return 1
  fi

  echo "${items}" | jq -c '.[]' | while read -r item; do
    local key
    key=$(echo "${item}" | jq -c '{pk: .pk, sk: .sk}')
    if [[ "${DRY_RUN}" == "1" ]]; then
      echo "  [dry-run] would delete item ${key}"
    else
      aws dynamodb delete-item \
        --region "${REGION}" \
        --table-name "${TABLE}" \
        --key "${key}" >/dev/null
      echo "  deleted item ${key}"
    fi
  done
}

sweep_s3
sweep_dynamodb

echo "Sweep complete. (SQS test messages are swept by teardown-sqs.sh purge.)"
