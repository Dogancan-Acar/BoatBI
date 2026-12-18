# Terraform >= 1.7. Yerel plan, AWS hesabı veya kimlik bilgisi kullanmaz.
mock_provider "aws" {
  mock_data "aws_caller_identity" {
    defaults = { account_id = "123456789012" }
  }
  mock_data "aws_partition" {
    defaults = { partition = "aws" }
  }
  mock_data "aws_availability_zones" {
    defaults = { names = ["eu-central-1a"] }
  }
  mock_data "aws_ssm_parameter" {
    defaults = { value = "ami-0123456789abcdef0" }
  }
  mock_data "aws_iam_policy_document" {
    defaults = { json = "{\"Version\":\"2012-10-17\",\"Statement\":[]}" }
  }
}

run "local_defaults" {
  command = plan
  variables {
    github_repository = "example/pruva"
  }
  assert {
    condition     = length(aws_vpc_security_group_ingress_rule.ssh) == 0 && aws_vpc_security_group_ingress_rule.http.to_port == 80 && aws_vpc_security_group_ingress_rule.https.to_port == 443
    error_message = "Varsayılan ağ kurallarını kontrol edin."
  }
  assert {
    condition     = aws_ebs_volume.data.encrypted && aws_instance.app.disable_api_termination
    error_message = "Veri diski şifrelenmeli ve EC2 sonlandırma koruması açık olmalı."
  }
  assert {
    condition     = alltrue([for repo in aws_ecr_repository.app : repo.image_tag_mutability == "IMMUTABLE"])
    error_message = "Yayın etiketleri değiştirilemez olmalı."
  }
}
