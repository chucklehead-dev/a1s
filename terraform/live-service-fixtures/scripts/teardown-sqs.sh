#!/usr/bin/env bash
#
# teardown-sqs.sh — purge the live-service-fixtures SQS queue (and its DLQ)
# between runs.
#
# WHY: a peek/consume run leaves messages in flight (received-but-not-deleted
# stay invisible until the visibility timeout; consumed ones are gone; sends
# add more). Purge resets the queue to empty so the next seed is deterministic.
# This is the SQS teardown mechanism: purge + reseed, NOT terraform destroy
# (the queue resource itself is reused across runs).
#
# Usage:
#   QUEUE_URL=$(tofu -chdir=terraform/live-service-fixtures output -raw sqs_queue_url) \
#   DLQ_URL=$(tofu -chdir=terraform/live-service-fixtures output -raw sqs_dlq_url) \
#   REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
#     terraform/live-service-fixtures/scripts/teardown-sqs.sh
#
# DLQ_URL is optional; if unset only the main queue is purged. PurgeQueue is
# rate-limited to once/60s per queue. Needs sqs:PurgeQueue on the a1s-* queues.

set -euo pipefail

QUEUE_URL="${QUEUE_URL:?set QUEUE_URL to the fixture queue (sqs_queue_url output)}"
REGION="${REGION:?set REGION to the fixture region}"
DLQ_URL="${DLQ_URL:-}"

if ! command -v aws >/dev/null 2>&1; then
  echo "aws CLI not found on PATH" >&2
  exit 1
fi

purge_one() {
  local url="$1"
  echo "Purging ${url}..."
  aws sqs purge-queue --region "${REGION}" --queue-url "${url}" || {
    echo "  purge failed (likely the 60s rate limit)" >&2
    return 1
  }
}

purge_one "${QUEUE_URL}"

if [[ -n "${DLQ_URL}" ]]; then
  purge_one "${DLQ_URL}" || true
fi

echo "Done. Queue(s) reset to empty."
