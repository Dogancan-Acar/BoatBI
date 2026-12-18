locals {
  name_prefix = "${var.project_name}-${var.environment}"

  use_existing_vpc = var.existing_vpc_id != ""

  vpc_id    = local.use_existing_vpc ? var.existing_vpc_id : aws_vpc.main[0].id
  subnet_id = local.use_existing_vpc ? var.existing_subnet_id : aws_subnet.public[0].id
  subnet_az = local.use_existing_vpc ? data.aws_subnet.existing[0].availability_zone : aws_subnet.public[0].availability_zone

  ami_id = var.ami_id != "" ? var.ami_id : data.aws_ssm_parameter.al2023_ami.value

  ssm_parameter_prefix = var.ssm_parameter_prefix != "" ? trimsuffix(var.ssm_parameter_prefix, "/") : "/${var.project_name}/${var.environment}"

  app_dir  = "/opt/${var.project_name}"
  data_dir = "/srv/${var.project_name}"

  ecr_repositories = {
    backend  = "${local.name_prefix}-backend"
    frontend = "${local.name_prefix}-frontend"
    # Aynı commit'in compose.prod.yaml, nginx/prod.conf ve deploy/backup
    # script'lerini taşıyan küçük, değişmez (immutable) release paketi.
    release = "${local.name_prefix}-release"
  }

  data_volume_snapshot_tag = "${local.name_prefix}-data"
}

data "aws_caller_identity" "current" {}

data "aws_partition" "current" {}

data "aws_availability_zones" "available" {
  state = "available"
}

data "aws_ssm_parameter" "al2023_ami" {
  name = "/aws/service/ami-amazon-linux-latest/al2023-ami-kernel-default-${var.instance_architecture}"
}

# ---------------------------------------------------------------------------
# Ağ: yeni VPC + tek public subnet (NAT Gateway / ALB yok) veya mevcut VPC
# ---------------------------------------------------------------------------

resource "aws_vpc" "main" {
  count = local.use_existing_vpc ? 0 : 1

  cidr_block           = var.vpc_cidr
  enable_dns_support   = true
  enable_dns_hostnames = true

  tags = {
    Name = "${local.name_prefix}-vpc"
  }
}

resource "aws_internet_gateway" "main" {
  count = local.use_existing_vpc ? 0 : 1

  vpc_id = aws_vpc.main[0].id

  tags = {
    Name = "${local.name_prefix}-igw"
  }
}

resource "aws_subnet" "public" {
  count = local.use_existing_vpc ? 0 : 1

  vpc_id                  = aws_vpc.main[0].id
  cidr_block              = var.public_subnet_cidr
  availability_zone       = var.availability_zone != "" ? var.availability_zone : data.aws_availability_zones.available.names[0]
  map_public_ip_on_launch = true

  tags = {
    Name = "${local.name_prefix}-public"
  }
}

resource "aws_route_table" "public" {
  count = local.use_existing_vpc ? 0 : 1

  vpc_id = aws_vpc.main[0].id

  route {
    cidr_block = "0.0.0.0/0"
    gateway_id = aws_internet_gateway.main[0].id
  }

  tags = {
    Name = "${local.name_prefix}-public"
  }
}

resource "aws_route_table_association" "public" {
  count = local.use_existing_vpc ? 0 : 1

  subnet_id      = aws_subnet.public[0].id
  route_table_id = aws_route_table.public[0].id
}

data "aws_subnet" "existing" {
  count = local.use_existing_vpc ? 1 : 0

  id = var.existing_subnet_id
}

# ---------------------------------------------------------------------------
# Security Group: yalnız 80/443 public. DB (5432) ve backend (8080) yok.
# SSH yalnız ssh_allowed_cidrs doluysa açılır.
# ---------------------------------------------------------------------------

resource "aws_security_group" "app" {
  name        = "${local.name_prefix}-app"
  description = "Public HTTP/HTTPS for ${local.name_prefix}"
  vpc_id      = local.vpc_id

  tags = {
    Name = "${local.name_prefix}-app"
  }
}

resource "aws_vpc_security_group_ingress_rule" "http" {
  security_group_id = aws_security_group.app.id
  description       = "HTTP (ACME challenge + HTTPS yonlendirme)"
  ip_protocol       = "tcp"
  from_port         = 80
  to_port           = 80
  cidr_ipv4         = "0.0.0.0/0"
}

resource "aws_vpc_security_group_ingress_rule" "https" {
  security_group_id = aws_security_group.app.id
  description       = "HTTPS"
  ip_protocol       = "tcp"
  from_port         = 443
  to_port           = 443
  cidr_ipv4         = "0.0.0.0/0"
}

resource "aws_vpc_security_group_ingress_rule" "ssh" {
  for_each = toset(var.ssh_allowed_cidrs)

  security_group_id = aws_security_group.app.id
  description       = "SSH (kisitli, onayli IP)"
  ip_protocol       = "tcp"
  from_port         = 22
  to_port           = 22
  cidr_ipv4         = each.value
}

resource "aws_vpc_security_group_egress_rule" "all" {
  security_group_id = aws_security_group.app.id
  description       = "ECR, SSM, Let's Encrypt, Gemini API ve paket depolari"
  ip_protocol       = "-1"
  cidr_ipv4         = "0.0.0.0/0"
}

# ---------------------------------------------------------------------------
# Kalıcı veri diski: instance yeniden oluşturulsa da PostgreSQL verisi kalır.
# ---------------------------------------------------------------------------

resource "aws_ebs_volume" "data" {
  availability_zone = local.subnet_az
  size              = var.data_volume_size_gb
  type              = "gp3"
  encrypted         = true

  tags = {
    Name        = "${local.name_prefix}-data"
    DlmSnapshot = local.data_volume_snapshot_tag
  }

  lifecycle {
    # Veri kaybını önler. Bilinçli kapanışta önce yedek alıp bu satırı kaldırın.
    prevent_destroy = true
  }
}

# ---------------------------------------------------------------------------
# EC2
# ---------------------------------------------------------------------------

resource "aws_instance" "app" {
  ami                    = local.ami_id
  instance_type          = var.instance_type
  subnet_id              = local.subnet_id
  vpc_security_group_ids = [aws_security_group.app.id]
  iam_instance_profile   = aws_iam_instance_profile.ec2.name
  key_name               = var.ssh_key_name != "" ? var.ssh_key_name : null

  associate_public_ip_address = true
  disable_api_termination     = var.enable_termination_protection
  monitoring                  = false
  ebs_optimized               = true

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1 # Container'lar IMDS'e (instance rolüne) erişemez.
    instance_metadata_tags      = "disabled"
  }

  root_block_device {
    volume_type           = "gp3"
    volume_size           = var.root_volume_size_gb
    encrypted             = true
    delete_on_termination = true

    tags = {
      Name = "${local.name_prefix}-root"
    }
  }

  dynamic "credit_specification" {
    for_each = startswith(var.instance_type, "t") ? [1] : []
    content {
      cpu_credits = var.cpu_credits
    }
  }

  # Secret veya token içermez; yalnız host hazırlığı ve sabit yollar.
  user_data = templatefile("${path.module}/user_data.sh", {
    aws_region             = var.aws_region
    project_name           = var.project_name
    app_dir                = local.app_dir
    data_dir               = local.data_dir
    data_volume_id         = aws_ebs_volume.data.id
    ssm_parameter_prefix   = local.ssm_parameter_prefix
    docker_compose_version = var.docker_compose_version
  })
  user_data_replace_on_change = false

  tags = {
    Name = "${local.name_prefix}-app"
  }

  lifecycle {
    # Yeni AMI veya user_data değişikliği instance'ı kendiliğinden yeniden
    # yaratmasın; gerekiyorsa `terraform apply -replace=aws_instance.app`.
    ignore_changes = [ami, user_data]

    precondition {
      condition     = !local.use_existing_vpc || var.existing_subnet_id != ""
      error_message = "existing_vpc_id verildiğinde existing_subnet_id de verilmelidir."
    }
  }
}

resource "aws_volume_attachment" "data" {
  device_name                    = "/dev/sdf"
  volume_id                      = aws_ebs_volume.data.id
  instance_id                    = aws_instance.app.id
  stop_instance_before_detaching = true
}

resource "aws_eip" "app" {
  count = var.create_eip ? 1 : 0

  domain   = "vpc"
  instance = aws_instance.app.id

  tags = {
    Name = "${local.name_prefix}-eip"
  }
}

# ---------------------------------------------------------------------------
# ECR: private, immutable tag, scan on push, lifecycle ile eski imaj temizliği
# ---------------------------------------------------------------------------

resource "aws_ecr_repository" "app" {
  for_each = local.ecr_repositories

  name                 = each.value
  image_tag_mutability = "IMMUTABLE"
  force_delete         = false

  image_scanning_configuration {
    scan_on_push = true
  }

  encryption_configuration {
    encryption_type = "AES256"
  }
}

resource "aws_ecr_lifecycle_policy" "app" {
  for_each = aws_ecr_repository.app

  repository = each.value.name
  policy = jsonencode({
    rules = [
      {
        rulePriority = 1
        description  = "Etiketsiz imajlari ${var.ecr_untagged_expire_days} gun sonra sil"
        selection = {
          tagStatus   = "untagged"
          countType   = "sinceImagePushed"
          countUnit   = "days"
          countNumber = var.ecr_untagged_expire_days
        }
        action = { type = "expire" }
      },
      {
        rulePriority = 2
        description  = "Rollback icin son ${var.ecr_keep_image_count} imaji sakla"
        selection = {
          tagStatus   = "any"
          countType   = "imageCountMoreThan"
          countNumber = var.ecr_keep_image_count
        }
        action = { type = "expire" }
      },
    ]
  })
}

# ---------------------------------------------------------------------------
# SSM Parameter Store: yalnız secret OLMAYAN config Terraform'da.
# Secret'lar (POSTGRES_PASSWORD, ADMIN_PASSWORD, SESSION_SECRET, GEMINI_API_KEY)
# aynı prefix altında SecureString olarak elle oluşturulur; state'e girmez.
# ---------------------------------------------------------------------------

resource "aws_ssm_parameter" "domain" {
  count = var.domain_name != "" ? 1 : 0

  name  = "${local.ssm_parameter_prefix}/DOMAIN"
  type  = "String"
  value = var.domain_name
}

resource "aws_ssm_parameter" "letsencrypt_email" {
  count = var.letsencrypt_email != "" ? 1 : 0

  name  = "${local.ssm_parameter_prefix}/LETSENCRYPT_EMAIL"
  type  = "String"
  value = var.letsencrypt_email
}

# ---------------------------------------------------------------------------
# Veri diski için günlük EBS snapshot (instance dışı yedek katmanı)
# ---------------------------------------------------------------------------

resource "aws_dlm_lifecycle_policy" "data" {
  count = var.enable_data_volume_snapshots ? 1 : 0

  description        = "${local.name_prefix} data volume daily snapshots"
  execution_role_arn = aws_iam_role.dlm[0].arn
  state              = "ENABLED"

  policy_details {
    resource_types = ["VOLUME"]

    target_tags = {
      DlmSnapshot = local.data_volume_snapshot_tag
    }

    schedule {
      name      = "daily"
      copy_tags = true

      create_rule {
        interval      = 24
        interval_unit = "HOURS"
        times         = ["00:30"]
      }

      retain_rule {
        count = var.data_volume_snapshot_retain_count
      }

      tags_to_add = {
        SnapshotCreator = "dlm"
      }
    }
  }
}

# ---------------------------------------------------------------------------
# Bütçe uyarısı (hesap geneli)
# ---------------------------------------------------------------------------

resource "aws_budgets_budget" "monthly" {
  count = length(var.budget_alert_emails) > 0 ? 1 : 0

  name         = "${local.name_prefix}-monthly"
  budget_type  = "COST"
  limit_amount = tostring(var.budget_monthly_limit_usd)
  limit_unit   = "USD"
  time_unit    = "MONTHLY"

  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 80
    threshold_type             = "PERCENTAGE"
    notification_type          = "ACTUAL"
    subscriber_email_addresses = var.budget_alert_emails
  }

  notification {
    comparison_operator        = "GREATER_THAN"
    threshold                  = 100
    threshold_type             = "PERCENTAGE"
    notification_type          = "FORECASTED"
    subscriber_email_addresses = var.budget_alert_emails
  }
}
