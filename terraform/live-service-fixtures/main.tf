# Live service-wave fixtures: the S3 / DynamoDB / Kinesis / SQS / Lambda
# resources the service-wave live tests browse and (on the opt-in mutation
# lane) mutate. EKS is omitted entirely.
#
# WHY A SEPARATE STACK (not live-bombadil-fixtures):
#   - live-bombadil-fixtures is "intentionally no-run or empty resources"
#     (its README) — the always-on, free-tier read-only browse lane.
#   - This stack carries a continuous cost (the Kinesis shard, ~$0.36/mo) and
#     seeded data, exactly like live-ssm-fixture carries a running instance.
#     Its own state key lets the maintainer destroy it when idle WITHOUT
#     disturbing the free-tier Bombadil fixtures. Destroy-when-idle is the
#     guidance (see docs/recommendations/service-live-testing.md).
#
# Everything is a1s-* named (under the provisioner's managed prefix), carries
# Project=a1s (the sweeper tag, applied via the provider default_tags), and
# lives in one region/account.

locals {
  name = var.name_prefix
  tags = {
    Project   = "a1s"
    Purpose   = "live-service"
    ManagedBy = "terraform"
  }
}

data "aws_caller_identity" "current" {}

# ---------------------------------------------------------------------------
# S3: sample objects in a dedicated a1s-* bucket
# ---------------------------------------------------------------------------
# A prefix-nested object tree so the S3 prefix-aware browser has folders to
# drill into (top/, top/nested/) and objects of a couple of content types.
# force_destroy empties the bucket on terraform destroy (teardown).

resource "random_id" "bucket_suffix" {
  byte_length = 4
}

resource "aws_s3_bucket" "samples" {
  bucket        = lower("${local.name}-${var.fixture_account_id}-${var.region}-${random_id.bucket_suffix.hex}")
  force_destroy = true
  tags          = local.tags
}

resource "aws_s3_bucket_public_access_block" "samples" {
  bucket                  = aws_s3_bucket.samples.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

# Sample objects: a JSON doc (exercises the shape-detector render), a text
# file, and two under a nested prefix so DrillIntoPrefix has a folder.
resource "aws_s3_object" "sample_json" {
  bucket       = aws_s3_bucket.samples.id
  key          = "readme.json"
  content      = jsonencode({ name = "a1s-sample", kind = "fixture", nested = { ok = true } })
  content_type = "application/json"
  tags         = local.tags
}

resource "aws_s3_object" "sample_text" {
  bucket       = aws_s3_bucket.samples.id
  key          = "notes.txt"
  content      = "a1s live-service-fixtures sample object.\nBrowsed read-only by default.\n"
  content_type = "text/plain"
  tags         = local.tags
}

resource "aws_s3_object" "sample_nested_a" {
  bucket       = aws_s3_bucket.samples.id
  key          = "logs/2026/app.log"
  content      = "2026-06-11T00:00:00Z INFO a1s fixture log line\n"
  content_type = "text/plain"
  tags         = local.tags
}

resource "aws_s3_object" "sample_nested_b" {
  bucket       = aws_s3_bucket.samples.id
  key          = "logs/2026/error.log"
  content      = "2026-06-11T00:00:01Z ERROR a1s fixture error line\n"
  content_type = "text/plain"
  tags         = local.tags
}

# ---------------------------------------------------------------------------
# DynamoDB: an on-demand table with a PK+SK schema, a GSI, and seeded items
# ---------------------------------------------------------------------------
# PAY_PER_REQUEST (on-demand) bills only per request — ~$0 idle. The seeded
# items give the query-first viewer a partition to Query and items to Scan.

resource "aws_dynamodb_table" "fixture" {
  name         = "${local.name}-orders"
  billing_mode = "PAY_PER_REQUEST"
  hash_key     = "pk"
  range_key    = "sk"

  attribute {
    name = "pk"
    type = "S"
  }

  attribute {
    name = "sk"
    type = "S"
  }

  attribute {
    name = "gsi1pk"
    type = "S"
  }

  # A GSI so the query form's index dropdown has a non-base option.
  global_secondary_index {
    name            = "gsi1"
    hash_key        = "gsi1pk"
    projection_type = "ALL"
  }

  tags = local.tags
}

# Seeded items via aws_dynamodb_table_item (PutItem at apply, DeleteItem at
# destroy). Two items share a partition so Query(pk=...) returns >1 row.
resource "aws_dynamodb_table_item" "order_1" {
  table_name = aws_dynamodb_table.fixture.name
  hash_key   = aws_dynamodb_table.fixture.hash_key
  range_key  = aws_dynamodb_table.fixture.range_key

  item = jsonencode({
    pk     = { S = "customer#alice" }
    sk     = { S = "order#1001" }
    gsi1pk = { S = "status#open" }
    total  = { N = "42" }
    note   = { S = "first seeded order" }
  })
}

resource "aws_dynamodb_table_item" "order_2" {
  table_name = aws_dynamodb_table.fixture.name
  hash_key   = aws_dynamodb_table.fixture.hash_key
  range_key  = aws_dynamodb_table.fixture.range_key

  item = jsonencode({
    pk     = { S = "customer#alice" }
    sk     = { S = "order#1002" }
    gsi1pk = { S = "status#shipped" }
    total  = { N = "17" }
    note   = { S = "second seeded order" }
  })
}

resource "aws_dynamodb_table_item" "order_3" {
  table_name = aws_dynamodb_table.fixture.name
  hash_key   = aws_dynamodb_table.fixture.hash_key
  range_key  = aws_dynamodb_table.fixture.range_key

  item = jsonencode({
    pk     = { S = "customer#bob" }
    sk     = { S = "order#2001" }
    gsi1pk = { S = "status#open" }
    total  = { N = "99" }
    note   = { S = "different partition" }
  })
}

# ---------------------------------------------------------------------------
# Kinesis: a single-shard stream for the shard tailer
# ---------------------------------------------------------------------------
# 1 shard (~$0.36/mo while applied; $0 destroyed). Records CANNOT be
# terraform-seeded (PutRecord is a data-plane call) — scripts/seed-kinesis.sh
# tops it up. The tail reads from LATEST by default, so the seed runs just
# before the test (or pick TRIM_HORIZON in the tail form to read older
# records within the 24h retention window).

resource "aws_kinesis_stream" "fixture" {
  name             = "${local.name}-events"
  shard_count      = 1
  retention_period = var.kinesis_retention_hours

  stream_mode_details {
    stream_mode = "PROVISIONED"
  }

  tags = local.tags
}

# ---------------------------------------------------------------------------
# SQS: a standard queue + DLQ with a redrive policy
# ---------------------------------------------------------------------------
# Standard (not FIFO) keeps it simple and free at this volume. Messages CANNOT
# be terraform-seeded (SendMessage is data-plane) — scripts/seed-sqs.sh
# enqueues, and scripts/teardown-sqs.sh purges. The DLQ gives the redrive
# action a source/destination pair.

resource "aws_sqs_queue" "dlq" {
  name                      = "${local.name}-tasks-dlq"
  message_retention_seconds = 1209600 # 14 days (max), so the DLQ keeps redrive targets
  tags                      = local.tags
}

resource "aws_sqs_queue" "fixture" {
  name                       = "${local.name}-tasks"
  visibility_timeout_seconds = var.sqs_visibility_timeout_seconds
  # Long-poll-friendly; the poll form may still request a shorter wait.
  receive_wait_time_seconds = 0

  redrive_policy = jsonencode({
    deadLetterTargetArn = aws_sqs_queue.dlq.arn
    maxReceiveCount     = 3
  })

  tags = local.tags
}

# Let the DLQ accept redrive FROM the main queue (redrive-allow policy).
resource "aws_sqs_queue_redrive_allow_policy" "dlq" {
  queue_url = aws_sqs_queue.dlq.id

  redrive_allow_policy = jsonencode({
    redrivePermission = "byQueue"
    sourceQueueArns   = [aws_sqs_queue.fixture.arn]
  })
}

# ---------------------------------------------------------------------------
# Lambda: a tiny arm64 inline echo handler for the invoke feature
# ---------------------------------------------------------------------------
# The execution role is created BY terraform, so it must wear the
# a1s-ci-resource-boundary (the provisioner's iam:CreateRole carries the
# iam:PermissionsBoundary condition) — matching live-bombadil-fixtures /
# live-ssm-fixture conventions. arm64 is cheaper per GB-second; the function is
# near-zero cost (a few test invokes).

data "archive_file" "echo" {
  type        = "zip"
  source_file = "${path.module}/lambda-src/index.py"
  output_path = "${path.module}/.build/echo.zip"
}

data "aws_iam_policy_document" "lambda_assume" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["lambda.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "lambda_exec" {
  name               = "${local.name}-echo-exec"
  assume_role_policy = data.aws_iam_policy_document.lambda_assume.json
  # Every role the fixtures create wears the CI resource boundary.
  permissions_boundary = "arn:aws:iam::${var.fixture_account_id}:policy/a1s-ci-resource-boundary"
  tags                 = local.tags
}

# AWSLambdaBasicExecutionRole grants the CloudWatch Logs writes the runtime
# needs; the resource-boundary's LambdaExecutionLogs block caps it to the
# /aws/lambda/a1s-* log group.
resource "aws_iam_role_policy_attachment" "lambda_basic" {
  role       = aws_iam_role.lambda_exec.name
  policy_arn = "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole"
}

resource "aws_lambda_function" "echo" {
  function_name = "${local.name}-echo"
  role          = aws_iam_role.lambda_exec.arn
  runtime       = "python3.13"
  handler       = "index.handler"
  architectures = ["arm64"]

  filename         = data.archive_file.echo.output_path
  source_code_hash = data.archive_file.echo.output_base64sha256

  tags = local.tags
}

# Terraform-managed log group so destroy removes it (Lambda would otherwise
# auto-create an untracked /aws/lambda/<fn> group). 1-day retention.
resource "aws_cloudwatch_log_group" "echo" {
  name              = "/aws/lambda/${aws_lambda_function.echo.function_name}"
  retention_in_days = 1
  tags              = local.tags
}
