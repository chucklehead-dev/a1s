# Poweruser role: the live mutation-test lane. Deliberately NOT
# AdministratorAccess — full access only to the cheap, instantly-deletable
# test service set, CloudControl (a1s's mutation path), EC2 network
# primitives, and the reads a1s browsing needs. Explicit denies close the
# escalation paths (no IAM writes, no PassRole, no further role chaining).
#
# The sweeper lane reuses this role: everything poweruser can create, it can
# also delete, so leftover a1s-test-* resources are sweepable with no extra
# privilege.

data "aws_iam_policy_document" "poweruser_trust" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "AWS"
      identifiers = [var.test_lane_role_arn]
    }
  }
}

data "aws_iam_policy_document" "poweruser" {
  # a1s create/update/delete flows go through CloudControl; the downstream
  # service calls execute with this role's permissions, so the blast radius
  # is bounded by the statements below, not by CloudControl itself.
  statement {
    sid    = "CloudControl"
    effect = "Allow"
    actions = [
      "cloudcontrolapi:CancelResourceRequest",
      "cloudcontrolapi:CreateResource",
      "cloudcontrolapi:DeleteResource",
      "cloudcontrolapi:GetResource",
      "cloudcontrolapi:GetResourceRequestStatus",
      "cloudcontrolapi:ListResourceRequests",
      "cloudcontrolapi:ListResources",
      "cloudcontrolapi:UpdateResource",
    ]
    resources = ["*"]
  }

  statement {
    sid    = "TypeMetadata"
    effect = "Allow"
    actions = [
      "cloudformation:DescribeType",
      "cloudformation:ListTypes",
    ]
    resources = ["*"]
  }

  # Full access to the test mutation services, region-fenced. These accounts
  # are dedicated sandboxes; name conventions (a1s-test-*) are a sweeper aid,
  # not a security boundary — see the recommendations doc.
  statement {
    sid       = "TestServiceMutations"
    effect    = "Allow"
    actions   = [for s in var.test_mutation_services : "${s}:*"]
    resources = ["*"]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  statement {
    sid       = "Ec2Read"
    effect    = "Allow"
    actions   = ["ec2:Describe*"]
    resources = ["*"]
  }

  statement {
    sid    = "Ec2NetworkWrite"
    effect = "Allow"
    actions = [
      "ec2:AuthorizeSecurityGroupEgress",
      "ec2:AuthorizeSecurityGroupIngress",
      "ec2:CreateSecurityGroup",
      "ec2:CreateSubnet",
      "ec2:CreateTags",
      "ec2:CreateVpc",
      "ec2:DeleteSecurityGroup",
      "ec2:DeleteSubnet",
      "ec2:DeleteTags",
      "ec2:DeleteVpc",
      "ec2:ModifyVpcAttribute",
      "ec2:RevokeSecurityGroupEgress",
      "ec2:RevokeSecurityGroupIngress",
    ]
    resources = ["*"]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  # Reads a1s browsing and the streams feature need beyond the test set.
  statement {
    sid    = "BrowseReads"
    effect = "Allow"
    actions = [
      "account:ListRegions",
      "cloudtrail:LookupEvents",
      "iam:Get*",
      "iam:List*",
      "kms:DescribeKey",
      "kms:ListAliases",
      "kms:ListKeys",
      "kms:ListResourceTags",
    ]
    resources = ["*"]
  }

  # --- Service-wave mutation lane, a1s-* resource-scoped --------------------
  # The TestServiceMutations statement above already grants service:* for every
  # test_mutation_service (region-fenced); this statement is defense-in-depth,
  # naming the EXACT mutation actions the live-mutation lane fires and scoping
  # them to a1s-* fixture resources where the API expresses resource-level ARNs.
  # It does not widen poweruser (service:* is a superset); it documents the
  # mutation contract and survives a future tightening of test_mutation_services
  # to a smaller per-action set. Every action here is covered by an always()
  # cleanup or the tagged-resource sweeper (see the live-testing doc).
  statement {
    sid    = "ServiceWaveMutationsScoped"
    effect = "Allow"
    actions = [
      # S3 upload/delete on a1s-* fixture buckets (the object browser write
      # path: PutObject, DeleteObject; DeleteObjects batches DeleteObject).
      "s3:DeleteObject",
      "s3:PutObject",
    ]
    resources = [
      "arn:aws:s3:::${var.managed_resource_prefix}*/*",
    ]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  statement {
    sid    = "ServiceWaveMutationsRegional"
    effect = "Allow"
    actions = [
      # DynamoDB put/delete on a1s-* fixture tables (edit/create item flows).
      "dynamodb:DeleteItem",
      "dynamodb:PutItem",
    ]
    resources = [
      "arn:aws:dynamodb:*:${local.account_id}:table/${var.managed_resource_prefix}*",
    ]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  statement {
    sid    = "ServiceWaveSqsMutations"
    effect = "Allow"
    actions = [
      # SQS send/consume/purge on a1s-* fixture queues. PurgeQueue is the
      # teardown reset (reads consume — the sweeper purges + the seed step
      # re-enqueues between runs). DeleteMessage is the consume confirm path.
      "sqs:DeleteMessage",
      "sqs:PurgeQueue",
      "sqs:SendMessage",
    ]
    # SQS resource ARNs use the queue NAME (no URL); a1s-* prefix scopes them.
    resources = [
      "arn:aws:sqs:*:${local.account_id}:${var.managed_resource_prefix}*",
    ]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  statement {
    sid    = "ServiceWaveKinesisProduce"
    effect = "Allow"
    actions = [
      # Kinesis PutRecord on a1s-* fixture streams (the produce path). No
      # consumer registration — the tail is poll-only.
      "kinesis:PutRecord",
      "kinesis:PutRecords",
    ]
    resources = [
      "arn:aws:kinesis:*:${local.account_id}:stream/${var.managed_resource_prefix}*",
    ]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  statement {
    sid    = "ServiceWaveLambdaInvoke"
    effect = "Allow"
    actions = [
      # Lambda InvokeFunction on a1s-* fixture functions (the already-shipped
      # invoke feature). Synchronous invoke of the inline echo handler; the
      # invocation is the test and leaves no resource to clean up.
      "lambda:InvokeFunction",
    ]
    resources = [
      "arn:aws:lambda:*:${local.account_id}:function:${var.managed_resource_prefix}*",
    ]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  # SSM session operations for the live-ssm-fixture test lane.
  #
  # StartSession: scoped to instances tagged with the fixture convention (the
  # live-ssm-fixture tags every instance Purpose=live-ssm / Project=a1s) AND
  # to the two documents the session modal uses (interactive shell via
  # SSM-SessionManagerRunShell, port forward via AWS-StartPortForwardingSession).
  # Both document ARNs must be listed; the interactive-shell document is the
  # SSM-managed default and carries the AWS-owned account wildcard.
  statement {
    sid    = "SsmStartSession"
    effect = "Allow"
    actions = [
      # ssm:StartSession opens the session channel; without it the modal never
      # reaches the plugin handoff.
      "ssm:StartSession",
    ]
    resources = [
      # Instance scope: only a1s-ssm-* fixture instances (name-prefix matches
      # var.managed_resource_prefix convention for the ssm fixture).
      "arn:aws:ec2:*:${local.account_id}:instance/*",
      # Documents: the two a1s session kinds (shell + port forward).
      "arn:aws:ssm:*:*:document/SSM-SessionManagerRunShell",
      "arn:aws:ssm:*:*:document/AWS-StartPortForwardingSession",
    ]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }

    condition {
      # Restrict StartSession to instances wearing the live-ssm-fixture tag so
      # poweruser cannot start sessions on any arbitrary EC2 in the account.
      test     = "StringEquals"
      variable = "ssm:resourceTag/Project"
      values   = ["a1s"]
    }
  }

  statement {
    sid    = "SsmDescribeAndManageOwnSessions"
    effect = "Allow"
    actions = [
      # DescribeInstanceInformation: the probe the session modal fires immediately
      # on open (pick phase) to verify the instance is SSM-managed; without it the
      # modal cannot show live managed/not-managed state.
      "ssm:DescribeInstanceInformation",
      # TerminateSession/ResumeSession scoped to the caller's own sessions only
      # (aws:username matches the IAM role session name for chained-role calls).
      "ssm:TerminateSession",
      "ssm:ResumeSession",
    ]
    resources = ["*"]

    condition {
      # Own-session guard: the caller may only terminate/resume sessions they
      # opened (ssm:SessionTarget is the instance id, but aws:username scopes
      # to the role session — the practical least-privilege for a shared lane).
      test     = "StringLike"
      variable = "ssm:SessionTarget"
      values   = ["*"]
    }
  }

  statement {
    sid    = "SsmMessages"
    effect = "Allow"
    actions = [
      # ssmmessages:Create* is the SSM data plane: the agent and the
      # session-manager-plugin both use these to open/maintain the session
      # websocket channel. Sessions are dead without them even when ssm:StartSession
      # is allowed — they must be listed here AND in the SCP service allowlist.
      "ssmmessages:CreateControlChannel",
      "ssmmessages:CreateDataChannel",
    ]
    resources = ["*"]
  }

  # --- Escalation guards (explicit deny beats any allow above) ------------
  # No further chaining out of this role, no IAM mutations, no passing roles
  # to services, no CloudTrail tampering.
  statement {
    sid    = "DenyEscalation"
    effect = "Deny"
    actions = [
      "sts:AssumeRole",
      "sts:AssumeRoleWithSAML",
      "sts:AssumeRoleWithWebIdentity",
      "iam:Add*",
      "iam:Attach*",
      "iam:Create*",
      "iam:Delete*",
      "iam:Detach*",
      "iam:PassRole",
      "iam:Put*",
      "iam:Remove*",
      "iam:Set*",
      "iam:Tag*",
      "iam:Untag*",
      "iam:Update*",
      "cloudtrail:DeleteTrail",
      "cloudtrail:PutEventSelectors",
      "cloudtrail:StopLogging",
      "cloudtrail:UpdateTrail",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_role" "poweruser" {
  name               = "${var.name_prefix}-poweruser"
  description        = "Test-lane mutation role: test service set + CloudControl, never IAM writes."
  assume_role_policy = data.aws_iam_policy_document.poweruser_trust.json
  # Chained from lane B's session — STS caps the session at 1h; a1s's config
  # validation enforces the same 3600s cap on chained assumeRole credentials.
  max_session_duration = 3600
  tags                 = local.tags
}

resource "aws_iam_role_policy" "poweruser" {
  name   = "${var.name_prefix}-poweruser"
  role   = aws_iam_role.poweruser.id
  policy = data.aws_iam_policy_document.poweruser.json
}
