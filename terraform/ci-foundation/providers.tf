# This stack is applied by a human admin with org-management credentials,
# assuming the bootstrap role in each sandbox account. It is intentionally
# NOT applied by the CI lanes: the SCPs protect a1s-ci-* roles from every
# principal except the bootstrap role, which would make a CI self-apply fail.
#
# account_1 is the central account (OIDC provider, lanes A/B, state bucket).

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
