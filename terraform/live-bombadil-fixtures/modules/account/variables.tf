variable "account_index" {
  type = number
}

variable "account_id" {
  type = string
}

variable "region" {
  type = string
}

variable "name_prefix" {
  type = string
}

variable "fixture_role_name" {
  type = string
}

variable "ci_principal_arns" {
  type = list(string)
}

