variable "name_prefix" {
  description = "Prefix for CI role/policy names (must match the SCP role-guard pattern)."
  type        = string
}

variable "managed_resource_prefix" {
  description = "Name prefix the provisioner may manage (IAM roles/policies, S3 buckets, log groups)."
  type        = string
}

variable "terraform_lane_role_arn" {
  description = "Central lane-A role ARN; the only principal that may assume the provisioner."
  type        = string
}

variable "test_lane_role_arn" {
  description = "Central lane-B role ARN; the only principal that may assume poweruser/readonly."
  type        = string
}

variable "allowed_regions" {
  description = "Regions write actions are conditioned on (defense in depth under the SCP)."
  type        = list(string)
}

variable "test_mutation_services" {
  description = "Services granted service:* to the poweruser role for mutation tests."
  type        = list(string)
}

variable "allowed_instance_types" {
  description = "EC2 instance types the provisioner may launch (mirrors the SCP instance-type guard for defense-in-depth at the IAM layer)."
  type        = list(string)
}

variable "monthly_budget_usd" {
  description = "Monthly AWS Budgets cost limit for this account (USD)."
  type        = string
}

variable "budget_emails" {
  description = "Budget notification recipients; empty disables notifications."
  type        = list(string)
}
