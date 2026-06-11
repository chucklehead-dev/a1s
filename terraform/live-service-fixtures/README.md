# Live Service-Wave Fixtures

The S3 / DynamoDB / Kinesis / SQS / Lambda resources the service-wave live
tests browse (read-only lane) and mutate (opt-in mutation lane). EKS is
omitted.

## This stack is NEVER part of the default free-tier fixture lane

`terraform/live-bombadil-fixtures/` is "intentionally no-run or empty
resources" — the always-on, free-tier read-only browse lane. This stack
carries a continuous cost (the Kinesis shard) and seeded data, exactly like
`terraform/live-ssm-fixture/` carries a running instance. It has its own state
key (`stacks/live-service-fixtures/terraform.tfstate`), so applying or
destroying it never touches the Bombadil fixtures. **Destroy it when idle.**

## What it creates

| Resource                       | Name (default prefix `a1s-bombadil-svc`) | For                                   |
| ------------------------------ | ----------------------------------------- | ------------------------------------- |
| S3 bucket + 4 sample objects   | `a1s-bombadil-svc-<acct>-<region>-<rand>` | S3 prefix-aware browser (drill into `logs/2026/`) |
| DynamoDB table (on-demand) + 3 items | `a1s-bombadil-svc-orders`             | DynamoDB query-first viewer (`customer#alice` partition, `gsi1` index) |
| Kinesis stream (1 shard)       | `a1s-bombadil-svc-events`                 | Kinesis shard tailer                  |
| SQS queue + DLQ (redrive)      | `a1s-bombadil-svc-tasks` / `-tasks-dlq`   | SQS bounded poll / peek / redrive     |
| Lambda (arm64 inline echo)     | `a1s-bombadil-svc-echo`                   | Lambda invoke feature                 |

All `a1s-*` named (the CI provisioner's managed prefix), `Project=a1s` tagged
(the sweeper tag, via provider `default_tags`), single region/account.

## Cost (~$0.40/month while applied; $0 destroyed)

| Item                              | ~Monthly             |
| --------------------------------- | -------------------- |
| Kinesis 1 shard                   | ~$0.36 (+$0.014/1M PUT) |
| DynamoDB on-demand                | ~$0 idle (per-request) |
| SQS standard queue + DLQ          | ~$0 (1M requests free) |
| Lambda (arm64, a few invokes)     | ~$0 (free tier)      |
| S3 (a handful of tiny objects)    | negligible           |
| **Total**                         | **~$0.40**           |

The Kinesis shard is the only standing charge — destroy the stack when not
testing. Records age out of the 24h retention window on their own.

## Prerequisites

- The `a1s-ci-resource-boundary` policy must exist in the fixture account
  (created by `terraform/ci-foundation`) — the Lambda execution role wears it.
- `aws` CLI for the seed/teardown scripts; `jq` for the DynamoDB sweep.

Account-specific values are never committed. Supply them as `TF_VAR_*`:

```bash
export TF_VAR_fixture_account_id='<acct>'
export TF_VAR_region='<region>'
export TF_VAR_terraform_role_arn='arn:aws:iam::<acct>:role/<deployer-or-provisioner-role>'  # optional

tofu init -backend-config="bucket=<state-bucket>" -backend-config="region=<state-region>"
tofu apply
```

## Seeding (non-terraform-seedable data)

Terraform cannot enqueue Kinesis records or SQS messages (both are data-plane
calls). The `scripts/` seeders do:

```bash
# Kinesis — the tailer defaults to LATEST, so seed AFTER starting the tail, or
# pick TRIM_HORIZON in the tail form to read records seeded within 24h.
STREAM_NAME=$(tofu -chdir=terraform/live-service-fixtures output -raw kinesis_stream_name) \
REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
  terraform/live-service-fixtures/scripts/seed-kinesis.sh 5

# SQS — purges then re-enqueues a known set (reads consume, so reset first).
QUEUE_URL=$(tofu -chdir=terraform/live-service-fixtures output -raw sqs_queue_url) \
REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
  terraform/live-service-fixtures/scripts/seed-sqs.sh 4
```

The DynamoDB items and S3 objects ARE terraform-seeded (`aws_dynamodb_table_item`,
`aws_s3_object`), so no script is needed for them.

## Teardown (first-class — destroy regularly)

Three layers, smallest blast radius first:

1. **Per-test cleanup** (the mutation lane's own `always()` step) deletes what
   each test created. See `docs/recommendations/service-live-testing.md`.
2. **Between-run reset** for SQS (reads consume) — purge + reseed:
   ```bash
   QUEUE_URL=... DLQ_URL=... REGION=... \
     terraform/live-service-fixtures/scripts/teardown-sqs.sh
   ```
3. **Tagged/convention sweeper** — removes mutation-lane orphans
   (`a1s-mutation-test/` S3 keys, `a1s-mutation-test#` DynamoDB items) without
   touching the seeded fixtures:
   ```bash
   BUCKET=... TABLE=... REGION=... \
     terraform/live-service-fixtures/scripts/sweep.sh   # DRY_RUN=1 to preview
   ```
4. **Full destroy** — the whole stack is terraform-destroyable; do this when
   idle so the Kinesis shard stops billing:
   ```bash
   tofu destroy   # the stack is not meant to idle
   ```
