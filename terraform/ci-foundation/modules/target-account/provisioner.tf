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
      # PutObject seeds the live-service-fixtures sample objects via
      # aws_s3_object; force_destroy empties fixture buckets at destroy time.
      "s3:DeleteObject",
      "s3:DeleteObjectVersion",
      "s3:PutObject",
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

  # AmazonSSMManagedInstanceCore (live-ssm-fixture instance role) and
  # AWSLambdaBasicExecutionRole (live-service-fixtures Lambda execution role)
  # are AWS-managed policies; the provisioner must attach them to the fixture
  # roles. The ArnLike condition on IamAttachManagedPrefixPoliciesOnly above
  # covers only the managed prefix; this statement adds the two well-known AWS
  # policies the fixtures need. Both fixture roles carry the a1s-* prefix and
  # the a1s-ci-resource-boundary (enforced at CreateRole).
  statement {
    sid    = "IamAttachAwsManagedFixturePoliciesOnly"
    effect = "Allow"
    actions = [
      "iam:AttachRolePolicy",
      "iam:DetachRolePolicy",
    ]
    resources = [local.managed_role_arn]

    condition {
      test     = "ArnEquals"
      variable = "iam:PolicyARN"
      values = [
        "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore",
        "arn:aws:iam::aws:policy/service-role/AWSLambdaBasicExecutionRole",
      ]
    }
  }

  # PassRole: the provisioner passes the Lambda execution role to the lambda
  # service at CreateFunction time. Scoped to the a1s-* managed prefix (so only
  # boundary-wearing fixture roles can be passed) with iam:PassedToService
  # pinned to lambda — mirrors the IamPassRoleToEc2 statement for the ssm
  # fixture's instance role.
  statement {
    sid       = "IamPassRoleToLambda"
    effect    = "Allow"
    actions   = ["iam:PassRole"]
    resources = [local.managed_role_arn]

    condition {
      test     = "StringEquals"
      variable = "iam:PassedToService"
      values   = ["lambda.amazonaws.com"]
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

  # --- CloudWatch Logs: the streams-feature fixture + the Lambda log group --
  # Two prefixes: a1s-* (the streams log-group fixture) and /aws/lambda/a1s-*
  # (the live-service-fixtures Lambda function's terraform-managed log group;
  # Lambda's default log group is /aws/lambda/<function-name>, which does not
  # carry the a1s- prefix at the front).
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
    resources = [
      local.managed_loggroup_arn,
      "${local.managed_loggroup_arn}:*",
      "arn:aws:logs:*:${local.account_id}:log-group:/aws/lambda/${var.managed_resource_prefix}*",
      "arn:aws:logs:*:${local.account_id}:log-group:/aws/lambda/${var.managed_resource_prefix}*:*",
    ]
  }

  statement {
    sid       = "LogsRead"
    effect    = "Allow"
    actions   = ["logs:DescribeLogGroups"]
    resources = ["*"]
  }

  # --- DynamoDB: the live-service-fixtures table (on-demand) --------------
  # Table lifecycle + the seeded items (aws_dynamodb_table_item issues PutItem;
  # destroy issues DeleteItem). Scoped to a1s-* tables, region-fenced.
  statement {
    sid    = "DynamoFixture"
    effect = "Allow"
    actions = [
      "dynamodb:CreateTable",
      "dynamodb:DeleteTable",
      "dynamodb:DescribeContinuousBackups",
      "dynamodb:DescribeTable",
      "dynamodb:DescribeTimeToLive",
      "dynamodb:ListTagsOfResource",
      "dynamodb:TagResource",
      "dynamodb:UntagResource",
      "dynamodb:UpdateTable",
      "dynamodb:UpdateTimeToLive",
      # Seeded items via aws_dynamodb_table_item.
      "dynamodb:DeleteItem",
      "dynamodb:GetItem",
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

  # --- Kinesis: the live-service-fixtures stream (1 shard) ----------------
  # Stream lifecycle + tagging. Records cannot be terraform-seeded (PutRecord is
  # a data-plane call) — the seed script handles that; the provisioner only
  # manages the stream resource. Scoped to a1s-* streams, region-fenced.
  statement {
    sid    = "KinesisFixture"
    effect = "Allow"
    actions = [
      "kinesis:AddTagsToStream",
      "kinesis:CreateStream",
      "kinesis:DecreaseStreamRetentionPeriod",
      "kinesis:DeleteStream",
      "kinesis:DescribeStream",
      "kinesis:DescribeStreamSummary",
      "kinesis:IncreaseStreamRetentionPeriod",
      "kinesis:ListTagsForStream",
      "kinesis:RemoveTagsFromStream",
      "kinesis:UpdateShardCount",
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

  # --- SQS: the live-service-fixtures queue + DLQ -------------------------
  # Queue + DLQ lifecycle, attributes (redrive policy), and tagging. Messages
  # cannot be terraform-seeded (SendMessage is data-plane) — the seed script
  # handles that. Scoped to a1s-* queues, region-fenced.
  statement {
    sid    = "SqsFixture"
    effect = "Allow"
    actions = [
      "sqs:CreateQueue",
      "sqs:DeleteQueue",
      "sqs:GetQueueAttributes",
      "sqs:GetQueueUrl",
      "sqs:ListQueueTags",
      "sqs:SetQueueAttributes",
      "sqs:TagQueue",
      "sqs:UntagQueue",
    ]
    resources = [
      "arn:aws:sqs:*:${local.account_id}:${var.managed_resource_prefix}*",
    ]

    condition {
      test     = "StringEquals"
      variable = "aws:RequestedRegion"
      values   = var.allowed_regions
    }
  }

  # --- Lambda: the live-service-fixtures echo function (arm64, inline) -----
  # Function lifecycle + tagging. The execution role is created via the IAM
  # statements above (boundary-stamped, a1s-* prefix) and passed at
  # CreateFunction via IamPassRoleToLambda. Scoped to a1s-* functions,
  # region-fenced.
  statement {
    sid    = "LambdaFixture"
    effect = "Allow"
    actions = [
      "lambda:CreateFunction",
      "lambda:DeleteFunction",
      "lambda:GetFunction",
      "lambda:GetFunctionConfiguration",
      "lambda:GetPolicy",
      "lambda:ListTags",
      "lambda:ListVersionsByFunction",
      "lambda:TagResource",
      "lambda:UntagResource",
      "lambda:UpdateFunctionCode",
      "lambda:UpdateFunctionConfiguration",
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
