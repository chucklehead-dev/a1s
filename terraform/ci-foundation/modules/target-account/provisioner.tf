# Provisioner role: assumed only by the central terraform lane (A). Its
# action set is derived from what terraform/live-bombadil-fixtures actually
# provisions per account — an IAM role + customer-managed policy and
# attachment, an S3 bucket + public-access block, and a VPC/subnet/security
# group — plus the log-group fixture recommended for the streams feature.

data "aws_iam_policy_document" "provisioner_trust" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "AWS"
      identifiers = [var.terraform_lane_role_arn]
    }
  }
}

data "aws_iam_policy_document" "provisioner" {
  # --- IAM: fixture roles, name-prefix scoped ---------------------------
  # CreateRole is split out so the mandatory resource boundary can be
  # enforced; the fixtures module must set permissions_boundary (see the
  # recommendations doc for the one-line patch).
  statement {
    sid       = "IamCreateRoleWithBoundary"
    effect    = "Allow"
    actions   = ["iam:CreateRole"]
    resources = [local.managed_role_arn]

    condition {
      test     = "StringEquals"
      variable = "iam:PermissionsBoundary"
      values   = [aws_iam_policy.resource_boundary.arn]
    }
  }

  statement {
    sid    = "IamRoleLifecycle"
    effect = "Allow"
    actions = [
      "iam:DeleteRole",
      "iam:GetRole",
      "iam:ListAttachedRolePolicies",
      "iam:ListInstanceProfilesForRole",
      "iam:ListRolePolicies",
      "iam:ListRoleTags",
      "iam:TagRole",
      "iam:UntagRole",
      "iam:UpdateAssumeRolePolicy",
      "iam:UpdateRoleDescription",
    ]
    resources = [local.managed_role_arn]
  }

  # Attach/detach only policies under the managed prefix — terraform cannot
  # attach AdministratorAccess or any other AWS managed policy.
  statement {
    sid       = "IamAttachManagedPrefixPoliciesOnly"
    effect    = "Allow"
    actions   = ["iam:AttachRolePolicy", "iam:DetachRolePolicy"]
    resources = [local.managed_role_arn]

    condition {
      test     = "ArnLike"
      variable = "iam:PolicyARN"
      values   = [local.managed_policy_arn]
    }
  }

  statement {
    sid    = "IamPolicyLifecycle"
    effect = "Allow"
    actions = [
      "iam:CreatePolicy",
      "iam:CreatePolicyVersion",
      "iam:DeletePolicy",
      "iam:DeletePolicyVersion",
      "iam:GetPolicy",
      "iam:GetPolicyVersion",
      "iam:ListPolicyTags",
      "iam:ListPolicyVersions",
      "iam:TagPolicy",
      "iam:UntagPolicy",
    ]
    resources = [local.managed_policy_arn]
  }

  # Boundaries are set once at CreateRole and never moved or removed.
  statement {
    sid    = "DenyBoundaryTampering"
    effect = "Deny"
    actions = [
      "iam:DeleteRolePermissionsBoundary",
      "iam:PutRolePermissionsBoundary",
    ]
    resources = ["*"]
  }

  # Defense in depth under the SCP guard: never the CI foundation itself.
  statement {
    sid       = "DenyCiFoundationRoles"
    effect    = "Deny"
    actions   = ["iam:*"]
    resources = [local.ci_role_arn, local.ci_policy_arn]
  }

  # --- S3: fixture buckets, name-prefix scoped ---------------------------
  statement {
    sid    = "S3FixtureBuckets"
    effect = "Allow"
    actions = [
      "s3:CreateBucket",
      "s3:DeleteBucket",
      "s3:Get*",
      "s3:ListBucket",
      "s3:ListBucketVersions",
      "s3:PutBucketPublicAccessBlock",
      "s3:PutBucketTagging",
      # force_destroy on fixture buckets empties them at destroy time.
      "s3:DeleteObject",
      "s3:DeleteObjectVersion",
    ]
    resources = [local.managed_bucket_arn, "${local.managed_bucket_arn}/*"]
  }

  statement {
    sid       = "S3List"
    effect    = "Allow"
    actions   = ["s3:ListAllMyBuckets"]
    resources = ["*"]
  }

  # --- EC2: network primitives only (no instances) -----------------------
  # EC2 network create calls support little resource-level scoping before
  # the resource exists; region condition + the SCP service/instance guards
  # are the practical containment.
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

  # --- CloudWatch Logs: the recommended streams-feature fixture ----------
  statement {
    sid    = "LogsFixture"
    effect = "Allow"
    actions = [
      "logs:CreateLogGroup",
      "logs:CreateLogStream",
      "logs:DeleteLogGroup",
      "logs:ListTagsForResource",
      "logs:PutLogEvents",
      "logs:PutRetentionPolicy",
      "logs:TagResource",
      "logs:UntagResource",
    ]
    resources = [local.managed_loggroup_arn, "${local.managed_loggroup_arn}:*"]
  }

  statement {
    sid       = "LogsRead"
    effect    = "Allow"
    actions   = ["logs:DescribeLogGroups"]
    resources = ["*"]
  }
}

resource "aws_iam_role" "provisioner" {
  name                 = "${var.name_prefix}-provisioner"
  description          = "Terraform-lane provisioner: manages only ${var.managed_resource_prefix}* fixture resources."
  assume_role_policy   = data.aws_iam_policy_document.provisioner_trust.json
  permissions_boundary = aws_iam_policy.provisioner_boundary.arn
  # Chained from lane A's session, so STS hard-caps the session at 1h anyway.
  max_session_duration = 3600
  tags                 = local.tags
}

resource "aws_iam_role_policy" "provisioner" {
  name   = "${var.name_prefix}-provisioner"
  role   = aws_iam_role.provisioner.id
  policy = data.aws_iam_policy_document.provisioner.json
}
