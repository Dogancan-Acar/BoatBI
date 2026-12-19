# Terraform >= 1.7. Yerel plan, AWS hesabı veya kimlik bilgisi kullanmaz.
mock_provider "aws" {
  mock_data "aws_availability_zones" {
    defaults = { names = ["eu-north-1a"] }
  }
  mock_data "aws_ami" {
    defaults = { id = "ami-0123456789abcdef0" }
  }
}

variables {
  ssh_public_key_path = "./tests/fixtures/test_key.pub"
  domain_name         = "boatbi.space"
}

run "local_defaults" {
  command = plan
  # Yerel terraform.tfvars (gerçek IP) test sonucunu etkilemesin.
  variables {
    ssh_allowed_cidrs = []
    ssh_public_access = false
  }
  assert {
    condition     = length(aws_vpc_security_group_ingress_rule.ssh) == 0 && length(aws_vpc_security_group_ingress_rule.ssh_public) == 0 && aws_vpc_security_group_ingress_rule.http.to_port == 80 && aws_vpc_security_group_ingress_rule.https.to_port == 443
    error_message = "Varsayılan ağ kurallarını kontrol edin (SSH varsayılan kapalı)."
  }
  assert {
    condition     = aws_ebs_volume.data.encrypted && aws_instance.app.disable_api_termination
    error_message = "Veri diski şifrelenmeli ve EC2 sonlandırma koruması açık olmalı."
  }
  assert {
    condition     = aws_instance.app.instance_type == "t4g.small" && length(aws_eip.app) == 1
    error_message = "Varsayılan instance t4g.small olmalı ve sabit IP oluşturulmalı."
  }
}

run "ssh_only_from_allowed_ip" {
  command = plan
  variables {
    ssh_public_access = false
    ssh_allowed_cidrs = ["203.0.113.10/32"]
  }
  assert {
    condition     = length(aws_vpc_security_group_ingress_rule.ssh_public) == 0 && length(aws_vpc_security_group_ingress_rule.ssh) == 1 && aws_vpc_security_group_ingress_rule.ssh["203.0.113.10/32"].cidr_ipv4 == "203.0.113.10/32"
    error_message = "SSH yalnız izin verilen IP'den açılmalı."
  }
}

run "reject_open_ssh" {
  command = plan
  variables {
    ssh_allowed_cidrs = ["0.0.0.0/0"]
  }
  expect_failures = [var.ssh_allowed_cidrs]
}

run "ssh_public_for_ci" {
  command = plan
  variables {
    ssh_public_access = true
  }
  assert {
    condition     = length(aws_vpc_security_group_ingress_rule.ssh_public) == 1 && aws_vpc_security_group_ingress_rule.ssh_public[0].cidr_ipv4 == "0.0.0.0/0"
    error_message = "ssh_public_access=true iken 22 herkese açılmalı."
  }
}
