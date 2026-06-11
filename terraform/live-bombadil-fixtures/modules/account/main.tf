resource "random_id" "suffix" {
  byte_length = 4
}

locals {
  name        = "${var.name_prefix}-${var.account_index}"
  bucket_name = lower("${var.name_prefix}-${var.account_id}-${var.region}-${random_id.suffix.hex}")
  tags = {
    Project   = "a1s"
    Purpose   = "live-bombadil"
    ManagedBy = "terraform"
  }
}

data "aws_iam_policy_document" "assume_fixture" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "AWS"
      identifiers = var.ci_principal_arns
    }
  }
}

resource "aws_iam_role" "fixture" {
  name               = var.fixture_role_name
  assume_role_policy = data.aws_iam_policy_document.assume_fixture.json
  # The provisioner's iam:CreateRole carries an iam:PermissionsBoundary
  # condition: every role the fixtures create must wear the CI boundary.
  permissions_boundary = "arn:aws:iam::${var.account_id}:policy/a1s-ci-resource-boundary"
  tags                 = local.tags
}

data "aws_iam_policy_document" "readonly" {
  statement {
    sid    = "CloudControlRead"
    effect = "Allow"
    actions = [
      "cloudcontrolapi:GetResource",
      "cloudcontrolapi:ListResources",
      "cloudformation:DescribeType",
      "cloudformation:ListTypes",
    ]
    resources = ["*"]
  }

  statement {
    sid    = "FixtureServiceRead"
    effect = "Allow"
    actions = [
      "ec2:Describe*",
      "iam:Get*",
      "iam:List*",
      "s3:GetBucket*",
      "s3:GetLifecycleConfiguration",
      "s3:GetTagging",
      "s3:ListAllMyBuckets",
      "s3:ListBucket",
      "sts:GetCallerIdentity",
    ]
    resources = ["*"]
  }
}

resource "aws_iam_policy" "readonly" {
  name   = "${local.name}-readonly"
  policy = data.aws_iam_policy_document.readonly.json
  tags   = local.tags
}

resource "aws_iam_role_policy_attachment" "readonly" {
  role       = aws_iam_role.fixture.name
  policy_arn = aws_iam_policy.readonly.arn
}

resource "aws_s3_bucket" "fixture" {
  bucket        = local.bucket_name
  force_destroy = true
  tags          = local.tags
}

resource "aws_s3_bucket_public_access_block" "fixture" {
  bucket                  = aws_s3_bucket.fixture.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

resource "aws_vpc" "fixture" {
  cidr_block           = "10.${var.account_index}.0.0/24"
  enable_dns_hostnames = true
  enable_dns_support   = true
  tags = merge(local.tags, {
    Name = "${local.name}-vpc"
  })
}

resource "aws_subnet" "fixture" {
  vpc_id     = aws_vpc.fixture.id
  cidr_block = "10.${var.account_index}.0.0/28"
  tags = merge(local.tags, {
    Name = "${local.name}-subnet"
  })
}

resource "aws_security_group" "fixture" {
  name        = "${local.name}-sg"
  description = "Read-only fixture security group for a1s live Bombadil tests"
  vpc_id      = aws_vpc.fixture.id
  tags        = local.tags
}

