output "oidc_provider_arn" {
  description = "The single GitHub OIDC provider (central account only)."
  value       = aws_iam_openid_connect_provider.github.arn
}

output "terraform_lane_role_arn" {
  description = "Lane A: set as A1S_CI_TERRAFORM_ROLE_ARN repo variable for terraform-ci.yml."
  value       = aws_iam_role.terraform_lane.arn
}

output "test_lane_role_arn" {
  description = "Lane B: set as A1S_CI_LIVE_ROLE_ARN repo variable for bombadil-live.yml."
  value       = aws_iam_role.test_lane.arn
}

output "state_bucket" {
  description = "Terraform state bucket; pass as -backend-config=bucket=... for all stacks."
  value       = aws_s3_bucket.tfstate.bucket
}

output "provisioner_role_arns" {
  description = "Per-account provisioner roles; feed to live-bombadil-fixtures terraform_role_arns."
  value = [
    module.account_1.provisioner_role_arn,
    module.account_2.provisioner_role_arn,
    module.account_3.provisioner_role_arn,
    module.account_4.provisioner_role_arn,
  ]
}

output "poweruser_role_arns" {
  description = "Per-account poweruser roles for the live mutation lane."
  value = [
    module.account_1.poweruser_role_arn,
    module.account_2.poweruser_role_arn,
    module.account_3.poweruser_role_arn,
    module.account_4.poweruser_role_arn,
  ]
}

output "readonly_role_arns" {
  description = "Per-account readonly roles for the live read-only lane."
  value = [
    module.account_1.readonly_role_arn,
    module.account_2.readonly_role_arn,
    module.account_3.readonly_role_arn,
    module.account_4.readonly_role_arn,
  ]
}
