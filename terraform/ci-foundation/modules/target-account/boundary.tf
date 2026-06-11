# Two permissions boundaries:
#
#   1. provisioner-boundary — attached to the provisioner role itself. The
#      ceiling on what terraform applies can ever do in this account, even if
#      the provisioner's identity policy is later widened by mistake.
#
#   2. resource-boundary — the boundary the provisioner MUST stamp onto every
#      role it creates (iam:PermissionsBoundary condition on iam:CreateRole).
#      This closes the classic escalation: create a role + self-authored
#      policy with wider permissions, then assume it. Any terraform-created
#      role is capped to the read-only test-service ceiling below.
#
# Honest limit: boundaries cap identity permissions; they do not express
# "only resources in terraform state". Name-prefix scoping + these
# boundaries + the OU SCPs are the practical approximation. See
# docs/recommendations/live-ci-accounts.md.

data "aws_caller_identity" "current" {}

locals {
  account_id = data.aws_caller_identity.current.account_id
  tags = {
    Project   = "a1s"
    Purpose   = "ci-foundation"
    ManagedBy = "terraform"
  }

  managed_role_arn     = "arn:aws:iam::${local.account_id}:role/${var.managed_resource_prefix}*"
  managed_policy_arn   = "arn:aws:iam::${local.account_id}:policy/${var.managed_resource_prefix}*"
  managed_bucket_arn   = "arn:aws:s3:::${var.managed_resource_prefix}*"
  managed_loggroup_arn = "arn:aws:logs:*:${local.account_id}:log-group:${var.managed_resource_prefix}*"
  ci_role_arn          = "arn:aws:iam::${local.account_id}:role/${var.name_prefix}-*"
  ci_policy_arn        = "arn:aws:iam::${local.account_id}:policy/${var.name_prefix}-*"
}

data "aws_iam_policy_document" "provisioner_boundary" {
  # Service-level ceiling for terraform applies: IAM scoped to the managed
  # prefix, fixture services, and reads. No sts:AssumeRole — the provisioner
  # is a chain terminus.
  statement {
    sid     = "IamManagedPrefixOnly"
    effect  = "Allow"
    actions = ["iam:*"]
    resources = [
      local.managed_role_arn,
      local.managed_policy_arn,
    ]
  }

  statement {
    sid    = "IamRead"
    effect = "Allow"
    actions = [
      "iam:Get*",
      "iam:List*",
    ]
    resources = ["*"]
  }

  statement {
    sid       = "FixtureServices"
    effect    = "Allow"
    actions   = ["ec2:*", "logs:*"]
    resources = ["*"]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  # The SSM session fixture's instance role wears this boundary too: the SSM
  # agent registers and runs sessions with ssm/ssmmessages/ec2messages calls,
  # and a boundary is an UPPER BOUND — without these the agent gets
  # AccessDenied on UpdateInstanceInformation and never registers, regardless
  # of AmazonSSMManagedInstanceCore. The SCP service allowlist remains the
  # cost/safety fence; service-level granularity here matches FixtureServices.
  statement {
    sid       = "SsmAgentAndSessions"
    effect    = "Allow"
    actions   = ["ssm:*", "ssmmessages:*", "ec2messages:*"]
    resources = ["*"]
  }

  statement {
    sid       = "FixtureBuckets"
    effect    = "Allow"
    actions   = ["s3:*"]
    resources = [local.managed_bucket_arn, "${local.managed_bucket_arn}/*"]
  }

  statement {
    sid       = "BucketList"
    effect    = "Allow"
    actions   = ["s3:ListAllMyBuckets"]
    resources = ["*"]
  }

  # Even inside the ceiling, never the CI foundation roles/policies.
  statement {
    sid       = "DenyCiFoundation"
    effect    = "Deny"
    actions   = ["iam:*"]
    resources = [local.ci_role_arn, local.ci_policy_arn]
  }
}

resource "aws_iam_policy" "provisioner_boundary" {
  name        = "${var.name_prefix}-provisioner-boundary"
  description = "Ceiling for the CI provisioner role; protected from modification by SCP."
  policy      = data.aws_iam_policy_document.provisioner_boundary.json
  tags        = local.tags
}

data "aws_iam_policy_document" "resource_boundary" {
  # Ceiling for roles created BY terraform (e.g. a1s-bombadil-readonly).
  # Today's fixtures only create read-only browse roles, so this boundary is
  # read-shaped. Widen deliberately if a future fixture needs a write role.
  statement {
    sid    = "FixtureRoleReads"
    effect = "Allow"
    actions = [
      "account:ListRegions",
      "cloudcontrolapi:GetResource",
      "cloudcontrolapi:ListResources",
      "cloudformation:DescribeType",
      "cloudformation:ListTypes",
      "cloudtrail:LookupEvents",
      "ec2:Describe*",
      "iam:Get*",
      "iam:List*",
      "logs:Describe*",
      "logs:FilterLogEvents",
      "logs:GetLogEvents",
      "s3:GetBucket*",
      "s3:GetLifecycleConfiguration",
      "s3:GetEncryptionConfiguration",
      "s3:ListAllMyBuckets",
      "s3:ListBucket",
    ]
    resources = ["*"]
  }

  # The SSM session fixture's INSTANCE role wears this boundary, and the SSM
  # agent registers/runs sessions through ssm + the ssmmessages/ec2messages
  # channels. A boundary is an upper bound: without these the agent gets
  # AccessDenied on registration and the instance never becomes a managed
  # node, regardless of AmazonSSMManagedInstanceCore. The SCP allowlist and
  # the role's identity policy remain the effective fences.
  statement {
    sid       = "SsmAgentChannels"
    effect    = "Allow"
    actions   = ["ssm:*", "ssmmessages:*", "ec2messages:*"]
    resources = ["*"]
  }
}

resource "aws_iam_policy" "resource_boundary" {
  name        = "${var.name_prefix}-resource-boundary"
  description = "Mandatory boundary for roles created by the CI provisioner; protected from modification by SCP."
  policy      = data.aws_iam_policy_document.resource_boundary.json
  tags        = local.tags
}
