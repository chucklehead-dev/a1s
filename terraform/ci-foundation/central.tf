# Central-account resources: the single GitHub OIDC provider, the two
# pipeline roles (terraform lane A, test lane B), and the Terraform state
# bucket. The central account is its own account, separate from the four
# targets. The OIDC surface deliberately exists ONLY here; target accounts
# trust these two role ARNs, never GitHub directly.

locals {
  central_account_id = var.central_account_id
  github_oidc_url    = "token.actions.githubusercontent.com"

  # Exact subjects, no wildcards. pull_request covers plan; fork PRs do not
  # receive id-token permission from GitHub, so this does not expose plan
  # credentials to forks. Apply is main-only. Tighten further with a GitHub
  # environment claim (repo:...:environment:terraform-apply) once an
  # environment with required reviewers exists — see the recommendations doc.
  terraform_lane_subjects = length(var.terraform_lane_subjects) > 0 ? var.terraform_lane_subjects : [
    "repo:${var.github_org}/${var.github_repo}:pull_request",
    "repo:${var.github_org}/${var.github_repo}:ref:refs/heads/main",
  ]

  test_lane_subjects = length(var.test_lane_subjects) > 0 ? var.test_lane_subjects : [
    "repo:${var.github_org}/${var.github_repo}:ref:refs/heads/main",
  ]

  provisioner_role_arns = [for id in var.account_ids : "arn:aws:iam::${id}:role/${var.name_prefix}-provisioner"]
  poweruser_role_arns   = [for id in var.account_ids : "arn:aws:iam::${id}:role/${var.name_prefix}-poweruser"]
  readonly_role_arns    = [for id in var.account_ids : "arn:aws:iam::${id}:role/${var.name_prefix}-readonly"]

  state_bucket_name = "${var.name_prefix}-tfstate-${local.central_account_id}"

  tags = {
    Project   = "a1s"
    Purpose   = "ci-foundation"
    ManagedBy = "terraform"
  }
}

# ---------------------------------------------------------------------------
# GitHub OIDC identity provider — the only one in the whole topology; it
# lives in the central account, never in a target.
# ---------------------------------------------------------------------------

resource "aws_iam_openid_connect_provider" "github" {
  provider = aws.central

  url            = "https://${local.github_oidc_url}"
  client_id_list = ["sts.amazonaws.com"]
  thumbprint_list = [
    # AWS validates GitHub's OIDC cert against its own trusted CA store since
    # 2023, so these pinned thumbprints are belt-and-braces (and required by
    # the provider schema).
    "6938fd4d98bab03faadb97b34396831e3780aea1",
    "1c58a3a8518e8759bf075b76b750d4f2df264fcd",
  ]
  tags = local.tags
}

# ---------------------------------------------------------------------------
# Lane A: terraform pipeline role. May assume only the per-account
# provisioner roles, plus read/write its own state prefix.
# ---------------------------------------------------------------------------

data "aws_iam_policy_document" "terraform_lane_trust" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRoleWithWebIdentity"]

    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github.arn]
    }

    # aud must be sts.amazonaws.com — rejects tokens minted for other
    # audiences even if the sub matches.
    condition {
      test     = "StringEquals"
      variable = "${local.github_oidc_url}:aud"
      values   = ["sts.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "${local.github_oidc_url}:sub"
      values   = local.terraform_lane_subjects
    }
  }
}

data "aws_iam_policy_document" "terraform_lane" {
  statement {
    sid       = "AssumeProvisionerRoles"
    effect    = "Allow"
    actions   = ["sts:AssumeRole"]
    resources = local.provisioner_role_arns
  }

  statement {
    sid       = "StateList"
    effect    = "Allow"
    actions   = ["s3:ListBucket"]
    resources = [aws_s3_bucket.tfstate.arn]
  }

  statement {
    sid    = "StateReadWrite"
    effect = "Allow"
    actions = [
      "s3:GetObject",
      "s3:PutObject",
      # DeleteObject is needed for the native S3 lockfile (.tflock cleanup).
      "s3:DeleteObject",
    ]
    resources = ["${aws_s3_bucket.tfstate.arn}/stacks/*"]
  }
}

resource "aws_iam_role" "terraform_lane" {
  provider = aws.central

  name                 = "${var.name_prefix}-terraform"
  description          = "GitHub Actions terraform lane (A): plans/applies fixture stacks via per-account provisioner roles."
  assume_role_policy   = data.aws_iam_policy_document.terraform_lane_trust.json
  max_session_duration = 3600
  tags                 = local.tags
}

resource "aws_iam_role_policy" "terraform_lane" {
  provider = aws.central

  name   = "${var.name_prefix}-terraform"
  role   = aws_iam_role.terraform_lane.id
  policy = data.aws_iam_policy_document.terraform_lane.json
}

# ---------------------------------------------------------------------------
# Lane B: live-test pipeline role. May assume only the per-account poweruser
# and readonly roles. No state access, no direct service access.
# ---------------------------------------------------------------------------

data "aws_iam_policy_document" "test_lane_trust" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRoleWithWebIdentity"]

    principals {
      type        = "Federated"
      identifiers = [aws_iam_openid_connect_provider.github.arn]
    }

    condition {
      test     = "StringEquals"
      variable = "${local.github_oidc_url}:aud"
      values   = ["sts.amazonaws.com"]
    }

    condition {
      test     = "StringEquals"
      variable = "${local.github_oidc_url}:sub"
      values   = local.test_lane_subjects
    }
  }
}

data "aws_iam_policy_document" "test_lane" {
  statement {
    sid       = "AssumeTestRoles"
    effect    = "Allow"
    actions   = ["sts:AssumeRole"]
    resources = concat(local.poweruser_role_arns, local.readonly_role_arns)
  }
}

resource "aws_iam_role" "test_lane" {
  provider = aws.central

  name                 = "${var.name_prefix}-live-tests"
  description          = "GitHub Actions test lane (B): assumes poweruser/readonly roles in sandbox accounts for live Bombadil runs."
  assume_role_policy   = data.aws_iam_policy_document.test_lane_trust.json
  max_session_duration = 3600
  tags                 = local.tags
}

resource "aws_iam_role_policy" "test_lane" {
  provider = aws.central

  name   = "${var.name_prefix}-live-tests"
  role   = aws_iam_role.test_lane.id
  policy = data.aws_iam_policy_document.test_lane.json
}

# ---------------------------------------------------------------------------
# Terraform state bucket. Versioned (state history is the recovery story),
# encrypted, private, TLS-only. Locking uses the S3 native lockfile
# (use_lockfile = true in backend config) — no DynamoDB table needed.
# ---------------------------------------------------------------------------

resource "aws_s3_bucket" "tfstate" {
  provider = aws.central

  bucket = local.state_bucket_name
  tags   = local.tags
}

resource "aws_s3_bucket_versioning" "tfstate" {
  provider = aws.central

  bucket = aws_s3_bucket.tfstate.id
  versioning_configuration {
    status = "Enabled"
  }
}

resource "aws_s3_bucket_server_side_encryption_configuration" "tfstate" {
  provider = aws.central

  bucket = aws_s3_bucket.tfstate.id
  rule {
    apply_server_side_encryption_by_default {
      sse_algorithm = "aws:kms"
    }
    bucket_key_enabled = true
  }
}

resource "aws_s3_bucket_public_access_block" "tfstate" {
  provider = aws.central

  bucket                  = aws_s3_bucket.tfstate.id
  block_public_acls       = true
  block_public_policy     = true
  ignore_public_acls      = true
  restrict_public_buckets = true
}

data "aws_iam_policy_document" "tfstate_bucket" {
  # State can contain secrets; require TLS for every access.
  statement {
    sid     = "DenyInsecureTransport"
    effect  = "Deny"
    actions = ["s3:*"]
    resources = [
      aws_s3_bucket.tfstate.arn,
      "${aws_s3_bucket.tfstate.arn}/*",
    ]

    principals {
      type        = "AWS"
      identifiers = ["*"]
    }

    condition {
      test     = "Bool"
      variable = "aws:SecureTransport"
      values   = ["false"]
    }
  }

  # Only lane A and the bootstrap role touch state. Everything else in the
  # account (poweruser/readonly/provisioner) is denied even if its identity
  # policy would allow s3:* — defense against test-lane writes to state.
  statement {
    sid     = "DenyAllButStatePrincipals"
    effect  = "Deny"
    actions = ["s3:*"]
    resources = [
      aws_s3_bucket.tfstate.arn,
      "${aws_s3_bucket.tfstate.arn}/*",
    ]

    principals {
      type        = "AWS"
      identifiers = ["*"]
    }

    condition {
      test     = "ArnNotLike"
      variable = "aws:PrincipalArn"
      values = [
        aws_iam_role.terraform_lane.arn,
        "arn:aws:iam::${local.central_account_id}:role/${var.bootstrap_role_name}",
        "arn:aws:iam::${local.central_account_id}:root",
      ]
    }
  }
}

resource "aws_s3_bucket_policy" "tfstate" {
  provider = aws.central

  bucket = aws_s3_bucket.tfstate.id
  policy = data.aws_iam_policy_document.tfstate_bucket.json

  depends_on = [aws_s3_bucket_public_access_block.tfstate]
}
