terraform {
  required_version = ">= 1.6.0"

  required_providers {
    aws = {
      source  = "hashicorp/aws"
      version = ">= 5.70.0, < 7.0.0"
    }
  }

  # State varsayılan olarak yereldir ve git'e girmez (.gitignore).
  # Remote state istenirse S3 bucket + kilit kullanıcı tarafından ayrı bootstrap
  # edilir ve `terraform init -backend-config=...` ile bir backend_override.tf
  # üzerinden bağlanır. Bu dosyaya hesap/bucket bilgisi yazılmaz.
}
