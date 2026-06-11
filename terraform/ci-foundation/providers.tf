# This stack is applied by a human admin with org-management credentials,
# assuming the bootstrap role in each account. It is intentionally NOT
# applied by the CI lanes: the SCPs protect a1s-ci-* roles from every
# principal except the bootstrap role, which would make a CI self-apply fail.
#
# `central` is the central account (OIDC provider, lanes A/B, state bucket),
# separate from the four target accounts account_1..account_4.

provider "aws" {
  alias  = "central"
  region = var.allowed_regions[0]

  assume_role {
    role_arn = "arn:aws:iam::${var.central_account_id}:role/${var.bootstrap_role_name}"
  }
}

provider "aws" {
  alias  = "account_1"
  region = var.allowed_regions[0]

  assume_role {
    role_arn = "arn:aws:iam::${var.account_ids[0]}:role/${var.bootstrap_role_name}"
  }
}

provider "aws" {
  alias  = "account_2"
  region = var.allowed_regions[0]

  assume_role {
    role_arn = "arn:aws:iam::${var.account_ids[1]}:role/${var.bootstrap_role_name}"
  }
}

provider "aws" {
  alias  = "account_3"
  region = var.allowed_regions[0]

  assume_role {
    role_arn = "arn:aws:iam::${var.account_ids[2]}:role/${var.bootstrap_role_name}"
  }
}

provider "aws" {
  alias  = "account_4"
  region = var.allowed_regions[0]

  assume_role {
    role_arn = "arn:aws:iam::${var.account_ids[3]}:role/${var.bootstrap_role_name}"
  }
}
