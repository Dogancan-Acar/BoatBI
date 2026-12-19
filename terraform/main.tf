locals {
  name_prefix = "${var.project_name}-${var.environment}"

  use_existing_vpc = var.existing_vpc_id != ""

  vpc_id    = local.use_existing_vpc ? var.existing_vpc_id : aws_vpc.main[0].id
  subnet_id = local.use_existing_vpc ? var.existing_subnet_id : aws_subnet.public[0].id
  subnet_az = local.use_existing_vpc ? data.aws_subnet.existing[0].availability_zone : aws_subnet.public[0].availability_zone

  ami_id = var.ami_id != "" ? var.ami_id : data.aws_ami.al2023.id

  app_dir  = "/opt/${var.project_name}"
  data_dir = "/srv/${var.project_name}"
}

data "aws_availability_zones" "available" {
  state = "available"
}

# Güncel Amazon Linux 2023 AMI'si (SSM yerine EC2 API'si ile bulunur).
data "aws_ami" "al2023" {
  most_recent = true
  owners      = ["amazon"]

  filter {
    name   = "name"
    values = ["al2023-ami-2023.*-kernel-*-${var.instance_architecture}"]
  }

  filter {
    name   = "architecture"
    values = [var.instance_architecture]
  }

  filter {
    name   = "virtualization-type"
    values = ["hvm"]
  }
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
# Security Group: 80/443 herkese açık; SSH (22) yalnız ssh_allowed_cidrs.
# DB (5432) ve backend (8080) dışarıya hiç açılmaz.
# ---------------------------------------------------------------------------

resource "aws_security_group" "app" {
  name        = "${local.name_prefix}-app"
  description = "Public HTTP/HTTPS and restricted SSH for ${local.name_prefix}"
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
  description       = "SSH (yalniz onayli IP)"
  ip_protocol       = "tcp"
  from_port         = 22
  to_port           = 22
  cidr_ipv4         = each.value
}

# GitHub Actions runner'ları sabit IP kullanmaz; CD için 22 herkese açılabilir.
# Güvenlik sshd tarafında: yalnız anahtar, yalnız ec2-user, en fazla 3 deneme.
resource "aws_vpc_security_group_ingress_rule" "ssh_public" {
  count = var.ssh_public_access ? 1 : 0

  security_group_id = aws_security_group.app.id
  description       = "SSH (herkese acik, yalniz anahtarla giris - GitHub Actions CD)"
  ip_protocol       = "tcp"
  from_port         = 22
  to_port           = 22
  cidr_ipv4         = "0.0.0.0/0"
}

resource "aws_vpc_security_group_egress_rule" "all" {
  security_group_id = aws_security_group.app.id
  description       = "Lets Encrypt, Gemini API, Docker Hub ve paket depolari"
  ip_protocol       = "-1"
  cidr_ipv4         = "0.0.0.0/0"
}

# ---------------------------------------------------------------------------
# SSH key pair: yalnız açık anahtar AWS'ye gider; özel anahtar yerelde kalır.
# ---------------------------------------------------------------------------

resource "aws_key_pair" "deploy" {
  key_name   = "${local.name_prefix}-deploy"
  public_key = trimspace(file(pathexpand(var.ssh_public_key_path)))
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
    Name = "${local.name_prefix}-data"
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
  key_name               = aws_key_pair.deploy.key_name

  associate_public_ip_address = true
  disable_api_termination     = var.enable_termination_protection
  monitoring                  = false
  ebs_optimized               = true

  metadata_options {
    http_endpoint               = "enabled"
    http_tokens                 = "required"
    http_put_response_hop_limit = 1 # Container'lar IMDS'e erişemez.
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
    project_name           = var.project_name
    app_dir                = local.app_dir
    data_dir               = local.data_dir
    data_volume_id         = aws_ebs_volume.data.id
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

# Sabit IP: alan adının (boatbi.space) A kaydı buna yönlendirilir; basılı QR'lar
# sunucu yeniden başlatılsa da çalışmaya devam eder.
resource "aws_eip" "app" {
  count = var.create_eip ? 1 : 0

  domain   = "vpc"
  instance = aws_instance.app.id

  tags = {
    Name = "${local.name_prefix}-eip"
  }
}

# ---------------------------------------------------------------------------
# Bütçe uyarısı (hesap geneli). E-posta verilmezse oluşturulmaz.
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
