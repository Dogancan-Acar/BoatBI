locals {
  public_ip = var.create_eip ? aws_eip.app[0].public_ip : aws_instance.app.public_ip
}

output "instance_id" {
  description = "EC2 instance ID'si."
  value       = aws_instance.app.id
}

output "public_ip" {
  description = "Sunucunun public IPv4 adresi (create_eip=true ise sabit Elastic IP)."
  value       = local.public_ip
}

output "data_volume_id" {
  description = "PostgreSQL verisini tutan kalıcı EBS diskinin ID'si."
  value       = aws_ebs_volume.data.id
}

output "ssh_command" {
  description = "Sunucuya bağlanma komutu."
  value       = "ssh -i ${trimsuffix(pathexpand(var.ssh_public_key_path), ".pub")} ec2-user@${local.public_ip}"
}

output "dns_record_hint" {
  description = "Alan adı sağlayıcısında (ör. GoDaddy) girilecek DNS kaydı."
  value       = var.domain_name != "" ? "A kaydı: ${var.domain_name} (Host: @) -> ${local.public_ip}" : "domain_name verilmedi"
}
