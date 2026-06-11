#!/usr/bin/env bash
#
# seed-kinesis.sh — top the live-service-fixtures Kinesis stream up with a few
# records so the shard tailer has something to read.
#
# WHY A SCRIPT (not terraform): PutRecord is a data-plane call; terraform
# cannot enqueue Kinesis records. Run this just before a tail test. The tailer
# defaults to LATEST, so seed AFTER the tail starts, or pick TRIM_HORIZON /
# AT_TIMESTAMP in the tail form to read records seeded within the retention
# window (24h by default).
#
# Usage:
#   STREAM_NAME=a1s-bombadil-svc-events REGION=us-east-1 \
#     terraform/live-service-fixtures/scripts/seed-kinesis.sh [count]
#
# Or pass the terraform output:
#   STREAM_NAME=$(tofu -chdir=terraform/live-service-fixtures output -raw kinesis_stream_name) \
#   REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
#     terraform/live-service-fixtures/scripts/seed-kinesis.sh 5
#
# Credentials: ambient (whatever aws-cli resolves) — the poweruser/provisioner
# role for the fixture account. Needs kinesis:PutRecord on the a1s-* stream.

set -euo pipefail

STREAM_NAME="${STREAM_NAME:?set STREAM_NAME to the fixture stream (kinesis_stream_name output)}"
REGION="${REGION:?set REGION to the fixture region}"
COUNT="${1:-5}"

if ! command -v aws >/dev/null 2>&1; then
  echo "aws CLI not found on PATH" >&2
  exit 1
fi

echo "Seeding ${COUNT} record(s) into Kinesis stream ${STREAM_NAME} (${REGION})..."

for i in $(seq 1 "${COUNT}"); do
  # Vary the partition key a little so records can land on different shards if
  # the stream is ever resharded; a single-shard stream takes them all anyway.
  partition_key="a1s-seed-$(( i % 3 ))"
  body=$(printf '{"seq":%d,"source":"a1s-seed","ts":"%s"}' \
    "${i}" "$(date -u +%Y-%m-%dT%H:%M:%SZ)")

  aws kinesis put-record \
    --region "${REGION}" \
    --stream-name "${STREAM_NAME}" \
    --partition-key "${partition_key}" \
    --data "${body}" \
    --cli-binary-format raw-in-base64-out \
    --output text >/dev/null

  echo "  put record ${i} (pk=${partition_key})"
done

echo "Done. ${COUNT} record(s) available for the next GetRecords poll."
