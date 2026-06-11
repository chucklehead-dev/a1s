variable "fixture_account_id" {
  description = "AWS account ID that hosts the service-wave fixtures. Used to pin the a1s-ci-resource-boundary permissions boundary on the Lambda execution role."
  type        = string
}

variable "region" {
  description = "AWS region for the fixtures. No default: the region choice is an account decision (and must satisfy the OU region-allowlist SCP); supply via TF_VAR_region."
  type        = string
}

variable "terraform_role_arn" {
  description = "Optional admin/deployer (or a1s-ci-provisioner) role ARN Terraform assumes in the fixture account. Null runs with ambient credentials."
  type        = string
  default     = null
}

variable "name_prefix" {
  description = "Prefix for fixture resource names. Stays under the a1s-* managed prefix the CI provisioner is scoped to."
  type        = string
  default     = "a1s-bombadil-svc"
}

variable "kinesis_retention_hours" {
  description = "Kinesis stream retention. 24h is the free minimum; the seed script tops the stream up before each run, so no need to extend (extended retention is billed per shard-hour)."
  type        = number
  default     = 24

  validation {
    condition     = var.kinesis_retention_hours >= 24
    error_message = "Kinesis minimum retention is 24 hours."
  }
}

variable "sqs_visibility_timeout_seconds" {
  description = "SQS queue visibility timeout. Documented in the live-testing doc as the PEEK reappearance window: a peeked (received-not-deleted) message stays invisible to other consumers for this long. Kept short so peeked messages reappear quickly between read-only runs."
  type        = number
  default     = 30
}
