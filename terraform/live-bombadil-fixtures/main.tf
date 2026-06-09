module "fixture_1" {
  source = "./modules/account"

  providers = {
    aws = aws.fixture_1
  }

  account_index     = 1
  account_id        = var.fixture_account_ids[0]
  region            = var.fixture_regions[0]
  name_prefix       = var.name_prefix
  fixture_role_name = var.fixture_role_name
  ci_principal_arns = var.ci_principal_arns
}

module "fixture_2" {
  source = "./modules/account"

  providers = {
    aws = aws.fixture_2
  }

  account_index     = 2
  account_id        = var.fixture_account_ids[1]
  region            = var.fixture_regions[1]
  name_prefix       = var.name_prefix
  fixture_role_name = var.fixture_role_name
  ci_principal_arns = var.ci_principal_arns
}

module "fixture_3" {
  source = "./modules/account"

  providers = {
    aws = aws.fixture_3
  }

  account_index     = 3
  account_id        = var.fixture_account_ids[2]
  region            = var.fixture_regions[2]
  name_prefix       = var.name_prefix
  fixture_role_name = var.fixture_role_name
  ci_principal_arns = var.ci_principal_arns
}

module "fixture_4" {
  source = "./modules/account"

  providers = {
    aws = aws.fixture_4
  }

  account_index     = 4
  account_id        = var.fixture_account_ids[3]
  region            = var.fixture_regions[3]
  name_prefix       = var.name_prefix
  fixture_role_name = var.fixture_role_name
  ci_principal_arns = var.ci_principal_arns
}

