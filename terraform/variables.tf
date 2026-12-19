# ---------------------------------------------------------------------------
# Genel
# ---------------------------------------------------------------------------

variable "aws_region" {
  description = "Kaynakların oluşturulacağı AWS bölgesi (hesabın organizasyon kuralı yalnız eu-north-1'e izin veriyor)."
  type        = string
  default     = "eu-north-1"
}

variable "project_name" {
  description = "Kaynak adlarında kullanılan kısa proje adı (küçük harf, rakam, tire)."
  type        = string
  default     = "tekneturu"

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,30}$", var.project_name))
    error_message = "project_name küçük harfle başlamalı; yalnız küçük harf, rakam ve tire içermeli."
  }
}

variable "environment" {
  description = "Ortam adı (ör. prod, demo)."
  type        = string
  default     = "prod"

  validation {
    condition     = can(regex("^[a-z][a-z0-9-]{1,15}$", var.environment))
    error_message = "environment yalnız küçük harf, rakam ve tire içermeli."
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
  description = "SSH (22) izinli CIDR listesi, ör. [\"203.0.113.10/32\"]. Boşsa SSH kapalıdır."
  type        = list(string)
  default     = []

  validation {
    condition     = alltrue([for c in var.ssh_allowed_cidrs : can(cidrhost(c, 0)) && c != "0.0.0.0/0"])
    error_message = "ssh_allowed_cidrs geçerli CIDR olmalı ve 0.0.0.0/0 (herkese açık SSH) olamaz."
  }
}

variable "ssh_public_access" {
  description = "SSH'ı (22) tüm internete aç. GitHub Actions CD'si değişken IP'lerden bağlandığı için gerekir; giriş yalnız anahtarla (sshd'de parola, root ve diğer kullanıcılar kapalı)."
  type        = bool
  default     = false
}

variable "ssh_public_key_path" {
  description = "EC2 key pair için yerel SSH açık anahtar dosyası (özel anahtar AWS'ye gönderilmez)."
  type        = string
  default     = "~/.ssh/boatbi.pub"
}

variable "create_eip" {
  description = "Sabit public IPv4 için Elastic IP. Alan adı ve basılı QR'lar için gerekli; saatlik ücretlidir."
  type        = bool
  default     = true
}

# ---------------------------------------------------------------------------
# EC2 ve diskler
# ---------------------------------------------------------------------------

variable "instance_type" {
  description = "EC2 instance tipi (ücretsiz plana uygun: t4g.small, t3.small, t4g.micro, t3.micro ...)."
  type        = string
  default     = "t4g.small"
}

variable "instance_architecture" {
  description = "AMI ve imaj mimarisi: arm64 (t4g.*) veya x86_64 (t3.*). scripts/ship.sh IMAGE_PLATFORM ile uyumlu olmalı."
  type        = string
  default     = "arm64"

  validation {
    condition     = contains(["x86_64", "arm64"], var.instance_architecture)
    error_message = "instance_architecture x86_64 veya arm64 olmalı."
  }
}

variable "ami_id" {
  description = "Özel AMI ID'si. Boşsa güncel Amazon Linux 2023 AMI'si kullanılır."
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
  default     = 10
}

variable "enable_termination_protection" {
  description = "EC2 API termination protection."
  type        = bool
  default     = true
}

variable "docker_compose_version" {
  description = "EC2'ye kurulacak Docker Compose v2 plugin sürümü (GitHub release etiketi). Kurulumda sha256 doğrulanır."
  type        = string
  default     = "v2.36.0"
}

# ---------------------------------------------------------------------------
# Uygulama
# ---------------------------------------------------------------------------

variable "domain_name" {
  description = "Uygulamanın public hostname'i (ör. boatbi.space). DNS A kaydı alan adı sağlayıcısında elle girilir."
  type        = string
  default     = ""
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
