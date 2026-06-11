provider "aws" {
  region = var.region

  dynamic "assume_role" {
    for_each = var.terraform_role_arn == null ? [] : [var.terraform_role_arn]

    content {
      role_arn = assume_role.value
    }
  }

  default_tags {
    tags = {
      Project   = "a1s"
      Purpose   = "live-service"
      ManagedBy = "terraform"
    }
  }
}
