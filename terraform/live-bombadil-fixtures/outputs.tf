output "fixture_account_ids" {
  value = var.fixture_account_ids
}

output "fixture_regions" {
  value = var.fixture_regions
}

output "fixture_role_name" {
  value = var.fixture_role_name
}

output "fixture_role_arns" {
  value = [
    module.fixture_1.fixture_role_arn,
    module.fixture_2.fixture_role_arn,
    module.fixture_3.fixture_role_arn,
    module.fixture_4.fixture_role_arn,
  ]
}

output "bucket_names" {
  value = [
    module.fixture_1.bucket_name,
    module.fixture_2.bucket_name,
    module.fixture_3.bucket_name,
    module.fixture_4.bucket_name,
  ]
}

