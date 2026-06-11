#!/usr/bin/env bash
#
# seed-sqs.sh — purge then re-enqueue a few messages on the live-service-
# fixtures SQS queue.
#
# WHY PURGE FIRST: SQS reads CONSUME (ReceiveMessage starts a visibility
# timeout; the consume lane deletes). To make a run deterministic, purge the
# queue and re-seed a known message set. PurgeQueue is rate-limited to once
# per 60s per queue by AWS, so do not loop this tightly.
#
# WHY A SCRIPT (not terraform): SendMessage is data-plane; terraform cannot
# enqueue. Run before a peek/consume test.
#
# Usage:
#   QUEUE_URL=https://sqs.us-east-1.amazonaws.com/<acct>/a1s-bombadil-svc-tasks \
#   REGION=us-east-1 \
#     terraform/live-service-fixtures/scripts/seed-sqs.sh [count]
#
# Or from terraform outputs:
#   QUEUE_URL=$(tofu -chdir=terraform/live-service-fixtures output -raw sqs_queue_url) \
#   REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
#     terraform/live-service-fixtures/scripts/seed-sqs.sh 4
#
# Set PURGE=0 to skip the purge (append instead of reset). Needs sqs:PurgeQueue
# and sqs:SendMessage on the a1s-* queue.

set -euo pipefail

QUEUE_URL="${QUEUE_URL:?set QUEUE_URL to the fixture queue (sqs_queue_url output)}"
REGION="${REGION:?set REGION to the fixture region}"
COUNT="${1:-4}"
PURGE="${PURGE:-1}"

if ! command -v aws >/dev/null 2>&1; then
  echo "aws CLI not found on PATH" >&2
  exit 1
fi

if [[ "${PURGE}" == "1" ]]; then
  echo "Purging queue ${QUEUE_URL} (rate-limited to once/60s)..."
  aws sqs purge-queue --region "${REGION}" --queue-url "${QUEUE_URL}" || {
    echo "  purge failed (likely the 60s rate limit); continuing to seed" >&2
  }
fi

echo "Seeding ${COUNT} message(s) into ${QUEUE_URL} (${REGION})..."

for i in $(seq 1 "${COUNT}"); do
  body=$(printf '{"task":%d,"source":"a1s-seed","ts":"%s"}' \
    "${i}" "$(date -u +%Y-%m-%dT%H:%M:%SZ)")

  aws sqs send-message \
    --region "${REGION}" \
    --queue-url "${QUEUE_URL}" \
    --message-body "${body}" \
    --output text >/dev/null

  echo "  sent message ${i}"
done

echo "Done. ${COUNT} message(s) waiting to be peeked."
