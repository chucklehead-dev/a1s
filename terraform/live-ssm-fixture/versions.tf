terraform {
  required_version = ">= 1.10.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.0"
    }
  }

  # Partial configuration: supply bucket/region (and credentials or an
  # assume_role block) via -backend-config, exactly like the other stacks.
  # The key is this stack's own — its lifecycle is independent of the
  # default fixture lane.
  backend "s3" {
    key          = "stacks/live-ssm-fixture/terraform.tfstate"
    use_lockfile = true
  }
}
