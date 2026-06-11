variable "fixture_account_ids" {
  description = "Exactly four AWS account IDs that will host live Bombadil fixtures."
  type        = list(string)

  validation {
    condition     = length(var.fixture_account_ids) == 4
    error_message = "fixture_account_ids must contain exactly four account IDs."
  }
}

variable "fixture_regions" {
  description = "Exactly four AWS regions, one per fixture account. No default: the region choice is an account decision (and must satisfy the OU region-allowlist SCP); supply via TF_VAR_fixture_regions."
  type        = list(string)

  validation {
    condition     = length(var.fixture_regions) == 4
    error_message = "fixture_regions must contain exactly four regions."
  }
}

variable "terraform_role_arns" {
  description = "Exactly four admin/deployer role ARNs Terraform can assume, one per fixture account."
  type        = list(string)

  validation {
    condition     = length(var.terraform_role_arns) == 4
    error_message = "terraform_role_arns must contain exactly four role ARNs."
  }
}

variable "ci_principal_arns" {
  description = "AWS principal ARNs allowed to assume the read-only fixture roles during CI."
  type        = list(string)
}

variable "fixture_role_name" {
  description = "Name of the read-only role created in each fixture account."
  type        = string
  default     = "a1s-bombadil-readonly"
}

variable "name_prefix" {
  description = "Prefix for fixture resource names."
  type        = string
  default     = "a1s-bombadil"
}

