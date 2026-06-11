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
