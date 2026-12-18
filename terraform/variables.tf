# ---------------------------------------------------------------------------
# Genel
# ---------------------------------------------------------------------------

variable "aws_region" {
  description = "Kaynakların oluşturulacağı AWS bölgesi."
  type        = string
  default     = "eu-central-1"
}

variable "project_name" {
  description = "Kaynak adlarında kullanılan kısa proje adı (küçük harf, rakam, tire)."
  type        = string
  default     = "tekneturu"

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,30}$", var.project_name))
    error_message = "project_name küçük harfle başlamalı; yalnız küçük harf, rakam ve tire içermeli (2-31 karakter)."
  }
}

variable "environment" {
  description = "Ortam adı (ör. prod, demo)."
  type        = string
  default     = "prod"

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,15}$", var.environment))
    error_message = "environment küçük harf, rakam ve tire içermeli (2-16 karakter)."
  }
}

variable "extra_tags" {
  description = "Tüm kaynaklara eklenecek ek etiketler."
  type        = map(string)
  default     = {}
}

# ---------------------------------------------------------------------------
# Ağ
# ---------------------------------------------------------------------------

variable "existing_vpc_id" {
  description = "Mevcut bir VPC kullanılacaksa ID'si. Boşsa yeni VPC + public subnet + IGW oluşturulur."
  type        = string
  default     = ""
}

variable "existing_subnet_id" {
  description = "existing_vpc_id verildiyse, EC2'nin yerleşeceği public subnet ID'si (IGW route'u olmalı)."
  type        = string
  default     = ""
}

variable "vpc_cidr" {
  description = "Yeni VPC oluşturulursa CIDR bloğu."
  type        = string
  default     = "10.42.0.0/16"
}

variable "public_subnet_cidr" {
  description = "Yeni VPC oluşturulursa public subnet CIDR bloğu."
  type        = string
  default     = "10.42.1.0/24"
}

variable "availability_zone" {
  description = "Yeni subnet için AZ. Boşsa bölgedeki ilk uygun AZ seçilir."
  type        = string
  default     = ""
}

variable "ssh_allowed_cidrs" {
  description = "SSH (22) izinli CIDR listesi. Varsayılan boş: SSH kapalı, yönetim SSM Session Manager ile."
  type        = list(string)
  default     = []
}

variable "ssh_key_name" {
  description = "İsteğe bağlı EC2 key pair adı. Yalnız SSH gerçekten gerekiyorsa verin."
  type        = string
  default     = ""
}

variable "create_eip" {
  description = "Sabit public IPv4 için Elastic IP oluştur. Public IPv4 saatlik ücretlidir; onaylanmadan açmayın."
  type        = bool
  default     = false
}

# ---------------------------------------------------------------------------
# EC2 / EBS
# ---------------------------------------------------------------------------

variable "instance_type" {
  description = "EC2 instance tipi. Bölgede/AZ'de erişilebilirliği ve maliyeti doğrulayın."
  type        = string
  default     = "t3.small"
}

variable "instance_architecture" {
  description = "AMI ve imaj mimarisi: x86_64 (t3.*) veya arm64 (t4g.*). CD IMAGE_PLATFORM ile uyumlu olmalı."
  type        = string
  default     = "x86_64"

  validation {
    condition     = contains(["x86_64", "arm64"], var.instance_architecture)
    error_message = "instance_architecture x86_64 veya arm64 olmalı."
  }
}

variable "ami_id" {
  description = "Özel AMI ID'si. Boşsa güncel Amazon Linux 2023 AMI'si SSM public parametresinden okunur."
  type        = string
  default     = ""
}

variable "cpu_credits" {
  description = "Burstable (t*) instance'lar için CPU kredi modu. 'standard' beklenmedik unlimited ücretlerini önler."
  type        = string
  default     = "standard"

  validation {
    condition     = contains(["standard", "unlimited"], var.cpu_credits)
    error_message = "cpu_credits standard veya unlimited olmalı."
  }
}

variable "root_volume_size_gb" {
  description = "Kök gp3 disk boyutu (GB). Docker imajları burada tutulur."
  type        = number
  default     = 20
}

variable "data_volume_size_gb" {
  description = "PostgreSQL verisi, sertifikalar ve yedekler için ayrı kalıcı gp3 disk boyutu (GB)."
  type        = number
  default     = 20
}

variable "enable_termination_protection" {
  description = "EC2 API termination protection."
  type        = bool
  default     = true
}

variable "enable_data_volume_snapshots" {
  description = "Veri diski için günlük EBS snapshot (Data Lifecycle Manager). Snapshot depolaması ücretlidir."
  type        = bool
  default     = true
}

variable "data_volume_snapshot_retain_count" {
  description = "Saklanacak günlük snapshot sayısı."
  type        = number
  default     = 7
}

variable "docker_compose_version" {
  description = "EC2'ye kurulacak Docker Compose v2 plugin sürümü (GitHub release etiketi). Kurulumda sha256 doğrulanır."
  type        = string
  default     = "v2.36.0"
}

# ---------------------------------------------------------------------------
# Uygulama / domain
# ---------------------------------------------------------------------------

variable "domain_name" {
  description = "Uygulamanın public hostname'i (ör. tekne.example.com). DNS kaydı mevcut sağlayıcıda elle oluşturulur."
  type        = string
  default     = ""
}

variable "letsencrypt_email" {
  description = "Let's Encrypt hesap/expire bildirim e-postası (isteğe bağlı)."
  type        = string
  default     = ""
}

variable "ssm_parameter_prefix" {
  description = "Uygulama secret/config parametrelerinin SSM Parameter Store yolu. Boşsa /<project>/<environment>."
  type        = string
  default     = ""
}

# ---------------------------------------------------------------------------
# ECR
# ---------------------------------------------------------------------------

variable "ecr_keep_image_count" {
  description = "Her ECR reposunda rollback için saklanacak en son imaj sayısı."
  type        = number
  default     = 20
}

variable "ecr_untagged_expire_days" {
  description = "Etiketsiz imajların silinmesine kadar geçecek gün."
  type        = number
  default     = 7
}

# ---------------------------------------------------------------------------
# GitHub Actions OIDC
# ---------------------------------------------------------------------------

variable "github_repository" {
  description = "Deploy etmeye yetkili GitHub repo'su, 'owner/repo' biçiminde."
  type        = string

  validation {
    condition     = can(regex("^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$", var.github_repository))
    error_message = "github_repository 'owner/repo' biçiminde olmalı."
  }
}

variable "github_deploy_branch" {
  description = "Deploy rolünü assume edebilecek tek branch."
  type        = string
  default     = "main"
}

variable "create_github_oidc_provider" {
  description = "Hesapta GitHub OIDC provider yoksa oluştur. Varsa false yapın; mevcut provider kullanılır."
  type        = bool
  default     = true
}

# ---------------------------------------------------------------------------
# Maliyet
# ---------------------------------------------------------------------------

variable "budget_monthly_limit_usd" {
  description = "Aylık AWS bütçe uyarı limiti (USD)."
  type        = number
  default     = 20
}

variable "budget_alert_emails" {
  description = "Bütçe uyarısı gönderilecek e-postalar. Boşsa bütçe oluşturulmaz."
  type        = list(string)
  default     = []
}
