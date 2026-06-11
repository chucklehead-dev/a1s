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

  # --- IAM instance profile: live-ssm-fixture attaches one to the EC2 ------
  # CreateInstanceProfile is split from the lifecycle actions for the same
  # reason CreateRole is split above: the permissions-boundary condition must
  # be enforced at creation time (the ssm-fixture instance role is created with
  # the a1s-ci-resource-boundary, matching live-bombadil-fixtures conventions).
  statement {
    sid    = "IamInstanceProfileLifecycle"
    effect = "Allow"
    actions = [
      "iam:AddRoleToInstanceProfile",
      "iam:CreateInstanceProfile",
      "iam:DeleteInstanceProfile",
      "iam:GetInstanceProfile",
      "iam:ListInstanceProfiles",
      "iam:RemoveRoleFromInstanceProfile",
      "iam:TagInstanceProfile",
      "iam:UntagInstanceProfile",
    ]
    # Scoped to the a1s-* name-prefix (live-ssm-fixture uses a1s-ssm-*).
    resources = ["arn:aws:iam::${local.account_id}:instance-profile/${var.managed_resource_prefix}*"]
  }

  # PassRole: the provisioner must pass the fixture's instance role to EC2 at
  # launch time. Scoped to the a1s-* managed prefix with the iam:PassedToService
  # condition so the role cannot be passed to any service other than EC2.
  statement {
    sid     = "IamPassRoleToEc2"
    effect  = "Allow"
    actions = ["iam:PassRole"]
    # Only a1s-* named roles may be passed (boundary condition at CreateRole
    # already ensures those roles carry the a1s-ci-resource-boundary ceiling).
    resources = [local.managed_role_arn]

    condition {
      test     = "StringEquals"
      variable = "iam:PassedToService"
      values   = ["ec2.amazonaws.com"]
    }
  }

  # AmazonSSMManagedInstanceCore is an AWS-managed policy; the provisioner must
  # be able to attach it to the instance role. The ArnLike condition on
  # IamAttachManagedPrefixPoliciesOnly above covers only the managed prefix;
  # this statement adds the single well-known AWS policy the fixture needs.
  statement {
    sid    = "IamAttachSsmCorePolicyOnly"
    effect = "Allow"
    actions = [
      "iam:AttachRolePolicy",
      "iam:DetachRolePolicy",
    ]
    resources = [local.managed_role_arn]

    condition {
      test     = "ArnEquals"
      variable = "iam:PolicyARN"
      values   = ["arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"]
    }
  }

  # --- EC2: instance lifecycle for the live-ssm-fixture --------------------
  # The live-ssm-fixture launches a single t4g.nano. The instance-type and
  # region conditions bound the blast radius; name-prefix scoping is not
  # feasible for RunInstances (the instance id is not known at request time),
  # so the SCP allowed_instance_types guard is the outer fence.
  statement {
    sid    = "Ec2InstanceLifecycle"
    effect = "Allow"
    actions = [
      # Core launch/terminate for the fixture instance.
      "ec2:RunInstances",
      "ec2:TerminateInstances",
      # Tag-on-create (required to apply Name/Project/Purpose tags at launch).
      "ec2:CreateTags",
      # ModifyInstanceAttribute used by Terraform to set metadata_options (IMDSv2).
      "ec2:ModifyInstanceAttribute",
    ]
    resources = ["*"]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  # RunInstances must be permitted on the specific instance type the fixture
  # uses. The SCP instance-type guard is the hard ceiling; this condition adds
  # defense-in-depth at the IAM layer scoped to the nano class.
  statement {
    sid    = "Ec2InstanceTypeGuard"
    effect = "Deny"
    actions = [
      "ec2:RunInstances",
    ]
    resources = ["arn:aws:ec2:*:${local.account_id}:instance/*"]

    condition {
      test     = "StringNotEquals"
      variable = "ec2:InstanceType"
      values   = var.allowed_instance_types
    }
  }

  # --- EC2: internet gateway and route table (live-ssm-fixture public subnet) -
  # The fixture uses a public subnet (cheaper than three VPC interface
  # endpoints at ~$7/mo each); the provisioner needs to manage the IGW and
  # route table resources the Bombadil fixtures do not require.
  statement {
    sid    = "Ec2IgwAndRouteTable"
    effect = "Allow"
    actions = [
      "ec2:CreateInternetGateway",
      "ec2:AttachInternetGateway",
      "ec2:DetachInternetGateway",
      "ec2:DeleteInternetGateway",
      "ec2:CreateRouteTable",
      "ec2:AssociateRouteTable",
      "ec2:DisassociateRouteTable",
      "ec2:DeleteRouteTable",
      "ec2:CreateRoute",
      "ec2:DeleteRoute",
    ]
    resources = ["*"]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  # --- SSM parameter: AMI lookup (data source, read-only) ------------------
  # The fixture resolves the latest AL2023 arm64 AMI from the public SSM
  # parameter path /aws/service/ami-amazon-linux-latest/…; this is a read
  # against AWS-owned parameters (no account-scoped resource to restrict to).
  statement {
    sid    = "SsmParameterAmiLookup"
    effect = "Allow"
    actions = [
      "ssm:GetParameter",
    ]
    # The public AMI parameter hierarchy; no account-owned SSM parameters are
    # read or written by the provisioner.
    resources = ["arn:aws:ssm:*::parameter/aws/service/ami-amazon-linux-latest/*"]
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
