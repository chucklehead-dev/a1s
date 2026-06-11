terraform {
  required_version = ">= 1.10.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0"
    }
  }

  backend "s3" {
    key          = "stacks/ci-foundation-scps/terraform.tfstate"
    use_lockfile = true
  }
}

# SCPs can only be managed from the org management account (or a delegated
# administrator). This stack is applied manually by an admin; it is NOT in
# the CI lanes' reach. Organizations is a global API — the provider region
# is plumbing only, so reuse the first allowed region.
provider "aws" {
  region = var.allowed_regions[0]
}
