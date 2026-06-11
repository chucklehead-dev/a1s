variable "ou_id" {
  description = <<-EOT
    The ci-sandbox OU ID (ou-xxxx-xxxxxxxx) these SCPs attach to. ASSUMPTION:
    this OU contains ONLY the four target accounts; the central account
    (OIDC provider, lane roles, state bucket) lives OUTSIDE it, so the
    region/service allowlists never constrain central. To extend the
    role-guard SCP to central anyway, list it in
    protect_additional_target_ids.
  EOT
  type        = string
}

variable "protect_additional_target_ids" {
  description = <<-EOT
    Extra Organizations targets (account IDs or OU IDs) that also get the
    protect-ci-roles-and-cloudtrail SCP — typically the central account,
    which sits outside the ci-sandbox OU but hosts the a1s-ci-terraform and
    a1s-ci-live-tests roles. Only the role guard is attached: the
    region/service allowlists are sized for the target sandboxes, not for
    central. Empty by default (central protected by IAM-only: bootstrap-role
    applies plus OIDC sub pinning).
  EOT
  type        = list(string)
  default     = []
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
    # cloudwatch: the metrics pane (M) calls GetMetricData/ListMetrics against
    # the live fixtures; CloudControl never proxies these, so the service must
    # be allowlisted directly for the read-only lane.
    "cloudwatch",
    "dynamodb",
    "ec2",
    # Session Manager's control/data channels — sessions are dead without
    # ssmmessages even when IAM allows ssm:StartSession (the agent multiplexes
    # all session traffic over ssmmessages, not ssm itself).
    "ec2messages",
    "iam",
    # kinesis: the shard tailer (ListShards/GetShardIterator/GetRecords read,
    # PutRecord on the mutation lane). The Kinesis fixture stream lives in the
    # live-service-fixtures stack; without this entry both the read tail and the
    # produce path are denied before they reach IAM.
    "kinesis",
    "kms",
    # lambda: the already-shipped invoke feature (InvokeFunction on the mutation
    # lane) plus GetFunction/ListFunctions reads. The echo-handler fixture lives
    # in live-service-fixtures; the SCP must allowlist lambda for both.
    "lambda",
    "logs",
    "organizations",
    "resource-groups",
    "s3",
    "sns",
    "sqs",
    "ssm",
    "ssmmessages",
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
