#!/usr/bin/env bash
#
# Mutate the running ingest demo world into the post-repair state for short
# S3-after recordings. Source tests/vhs/.demo-env.sh first.
set -euo pipefail

base_url="${AWS_ENDPOINT_URL:?source tests/vhs/.demo-env.sh first}"

curl -fsS "$base_url/" \
  -H 'Content-Type: application/x-amz-json-1.0' \
  -H 'X-Amz-Target: CloudControl.UpdateResource' \
  --data-binary @- >/dev/null <<'JSON'
{
  "TypeName": "AWS::IAM::ManagedPolicy",
  "Identifier": "s3-processed-write-policy",
  "PatchDocument": "[{\"op\":\"add\",\"path\":\"/PolicyDocument/Statement/0/Action/-\",\"value\":\"s3:PutObject\"}]"
}
JSON

curl -fsS "$base_url/2015-03-31/functions/s3-processor-dev/invocations" \
  -H 'Content-Type: application/json' \
  -H 'X-Amz-Invocation-Type: RequestResponse' \
  --data-binary '{"bucket":"customer-ingest-dev","key":"incoming/order-042.json"}' \
  >/dev/null
