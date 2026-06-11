terraform {
  required_version = ">= 1.10.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0"
    }
    random = {
      source  = "hashicorp/random"
      version = ">= 3.6"
    }
  }

  # Partial configuration: CI fills bucket/region (and the lane-A session
  # supplies credentials) via -backend-config; admin runs may add an
  # assume_role backend-config for cross-account access.
  backend "s3" {
    key          = "stacks/live-bombadil-fixtures/terraform.tfstate"
    use_lockfile = true
  }
}

