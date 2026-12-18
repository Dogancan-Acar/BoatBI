output "instance_id" {
  description = "Uygulama EC2 instance ID'si (GitHub variable: EC2_INSTANCE_ID)."
  value       = aws_instance.app.id
}

output "public_ip" {
  description = "Public IPv4. EIP yoksa stop/start sonrası değişebilir; DNS kaydını güncelleyin."
  value       = var.create_eip ? aws_eip.app[0].public_ip : aws_instance.app.public_ip
}

output "public_dns" {
  description = "EC2 public DNS adı."
  value       = var.create_eip ? aws_eip.app[0].public_dns : aws_instance.app.public_dns
}

output "data_volume_id" {
  description = "PostgreSQL verisini tutan kalıcı EBS diski."
  value       = aws_ebs_volume.data.id
}

output "ecr_registry" {
  description = "ECR registry host'u."
  value       = split("/", aws_ecr_repository.app["backend"].repository_url)[0]
}

output "ecr_backend_repository_url" {
  description = "Backend (Go) imaj deposu URI'si."
  value       = aws_ecr_repository.app["backend"].repository_url
}

output "ecr_frontend_repository_url" {
  description = "Frontend (Nginx + React) imaj deposu URI'si."
  value       = aws_ecr_repository.app["frontend"].repository_url
}

output "ecr_release_repository_url" {
  description = "Release paketi (compose/nginx/script) deposu URI'si."
  value       = aws_ecr_repository.app["release"].repository_url
}

output "github_deploy_role_arn" {
  description = "GitHub Actions'ın OIDC ile assume edeceği rol (GitHub variable: AWS_DEPLOY_ROLE_ARN)."
  value       = aws_iam_role.github_deploy.arn
}

output "ssm_parameter_prefix" {
  description = "Uygulama secret/config parametrelerinin SSM yolu."
  value       = local.ssm_parameter_prefix
}

output "dns_record_hint" {
  description = "Mevcut DNS sağlayıcısında elle oluşturulacak kayıt."
  value       = var.domain_name != "" ? "A ${var.domain_name} -> ${var.create_eip ? aws_eip.app[0].public_ip : aws_instance.app.public_ip}" : "domain_name ayarlanmadı"
}

output "github_actions_variables" {
  description = "GitHub repo Settings > Variables altına girilecek (secret olmayan) değerler."
  value = {
    AWS_REGION              = var.aws_region
    AWS_DEPLOY_ROLE_ARN     = aws_iam_role.github_deploy.arn
    EC2_INSTANCE_ID         = aws_instance.app.id
    ECR_BACKEND_REPOSITORY  = aws_ecr_repository.app["backend"].name
    ECR_FRONTEND_REPOSITORY = aws_ecr_repository.app["frontend"].name
    ECR_RELEASE_REPOSITORY  = aws_ecr_repository.app["release"].name
    IMAGE_PLATFORM          = var.instance_architecture == "arm64" ? "linux/arm64" : "linux/amd64"
    APP_URL                 = var.domain_name != "" ? "https://${var.domain_name}" : ""
  }
}
