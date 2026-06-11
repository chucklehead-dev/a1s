locals {
  name = var.name_prefix
  tags = {
    Project   = "a1s"
    Purpose   = "live-ssm"
    ManagedBy = "terraform"
  }
}

# ---- Network: the cheapest SSM-reachable placement -------------------------
#
# A public subnet with an internet gateway and a no-ingress security group is
# deliberately chosen over SSM VPC interface endpoints: the three endpoints
# Session Manager needs (~$7/mo EACH) would triple the stack's cost, while
# egress-443-only + IMDSv2 + no ingress keeps the public placement inert.

resource "aws_vpc" "fixture" {
  cidr_block           = "10.42.0.0/24"
  enable_dns_hostnames = true
  enable_dns_support   = true
  tags = merge(local.tags, {
    Name = "${local.name}-vpc"
  })
}

resource "aws_internet_gateway" "fixture" {
  vpc_id = aws_vpc.fixture.id
  tags = merge(local.tags, {
    Name = "${local.name}-igw"
  })
}

resource "aws_subnet" "fixture" {
  vpc_id                  = aws_vpc.fixture.id
  cidr_block              = "10.42.0.0/28"
  map_public_ip_on_launch = true
  tags = merge(local.tags, {
    Name = "${local.name}-subnet"
  })
}

resource "aws_route_table" "fixture" {
  vpc_id = aws_vpc.fixture.id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.fixture.id
  }

  tags = merge(local.tags, {
    Name = "${local.name}-rt"
  })
}

resource "aws_route_table_association" "fixture" {
  subnet_id      = aws_subnet.fixture.id
  route_table_id = aws_route_table.fixture.id
}

# No ingress at all: Session Manager rides the agent's OUTBOUND 443
# connection to the SSM endpoints, so the instance never accepts a packet.
resource "aws_security_group" "fixture" {
  name        = "${local.name}-sg"
  description = "Egress-443-only security group for the a1s SSM session fixture"
  vpc_id      = aws_vpc.fixture.id

  egress {
    description = "HTTPS to the SSM/ssmmessages/ec2messages endpoints"
    from_port   = 443
    to_port     = 443
    protocol    = "tcp"
    cidr_blocks = ["0.0.0.0/0"]
  }

  tags = local.tags
}

# ---- Instance role: AmazonSSMManagedInstanceCore under the CI boundary -----

data "aws_iam_policy_document" "assume_instance" {
  statement {
    effect  = "Allow"
    actions = ["sts:AssumeRole"]

    principals {
      type        = "Service"
      identifiers = ["ec2.amazonaws.com"]
    }
  }
}

resource "aws_iam_role" "instance" {
  name               = "${local.name}-instance"
  assume_role_policy = data.aws_iam_policy_document.assume_instance.json
  # The provisioner's iam:CreateRole carries an iam:PermissionsBoundary
  # condition: every role the fixtures create must wear the CI boundary
  # (same convention as live-bombadil-fixtures).
  permissions_boundary = "arn:aws:iam::${var.fixture_account_id}:policy/a1s-ci-resource-boundary"
  tags                 = local.tags
}

resource "aws_iam_role_policy_attachment" "ssm_core" {
  role       = aws_iam_role.instance.name
  policy_arn = "arn:aws:iam::aws:policy/AmazonSSMManagedInstanceCore"
}

resource "aws_iam_instance_profile" "instance" {
  name = "${local.name}-instance"
  role = aws_iam_role.instance.name
  tags = local.tags
}

# ---- The one SSM-managed nano instance --------------------------------------

# Latest Amazon Linux 2023 arm64 AMI (SSM agent preinstalled), resolved from
# the public SSM parameter so the fixture never pins a stale AMI id.
data "aws_ssm_parameter" "al2023_arm64" {
  name = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-arm64"
}

resource "aws_instance" "fixture" {
  ami                    = nonsensitive(data.aws_ssm_parameter.al2023_arm64.value)
  instance_type          = var.instance_type
  subnet_id              = aws_subnet.fixture.id
  vpc_security_group_ids = [aws_security_group.fixture.id]
  iam_instance_profile   = aws_iam_instance_profile.instance.name

  metadata_options {
    http_tokens   = "required" # IMDSv2 only
    http_endpoint = "enabled"
  }

  root_block_device {
    volume_type = "gp3"
    volume_size = 8
    tags = merge(local.tags, {
      Name = "${local.name}-root"
    })
  }

  tags = merge(local.tags, {
    Name = "${local.name}-instance"
  })
}
