# Service-wave live-testing strategy

The live-AWS test strategy for the service-wave features (S3, DynamoDB,
Kinesis, SQS, plus the already-shipped Lambda invoke and CloudWatch metrics).
EKS is out of scope here. This document is the companion to
`docs/recommendations/service-wave-design.md` (the feature designs and the
exact AWS calls) and to the terraform under `terraform/live-service-fixtures/`
and `terraform/ci-foundation/`.

Two principles drive everything below:

1. **Read-only by default, mutation opt-in.** The default live lane never
   mutates AWS. The mutation lane is a separate, explicitly-enabled path.
2. **Teardown is first-class.** Every fixture is terraform-destroyable; every
   mutation cleans up after itself; a sweeper catches the orphans; the
   cost-bearing fixtures are destroyed when idle.

## Table of contents

1. [The fixture stack and why it is separate](#1-the-fixture-stack-and-why-it-is-separate)
2. [The READ-ONLY live lane (default, safe)](#2-the-read-only-live-lane-default-safe)
3. [The OPTIONAL live-MUTATION lane (opt-in)](#3-the-optional-live-mutation-lane-opt-in)
4. [Teardown — per service](#4-teardown--per-service)
5. [Cost notes and destroy-when-idle](#5-cost-notes-and-destroy-when-idle)
6. [The policy gaps this closes (ci-foundation deltas)](#6-the-policy-gaps-this-closes-ci-foundation-deltas)
7. [Re-apply, seed, and teardown command reference](#7-re-apply-seed-and-teardown-command-reference)

---

## 1. The fixture stack and why it is separate

The service-wave fixtures live in a NEW sibling stack,
`terraform/live-service-fixtures/`, not in `terraform/live-bombadil-fixtures/`.

`live-bombadil-fixtures` is, by its own README, "intentionally no-run or empty
resources" — the always-on, free-tier read-only browse lane (empty S3 bucket,
VPC, read-only role per account). The service fixtures are different in kind:

- they carry seeded data (DynamoDB items, S3 objects),
- one of them (the Kinesis shard) carries a continuous, non-zero cost,
- the Lambda needs an execution role and a build artifact.

This is exactly the shape of `terraform/live-ssm-fixture/` (one running
instance, cost-bearing, separately destroyable). So the service fixtures follow
that precedent: their own state key
(`stacks/live-service-fixtures/terraform.tfstate`), applied and **destroyed
independently** of the free-tier lane. Destroying the service fixtures to stop
the Kinesis charge never disturbs the Bombadil read-only browse fixtures.

What the stack creates (all `a1s-*` named, `Project=a1s` tagged, one
region/account):

| Fixture                        | Resource                                  | Lane(s)                  |
| ------------------------------ | ----------------------------------------- | ------------------------ |
| S3 bucket + 4 sample objects   | `aws_s3_bucket` + `aws_s3_object` ×4       | read (browse), mutation (put/delete) |
| DynamoDB on-demand table + 3 items | `aws_dynamodb_table` + `aws_dynamodb_table_item` ×3 | read (query/scan), mutation (put/delete) |
| Kinesis 1-shard stream         | `aws_kinesis_stream`                       | read (tail), mutation (produce) |
| SQS queue + DLQ                | `aws_sqs_queue` ×2 + redrive policies      | read (peek), mutation (consume/send/redrive) |
| Lambda arm64 echo + exec role  | `aws_lambda_function` + role               | mutation (invoke)        |

CloudWatch metrics need NO fixture: the metrics pane reads metrics that the
other fixtures and the account already emit (S3 request metrics, Lambda
invocations, DynamoDB consumed capacity, Kinesis incoming records). The gap for
metrics is purely the IAM read grant (§6), not a resource.

---

## 2. The READ-ONLY live lane (default, safe)

This is what `bombadil-live.yml` runs by default. It browses through the
`a1s-ci-readonly` role (chained from lane B), which has NO mutation grant —
read-only is enforced at the IAM layer, not just by the app's read-only gate.

Per service, the read-only lane exercises:

- **S3** — browse objects: `ListObjectsV2` (prefix-delimited, drill into
  `logs/2026/`), `HeadObject` for detail-backed columns, `GetObject` (range)
  for the object viewer, presigned-GET copy (client-side signing, no AWS
  state). No `PutObject`, no `DeleteObject`.
- **DynamoDB** — `DescribeTable` (key schema + the `gsi1` index), `Query` on
  the seeded `customer#alice` partition (returns 2 items), and the explicit
  cost-warned `Scan` (capped to one page). No `PutItem`, no `DeleteItem`.
- **Kinesis** — tail: `ListShards`, `GetShardIterator`, polled `GetRecords`.
  Default iterator is `LATEST`, so seed the stream AFTER starting the tail (or
  pick `TRIM_HORIZON` to read records seeded within the 24h retention window —
  see seeding, §7). No `PutRecord`.
- **SQS — PEEK, with the visibility-timeout caveat.** This is the one read
  path that has a side effect, and it is documented prominently both here and
  inline in the surface:

  > **SQS has no side-effect-free peek.** `ReceiveMessage` (the peek) starts a
  > *visibility timeout* during which the received messages are invisible to
  > other consumers. a1s peeks but NEVER calls `DeleteMessage`, so the messages
  > reappear after the timeout (30s on the fixture queue). The read-only lane
  > is therefore safe — it removes nothing — but a peeked message is briefly
  > hidden. For a FIFO queue, peeking holds the message group's head invisible
  > until the timeout elapses. The fixture queue is standard (not FIFO) to keep
  > the read lane's side effect minimal.

  The read-only role grants `sqs:ReceiveMessage` but not `DeleteMessage` /
  `SendMessage`, so peek is the only reachable operation.
- **CloudWatch metrics / logs / CloudTrail** — the metrics pane
  (`GetMetricData` / `ListMetrics`), the event-stream pane (`logs:FilterLog
  Events` / `GetLogEvents`, `cloudtrail:LookupEvents`). All reads.
- **Lambda** — browse/detail only: `GetFunction`, `ListFunctions`,
  `GetFunctionConfiguration`. `InvokeFunction` is a mutation and is NOT in the
  read-only role.

The existing Bombadil live safety properties hold unchanged: the run must never
submit a mutation, never reach device-auth, and never show mutation-progress
status. The peek side effect does not violate "never submit a mutation" — it
deletes nothing — but it is called out so a reviewer reading the trace
understands why messages briefly disappear from the queue.

### How the read-only lane runs

`.github/workflows/bombadil-live.yml` already drives the read-only lane through
the `sandbox-N-readonly` SDK profiles. The service-wave surfaces add no new
workflow wiring for the read path — they browse through the same readonly role,
which now carries the service-wave read grants (§6). To point a run at a
service fixture, set the workflow's `resource-type` input
(e.g. `AWS::DynamoDB::Table`, `AWS::Kinesis::Stream`, `AWS::SQS::Queue`) and the
active scope to the service-fixture account/region.

For Kinesis and SQS, seed the data-plane content first (§7) — Kinesis records
and SQS messages cannot be terraform-seeded.

---

## 3. The OPTIONAL live-MUTATION lane (opt-in)

The mutation lane exercises the write paths: S3 upload/delete, DynamoDB
put/delete, SQS send/consume, Lambda invoke, Kinesis produce. It is:

- **clearly separated** — a distinct path through the `a1s-ci-poweruser` role,
  NEVER the readonly role;
- **opt-in** — never part of the default read-only Bombadil spec. It would run
  as a separate, explicitly-dispatched job (a `live-mutation` lane in a future
  workflow, or a local run with the poweruser profile);
- **always cleaning up** — every mutation has a matching cleanup, layered (§4).

It is NOT covered by `bombadil-live.yml` today (that workflow's a1s config uses
only the readonly profiles). When a mutation lane is added, it follows the
existing topology: lane B → `a1s-ci-poweruser`, the poweruser profiles are
already written by the workflow's "Write AWS config profiles" step (they exist
but are currently unreferenced by the read-only config — see the workflow
header comment).

### The mutation-test convention (so cleanup is deterministic)

Mutation tests create artifacts under a recognizable convention so the sweeper
(§4) can find and remove them WITHOUT touching the seeded fixtures:

- **S3** — uploaded/put objects use the key prefix `a1s-mutation-test/`.
- **DynamoDB** — created/put items use partition keys
  `a1s-mutation-test#<...>`.
- **SQS** — sent messages are tagged in their body (`"source":"a1s-mutation
  -test"`); cleanup is a queue purge, not per-message (SQS has no list-and-
  delete-by-tag).
- **Kinesis produce / Lambda invoke** — leave no durable resource: a produced
  record ages out of the 24h retention window; an invoke IS the test and
  returns a payload. Neither needs a sweep.

The seeded fixture data (`customer#alice` items, the `readme.json` sample
object) never uses the `a1s-mutation-test` convention, so the sweeper provably
cannot delete it.

### Per-mutation cleanup, in the test

Each mutation test owns an `always()`-style cleanup that undoes its own write:

- S3 put/upload → `DeleteObject` of the key it wrote.
- DynamoDB put/create → `DeleteItem` of the key it wrote.
- SQS send → the test consumes (and deletes) what it sent, or the purge resets.
- SQS consume → already a delete; nothing to undo (re-seed restores the set).
- Kinesis produce / Lambda invoke → nothing durable to undo.

`always()` cleanup is the first line; the sweeper (§4) is the safety net for a
test that crashes before its cleanup runs.

---

## 4. Teardown — per service

**Teardown is a first-class maintainer requirement: fixtures are
terraform-destroyable, mutations clean up, and the cost-bearing stack is
destroyed when idle.** Four layers, smallest blast radius first.

### Layer 1 — per-test `always()` cleanup (mutation lane)

Each mutation test deletes what it created (§3). Runs even on test failure.

### Layer 2 — between-run reset (SQS, because reads consume)

SQS is special: `ReceiveMessage` starts a visibility timeout and the consume
path deletes. So a deterministic next run needs the queue reset to a known set.
The mechanism is **purge + reseed**, NOT terraform destroy:

```bash
terraform/live-service-fixtures/scripts/teardown-sqs.sh   # purge main + DLQ
terraform/live-service-fixtures/scripts/seed-sqs.sh 4      # re-enqueue a known set
```

`PurgeQueue` is the SQS teardown — it empties in-flight, visible, and delayed
messages in one call. AWS rate-limits it to once per 60s per queue, so the
between-run reset must not loop tightly.

### Layer 3 — tagged/convention sweeper (mutation-lane orphans)

`scripts/sweep.sh` deletes mutation-lane orphans by the `a1s-mutation-test`
convention (§3) — `a1s-mutation-test/` S3 keys and `a1s-mutation-test#`
DynamoDB items — and leaves the seeded fixtures intact. SQS orphans are swept
by the layer-2 purge (SQS has no per-message list-and-delete). Run it after a
mutation batch, or on a schedule, as the safety net:

```bash
BUCKET=... TABLE=... REGION=... terraform/live-service-fixtures/scripts/sweep.sh
# DRY_RUN=1 to preview without deleting.
```

The sweeper relies on the `Project=a1s` tag (applied via the stack's provider
`default_tags`) and the `a1s-mutation-test` naming convention to distinguish
test-created data from the fixtures. It never deletes a tagged FIXTURE — only
artifacts under the mutation convention.

### Layer 4 — full terraform destroy (the whole stack)

The entire stack is destroyable. `force_destroy` on the S3 bucket empties it;
`aws_dynamodb_table_item` issues `DeleteItem` at destroy; the Kinesis stream,
SQS queues, Lambda, and execution role all delete cleanly.

```bash
tofu -chdir=terraform/live-service-fixtures destroy
```

**Do this when idle** — it stops the Kinesis shard charge (the only standing
cost). The stack is not meant to idle.

### Per-service summary

| Service   | What the mutation lane creates | Teardown mechanism                         |
| --------- | ------------------------------- | ------------------------------------------ |
| S3        | objects under `a1s-mutation-test/` | per-test `DeleteObject`; sweeper; `force_destroy` on destroy |
| DynamoDB  | items `a1s-mutation-test#…`     | per-test `DeleteItem`; sweeper; table destroy |
| SQS       | sent messages; consumed deletes | **purge + reseed** between runs; queue destroy |
| Kinesis   | produced records                | none needed — 24h retention ages them out; stream destroy |
| Lambda    | nothing durable                 | none needed — invoke returns a payload; function destroy |
| CloudWatch| nothing — reads only            | n/a                                        |

### Concurrency — all AWS-interfacing workflows MUST use `group: aws-live`

All GitHub Actions workflows that touch AWS (cleanup, Terraform apply, live
tests, future service/SSM live lanes) use the shared concurrency group:

```yaml
concurrency:
  group: aws-live
  cancel-in-progress: false
```

`cancel-in-progress: false` means QUEUE, not cancel — a running cleanup waits
for an active test to finish before proceeding, and vice versa. Never use a
narrower group (e.g. `terraform-apply`) for an AWS-touching workflow; it would
allow a cleanup and a live test to race on the same account resources.

---

## 5. Cost notes and destroy-when-idle

| Fixture                  | ~Monthly while applied | Idle behaviour                          |
| ------------------------ | ---------------------- | --------------------------------------- |
| Kinesis 1 shard          | ~$0.36 (+$0.014 / 1M PUT) | **the only standing charge** — destroy when idle |
| DynamoDB on-demand       | ~$0                    | per-request billing; idle table is free |
| SQS standard + DLQ       | ~$0                    | 1M requests/mo free; idle queue is free |
| Lambda arm64 echo        | ~$0                    | free tier; charged only per invoke      |
| S3 (a few tiny objects)  | negligible             | a handful of KB                         |
| **Stack total**          | **~$0.40/mo**          | **$0 when destroyed**                    |

Guidance: apply the stack when running service-wave live tests, destroy it when
done. The DynamoDB/SQS/Lambda/S3 fixtures are near-zero even left applied, but
the Kinesis shard accrues ~$0.36/mo, so the destroy-when-idle discipline (the
`live-ssm-fixture` precedent) applies. The free-tier `live-bombadil-fixtures`
stack can stay applied indefinitely; this one should not idle.

---

## 6. The policy gaps this closes (ci-foundation deltas)

The service-wave features reach AWS directly (S3/DynamoDB/Kinesis/SQS/Lambda
data-plane and metrics calls), NOT through CloudControl, so each action needs
an explicit IAM grant. `ViewOnlyAccess` (on the readonly role) covers
`List*`/`Describe*` shapes but NOT the data reads (`GetObject`, `Query`,
`ReceiveMessage`, `GetRecords`, `GetMetricData`). The gaps, all closed in
`terraform/ci-foundation/`:

- **SCP `allowed_services`** (`scps/variables.tf`) — added `kinesis` and
  `lambda` (the SCP allowlist denies any service not listed before it reaches
  IAM). `cloudwatch` was already present; its comment now records why it cannot
  be CloudControl-proxied.
- **readonly role** (`modules/target-account/readonly.tf`) — added a
  `ServiceWaveReads` statement: `cloudwatch:GetMetricData`/`ListMetrics`/
  `GetMetricStatistics`; `dynamodb:Query`/`Scan`/`GetItem`; `kinesis:ListShards`
  /`GetShardIterator`/`GetRecords`/`DescribeStream*`/`ListStreams`;
  `lambda:GetFunction`/`GetFunctionConfiguration`/`ListFunctions`;
  `s3:GetObject`/`ListBucket`; `sqs:ReceiveMessage` (PEEK). No mutation
  reachable from this role.
- **poweruser role** (`modules/target-account/poweruser.tf`) — added
  a1s-*-scoped, region-fenced mutation statements: `s3:Put`/`DeleteObject`;
  `dynamodb:Put`/`DeleteItem`; `sqs:Send`/`Delete`/`PurgeQueue`;
  `kinesis:PutRecord(s)`; `lambda:InvokeFunction`. `test_mutation_services`
  default gained `kinesis`, `lambda`.
- **boundary** (`modules/target-account/boundary.tf`) — the resource-boundary
  (the ceiling on roles terraform creates) gained `LambdaExecutionLogs`
  (`/aws/lambda/a1s-*` log writes for the echo function's execution role); the
  provisioner-boundary's `FixtureServices` ceiling gained
  `dynamodb`/`kinesis`/`sqs`/`lambda`.
- **provisioner role** (`modules/target-account/provisioner.tf`) — lifecycle
  for the new fixtures (DynamoDB table + items, Kinesis stream, SQS queue + DLQ,
  Lambda function), `s3:PutObject` for the seeded objects, the
  `AWSLambdaBasicExecutionRole` managed-policy attach, and `PassRole` to
  `lambda.amazonaws.com`.

Every statement is least-privilege, region-conditioned, scoped to `a1s-*`
resources where the API expresses resource-level ARNs, and commented.

---

## 7. Re-apply, seed, and teardown command reference

The maintainer applies — these are the exact commands. Account-specific values
are never committed; supply them as `TF_VAR_*` (or a gitignored
`*.auto.tfvars`).

### 7a. The SCP stack (from the org-management account)

The service allowlist (`kinesis`, `lambda`) is in `scps/`. Applied by an admin
from the management account (the CI lanes cannot touch it):

```bash
cd terraform/ci-foundation/scps
export TF_VAR_ou_id='<ou-id>'
export TF_VAR_allowed_regions='["<region-1>","<region-2>"]'
# state lives in the bucket created by ci-foundation; if applying standalone
# use the same -backend-config the README's bootstrap step uses:
tofu init -backend-config="bucket=<state-bucket>" -backend-config="region=<state-region>"
tofu apply   # re-applies the widened service-allowlist SCP
```

### 7b. ci-foundation (via the bootstrap role, the backend assume_role flag)

The readonly/poweruser/boundary/provisioner deltas are in the target-account
module. Applied by an admin via the bootstrap role
(`OrganizationAccountAccessRole`), which the providers.tf already assumes per
account:

```bash
cd terraform/ci-foundation
export TF_VAR_central_account_id='<central-acct>'
export TF_VAR_account_ids='["<target-1>","<target-2>","<target-3>","<target-4>"]'
export TF_VAR_allowed_regions='["<region-1>","<region-2>"]'
export TF_VAR_github_org='<github-org>'
export TF_VAR_github_repo='<github-repo>'
# the providers assume_role into each account via the bootstrap role; the S3
# backend itself may need an assume_role for cross-account state:
tofu init \
  -backend-config="bucket=<state-bucket>" \
  -backend-config="region=<state-region>" \
  -backend-config="role_arn=arn:aws:iam::<state-acct>:role/<state-access-role>"
tofu apply   # re-applies the readonly/poweruser/boundary/provisioner deltas
```

(If the state bucket lives in the central account and the admin already has
access, the `-backend-config="role_arn=..."` line is optional — it is the
backend assume_role flag for the case where state access needs a separate
role.)

### 7c. The fixtures (lane A, or manual)

The service fixtures apply via the per-account `a1s-ci-provisioner` role (lane
A) or a manual admin run:

```bash
cd terraform/live-service-fixtures
export TF_VAR_fixture_account_id='<acct>'
export TF_VAR_region='<region>'
export TF_VAR_terraform_role_arn='arn:aws:iam::<acct>:role/a1s-ci-provisioner'  # or an admin role
tofu init -backend-config="bucket=<state-bucket>" -backend-config="region=<state-region>"
tofu apply
```

(The provisioner role must already carry the deltas from 7b — apply
ci-foundation before the fixtures.)

### 7d. Seed the non-terraform-seedable data

```bash
# Kinesis records (run after starting a LATEST tail, or use TRIM_HORIZON):
STREAM_NAME=$(tofu -chdir=terraform/live-service-fixtures output -raw kinesis_stream_name) \
REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
  terraform/live-service-fixtures/scripts/seed-kinesis.sh 5

# SQS messages (purges then re-enqueues a known set):
QUEUE_URL=$(tofu -chdir=terraform/live-service-fixtures output -raw sqs_queue_url) \
REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
  terraform/live-service-fixtures/scripts/seed-sqs.sh 4
```

### 7e. Teardown

```bash
# Between SQS runs (reads consume — reset to a known set):
QUEUE_URL=$(tofu -chdir=terraform/live-service-fixtures output -raw sqs_queue_url) \
DLQ_URL=$(tofu -chdir=terraform/live-service-fixtures output -raw sqs_dlq_url) \
REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
  terraform/live-service-fixtures/scripts/teardown-sqs.sh

# Sweep mutation-lane orphans (safety net; DRY_RUN=1 to preview):
BUCKET=$(tofu -chdir=terraform/live-service-fixtures output -raw bucket_name) \
TABLE=$(tofu -chdir=terraform/live-service-fixtures output -raw dynamodb_table_name) \
REGION=$(tofu -chdir=terraform/live-service-fixtures output -raw region) \
  terraform/live-service-fixtures/scripts/sweep.sh

# Full destroy when idle (stops the Kinesis charge):
tofu -chdir=terraform/live-service-fixtures destroy
```

Validate any terraform change before applying:

```bash
tofu fmt -check -recursive terraform/
tofu -chdir=terraform/<stack> init -backend=false && tofu -chdir=terraform/<stack> validate
```
