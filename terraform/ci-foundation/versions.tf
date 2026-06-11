terraform {
  # >= 1.10 for the S3 backend's native lockfile (use_lockfile = true),
  # which removes the DynamoDB lock-table dependency.
  required_version = ">= 1.10.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0"
    }
  }

  # State lives in the central account's bucket (created by this stack —
  # see README.md for the local-state bootstrap + `init -migrate-state`
  # dance). Partial configuration: pass bucket/region via -backend-config.
  backend "s3" {
    key          = "stacks/ci-foundation/terraform.tfstate"
    use_lockfile = true
  }
}
