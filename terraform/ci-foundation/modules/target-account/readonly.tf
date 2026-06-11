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
