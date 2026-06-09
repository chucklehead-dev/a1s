provider "aws" {
  alias  = "fixture_1"
  region = var.fixture_regions[0]

  assume_role {
    role_arn = var.terraform_role_arns[0]
  }
}

provider "aws" {
  alias  = "fixture_2"
  region = var.fixture_regions[1]

  assume_role {
    role_arn = var.terraform_role_arns[1]
  }
}

provider "aws" {
  alias  = "fixture_3"
  region = var.fixture_regions[2]

  assume_role {
    role_arn = var.terraform_role_arns[2]
  }
}

provider "aws" {
  alias  = "fixture_4"
  region = var.fixture_regions[3]

  assume_role {
    role_arn = var.terraform_role_arns[3]
  }
}

