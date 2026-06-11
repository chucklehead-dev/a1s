variable "fixture_account_id" {
  description = "AWS account ID that hosts the SSM session fixture. Used to pin the a1s-ci-resource-boundary permissions boundary on the instance role."
  type        = string
}

variable "region" {
  description = "AWS region for the fixture instance. No default: the region choice is an account decision (and must satisfy the OU region-allowlist SCP); supply via TF_VAR_region."
  type        = string
}

variable "terraform_role_arn" {
  description = "Optional admin/deployer role ARN Terraform assumes in the fixture account. Null runs with ambient credentials."
  type        = string
  default     = null
}

variable "name_prefix" {
  description = "Prefix for fixture resource names."
  type        = string
  default     = "a1s-ssm"
}

variable "instance_type" {
  description = "Instance type for the SSM-managed fixture instance. Keep it nano-class: this stack exists to be cheap."
  type        = string
  default     = "t4g.nano"
}
