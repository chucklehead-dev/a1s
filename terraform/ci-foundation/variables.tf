variable "account_ids" {
  description = <<-EOT
    Exactly four ci-sandbox account IDs. Index 0 is the CENTRAL account: it
    hosts the GitHub OIDC provider, the two pipeline roles (terraform lane A,
    test lane B), and the Terraform state bucket. All four accounts (including
    the central one) receive the per-account provisioner/poweruser/readonly
    roles so they can all host fixtures.
  EOT
  type        = list(string)

  validation {
    condition     = length(var.account_ids) == 4
    error_message = "account_ids must contain exactly four account IDs (index 0 is the central account)."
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
  EOT
  type        = list(string)
  default     = ["dynamodb", "logs", "s3", "sns", "sqs"]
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
