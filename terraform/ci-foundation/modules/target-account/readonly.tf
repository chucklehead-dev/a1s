# Readonly role: the live read-only browse lane. ViewOnlyAccess (the
# job-function policy: List*/Describe*, no data reads) plus the specific
# Get/List/Describe actions the live Bombadil spec exercises:
#
#   - CloudControl ListResources/GetResource and CloudFormation DescribeType /
#     ListTypes (list, detail, and column-picker schema flows)
#   - the per-service reads CloudControl invokes downstream as this caller
#   - account:ListRegions (region-scope creation flow)
#   - cloudtrail:LookupEvents + logs:FilterLogEvents / GetLogEvents for the
#     in-flight event-streams feature (CloudTrail event history is the
#     always-on 90-day store; no trail required)
#   - the service-wave READ-ONLY lane (ServiceWaveReads below): CloudWatch
#     metrics (GetMetricData/ListMetrics), DynamoDB Query/Scan reads, Kinesis
#     ListShards/GetRecords tail, S3 GetObject browse, SQS ReceiveMessage peek,
#     Lambda GetFunction/ListFunctions. These bypass CloudControl, so each read
#     is granted explicitly; no mutation (InvokeFunction, PutItem, PutObject,
#     PutRecord, DeleteMessage) is reachable from this role.

data "aws_iam_policy_document" "readonly_trust" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "AWS"
      identifiers = [var.test_lane_role_arn]
    }
  }
}

data "aws_iam_policy_document" "readonly_extras" {
  statement {
    sid    = "BrowseAndStreamsReads"
    effect = "Allow"
    actions = [
      "account:ListRegions",
      "cloudcontrolapi:GetResource",
      "cloudcontrolapi:ListResources",
      "cloudformation:DescribeType",
      "cloudformation:ListTypes",
      "cloudtrail:LookupEvents",
      "dynamodb:DescribeTable",
      "dynamodb:DescribeTimeToLive",
      "dynamodb:ListTagsOfResource",
      "iam:Get*",
      "iam:List*",
      "kms:DescribeKey",
      "kms:ListResourceTags",
      "logs:FilterLogEvents",
      "logs:GetLogEvents",
      "s3:GetBucket*",
      "s3:GetEncryptionConfiguration",
      "s3:GetLifecycleConfiguration",
      "sns:GetTopicAttributes",
      "sns:ListTagsForResource",
      "sqs:GetQueueAttributes",
      "sqs:ListQueueTags",
    ]
    resources = ["*"]
  }

  # The service-wave read-only lane: the per-service browse surfaces (S3 object
  # browser, DynamoDB query/scan reads, SQS peek, Kinesis tail) reach AWS
  # directly, not through CloudControl, so each read action must be granted
  # here. ViewOnlyAccess already covers List*/Describe* shapes but NOT the data
  # reads (GetObject, Query, ReceiveMessage, GetRecords) the panes need.
  statement {
    sid    = "ServiceWaveReads"
    effect = "Allow"
    actions = [
      # CloudWatch metrics pane (M): the sparkline grid is GetMetricData over a
      # ListMetrics-discovered namespace; GetMetricStatistics backs the legacy
      # single-metric path. CloudControl never proxies these.
      "cloudwatch:GetMetricData",
      "cloudwatch:GetMetricStatistics",
      "cloudwatch:ListMetrics",
      # DynamoDB query-first viewer: Query and the explicit (cost-warned) Scan
      # fallback are reads; DescribeTable is above for the key-schema resolve.
      "dynamodb:GetItem",
      "dynamodb:Query",
      "dynamodb:Scan",
      # Kinesis shard tailer: list shards, acquire an iterator, poll records.
      # Read-only — no PutRecord, no consumer registration (poll-only by design).
      "kinesis:DescribeStream",
      "kinesis:DescribeStreamSummary",
      "kinesis:GetRecords",
      "kinesis:GetShardIterator",
      "kinesis:ListShards",
      "kinesis:ListStreams",
      # Lambda read: the function browse/detail panes. InvokeFunction is a
      # MUTATION and lives on poweruser only, never here.
      "lambda:GetFunction",
      "lambda:GetFunctionConfiguration",
      "lambda:ListFunctions",
      # S3 object browser read path: ListObjectsV2 (ListBucket), HeadObject +
      # GetObject (range reads for the object viewer). ListBucket is also needed
      # for prefix-delimited listing; GetObject covers the viewer + presign GET.
      "s3:GetObject",
      "s3:GetObjectAttributes",
      "s3:ListBucket",
      # SQS PEEK: ReceiveMessage is the read path (it starts a visibility
      # timeout but never deletes — see the live-testing doc's peek caveat).
      # DeleteMessage/SendMessage are mutations and live on poweruser only.
      "sqs:ReceiveMessage",
    ]
    resources = ["*"]
  }

  statement {
    sid    = "SsmDescribeForSessionModal"
    effect = "Allow"
    actions = [
      # The session modal fires ssm:DescribeInstanceInformation on '!' to show
      # whether the selected instance is SSM-managed before the user confirms.
      # Readonly may not start sessions (readOnlyGate blocks the '!' hotkey at
      # dispatch), but the probe read still reaches the IAM layer when the
      # modal is opened speculatively; granting this single read lets readonly
      # browsing of the session modal degrade cleanly (shows managed state,
      # then blocks at the confirm step) rather than returning an access-denied
      # error that looks like an instance connectivity problem.
      "ssm:DescribeInstanceInformation",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_role" "readonly" {
  name               = "${var.name_prefix}-readonly"
  description        = "Test-lane read-only browse role for live Bombadil runs."
  assume_role_policy = data.aws_iam_policy_document.readonly_trust.json
  # Chained from lane B's session — 1h STS hard cap applies regardless.
  max_session_duration = 3600
  tags                 = local.tags
}

resource "aws_iam_role_policy_attachment" "readonly_viewonly" {
  role       = aws_iam_role.readonly.name
  policy_arn = "arn:aws:iam::aws:policy/job-function/ViewOnlyAccess"
}

resource "aws_iam_role_policy" "readonly_extras" {
  name   = "${var.name_prefix}-readonly-extras"
  role   = aws_iam_role.readonly.id
  policy = data.aws_iam_policy_document.readonly_extras.json
}
