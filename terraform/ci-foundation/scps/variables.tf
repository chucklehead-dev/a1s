variable "ou_id" {
  description = "The ci-sandbox OU ID (ou-xxxx-xxxxxxxx) these SCPs attach to."
  type        = string
}

variable "allowed_regions" {
  description = "Regions allowed for non-global services. Must match ci-foundation's allowed_regions AND cover every fixture_regions entry of the fixture stacks. No default: supply via TF_VAR_allowed_regions."
  type        = list(string)

  validation {
    condition     = length(var.allowed_regions) > 0
    error_message = "allowed_regions must contain at least one region."
  }
}

variable "allowed_services" {
  description = <<-EOT
    Service prefixes CI principals may use — the allowlist approach to
    "deny expensive services": everything not listed is denied. Must be a
    superset of what fixtures provision and live tests touch (CloudControl
    calls downstream services as the caller, so the downstream service must
    be allowlisted too).
  EOT
  type        = list(string)
  default = [
    "access-analyzer",
    "account",
    "budgets",
    "cloudcontrolapi",
    "cloudformation",
    "cloudtrail",
    "cloudwatch",
    "dynamodb",
    "ec2",
    "iam",
    "kms",
    "logs",
    "organizations",
    "resource-groups",
    "s3",
    "sns",
    "sqs",
    "sts",
    "tag",
  ]
}

variable "allowed_instance_types" {
  description = "The only EC2 instance types that may be launched (cost guard). Tests today launch none; this exists so a future test cannot accidentally start a p5.48xlarge."
  type        = list(string)
  default     = ["t3.nano", "t3.micro", "t4g.nano", "t4g.micro"]
}

variable "ci_role_name_prefix" {
  description = "Name prefix of the protected CI roles/policies (ci-foundation name_prefix)."
  type        = string
  default     = "a1s-ci"
}

variable "exempt_principal_arn_patterns" {
  description = <<-EOT
    Principal ARN patterns exempt from the role-protection and
    region/service allowlist SCPs — the break-glass set. Defaults cover the
    org-management bootstrap path and IAM Identity Center admin roles. Keep
    this list short; it is the only way back in if a guardrail misfires.
  EOT
  type        = list(string)
  default = [
    "arn:aws:iam::*:role/OrganizationAccountAccessRole",
    "arn:aws:iam::*:role/aws-reserved/sso.amazonaws.com/*",
  ]
}
