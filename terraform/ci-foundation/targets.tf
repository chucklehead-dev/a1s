# The four TARGET accounts get the per-account role set and host fixtures.
# The central account is not a target: it carries only the OIDC provider,
# the two lane roles, and the state bucket (central.tf).
# (Module blocks cannot for_each over providers, hence four static blocks,
# matching the live-bombadil-fixtures pattern.)

module "account_1" {
  source = "./modules/target-account"

  providers = {
    aws = aws.account_1
  }

  name_prefix             = var.name_prefix
  managed_resource_prefix = var.managed_resource_prefix
  terraform_lane_role_arn = aws_iam_role.terraform_lane.arn
  test_lane_role_arn      = aws_iam_role.test_lane.arn
  allowed_regions         = var.allowed_regions
  allowed_instance_types  = var.allowed_instance_types
  test_mutation_services  = var.test_mutation_services
  monthly_budget_usd      = var.monthly_budget_usd
  budget_emails           = var.budget_emails
}

module "account_2" {
  source = "./modules/target-account"

  providers = {
    aws = aws.account_2
  }

  name_prefix             = var.name_prefix
  managed_resource_prefix = var.managed_resource_prefix
  terraform_lane_role_arn = aws_iam_role.terraform_lane.arn
  test_lane_role_arn      = aws_iam_role.test_lane.arn
  allowed_regions         = var.allowed_regions
  allowed_instance_types  = var.allowed_instance_types
  test_mutation_services  = var.test_mutation_services
  monthly_budget_usd      = var.monthly_budget_usd
  budget_emails           = var.budget_emails
}

module "account_3" {
  source = "./modules/target-account"

  providers = {
    aws = aws.account_3
  }

  name_prefix             = var.name_prefix
  managed_resource_prefix = var.managed_resource_prefix
  terraform_lane_role_arn = aws_iam_role.terraform_lane.arn
  test_lane_role_arn      = aws_iam_role.test_lane.arn
  allowed_regions         = var.allowed_regions
  allowed_instance_types  = var.allowed_instance_types
  test_mutation_services  = var.test_mutation_services
  monthly_budget_usd      = var.monthly_budget_usd
  budget_emails           = var.budget_emails
}

module "account_4" {
  source = "./modules/target-account"

  providers = {
    aws = aws.account_4
  }

  name_prefix             = var.name_prefix
  managed_resource_prefix = var.managed_resource_prefix
  terraform_lane_role_arn = aws_iam_role.terraform_lane.arn
  test_lane_role_arn      = aws_iam_role.test_lane.arn
  allowed_regions         = var.allowed_regions
  allowed_instance_types  = var.allowed_instance_types
  test_mutation_services  = var.test_mutation_services
  monthly_budget_usd      = var.monthly_budget_usd
  budget_emails           = var.budget_emails
}
