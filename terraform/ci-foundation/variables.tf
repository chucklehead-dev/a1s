variable "central_account_id" {
  description = <<-EOT
    The central account: hosts the GitHub OIDC provider, the two pipeline
    roles (terraform lane A, test lane B), and the Terraform state bucket.
    Separate from the four target accounts and assumed to live OUTSIDE the
    ci-sandbox OU (see README). No default: supply via
    TF_VAR_central_account_id.
  EOT
  type        = string
}

variable "account_ids" {
  description = <<-EOT
    Exactly four TARGET ci-sandbox account IDs (the central account is NOT
    one of them). Each receives the per-account
    provisioner/poweruser/readonly roles and hosts fixtures.
  EOT
  type        = list(string)

  validation {
    condition     = length(var.account_ids) == 4
    error_message = "account_ids must contain exactly four target account IDs."
  }

  validation {
    condition     = !contains(var.account_ids, var.central_account_id)
    error_message = "account_ids are the four target accounts only; central_account_id must not be among them."
  }
}

variable "bootstrap_role_name" {
  description = <<-EOT
    Privileged role name that already exists in every sandbox account and is
    assumable from the org management account. Used to apply THIS stack
    (ci-foundation is bootstrapped and updated by an admin, never by the CI
    lanes — the SCPs deny everything else from touching a1s-ci-* roles).
  EOT
  type        = string
  default     = "OrganizationAccountAccessRole"
}

variable "github_org" {
  description = "GitHub organization/owner for OIDC subject claims. No default: supply via TF_VAR_github_org (nothing account-specific is committed)."
  type        = string
}

variable "github_repo" {
  description = "GitHub repository name for OIDC subject claims. No default: supply via TF_VAR_github_repo."
  type        = string
}

variable "terraform_lane_subjects" {
  description = <<-EOT
    Override list of exact OIDC sub claims allowed to assume the terraform
    lane role (A). Empty means the default: pull_request (plan) plus
    refs/heads/main (apply). No wildcards — StringEquals only.
  EOT
  type        = list(string)
  default     = []
}

variable "test_lane_subjects" {
  description = <<-EOT
    Override list of exact OIDC sub claims allowed to assume the test lane
    role (B). Empty means the default: refs/heads/main only (the live
    Bombadil workflow is dispatched on main).
  EOT
  type        = list(string)
  default     = []
}

variable "allowed_regions" {
  description = "Regions CI roles may operate in. Must match the region-allowlist SCP. No default: the region choice is an account decision, supplied via TF_VAR_allowed_regions."
  type        = list(string)

  validation {
    condition     = length(var.allowed_regions) > 0
    error_message = "allowed_regions must contain at least one region."
  }
}

variable "name_prefix" {
  description = "Prefix for all CI-foundation role/policy/bucket names. The SCP role guard matches on this prefix; change both together."
  type        = string
  default     = "a1s-ci"
}

variable "managed_resource_prefix" {
  description = <<-EOT
    Name prefix the provisioner is allowed to manage for IAM roles/policies,
    S3 buckets, and log groups. Matches the fixture naming convention
    (a1s-bombadil-*) and any future a1s-* test fixtures.
  EOT
  type        = string
  default     = "a1s-"
}

variable "test_mutation_services" {
  description = <<-EOT
    Services the poweruser role gets full (service:*) access to for live
    mutation tests. Keep this to cheap, instantly-deletable services; EC2 is
    deliberately excluded (poweruser gets read + network-primitive writes
    only). The SCP service allowlist must be a superset of this list.

    kinesis and lambda are included for the service-wave mutation lane
    (Kinesis PutRecord, Lambda InvokeFunction); both are cheap/no-charge in the
    fixture shape (one 1-shard stream, one arm64 echo function). The
    service:*-per-service grant is region-fenced; the PowerUserServiceWave
    statement in poweruser.tf adds the a1s-* resource scoping where the API
    expresses it.
  EOT
  type        = list(string)
  default     = ["dynamodb", "kinesis", "lambda", "logs", "s3", "sns", "sqs"]
}

variable "allowed_instance_types" {
  description = "EC2 instance types CI roles may launch (passed to the provisioner's IAM-layer instance-type guard; must match the SCP allowed_instance_types)."
  type        = list(string)
  default     = ["t3.nano", "t3.micro", "t4g.nano", "t4g.micro"]
}

variable "monthly_budget_usd" {
  description = "Per-account monthly AWS Budgets cost limit (USD)."
  type        = string
  default     = "10"
}

variable "budget_emails" {
  description = "Emails notified at 80% actual / 100% forecasted budget. Empty disables notifications (the budget is still created)."
  type        = list(string)
  default     = []
}
