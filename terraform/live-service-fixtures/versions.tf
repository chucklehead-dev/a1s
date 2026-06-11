terraform {
  required_version = ">= 1.10.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0"
    }
    archive = {
      source  = "hashicorp/archive"
      version = ">= 2.4"
    }
    random = {
      source  = "hashicorp/random"
      version = ">= 3.6"
    }
  }

  # Partial configuration: supply bucket/region (and credentials or an
  # assume_role block) via -backend-config, exactly like the other stacks.
  # This stack's state key is its own — its lifecycle is INDEPENDENT of the
  # default free-tier fixture lane so the maintainer can destroy the
  # cost-bearing service fixtures (the Kinesis shard) without touching the
  # always-on Bombadil read-only fixtures.
  backend "s3" {
    key          = "stacks/live-service-fixtures/terraform.tfstate"
    use_lockfile = true
  }
}
