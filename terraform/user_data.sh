#!/bin/bash
# Terraform templatefile ile işlenir. Secret/token İÇERMEZ.
# Görev: Docker + Compose v2 kurulumu, kalıcı veri diskinin bağlanması ve uygulama
# dizinlerinin hazırlanması. Uygulama deployment'ı yerelden SSH ile yapılır:
# scripts/ship.sh (imajları gönderir) -> sunucuda scripts/deploy.sh.
set -euo pipefail
exec > >(tee -a /var/log/${project_name}-user-data.log) 2>&1

echo "[user-data] başlangıç: $(date -u +%FT%TZ)"

APP_DIR="${app_dir}"
DATA_DIR="${data_dir}"
COMPOSE_VERSION="${docker_compose_version}"
DATA_DEVICE_ID="/dev/disk/by-id/nvme-Amazon_Elastic_Block_Store_${replace(data_volume_id, "-", "")}"

# --- Paketler -----------------------------------------------------------------
dnf install -y docker jq tar gzip xfsprogs util-linux

# --- Docker -------------------------------------------------------------------
install -d -m 0755 /etc/docker
cat > /etc/docker/daemon.json <<'JSON'
{
  "log-driver": "json-file",
  "log-opts": { "max-size": "10m", "max-file": "5" },
  "live-restore": true
}
JSON
systemctl enable --now docker

# --- Docker Compose v2 plugin (sha256 doğrulamalı) ------------------------------
case "$(uname -m)" in
  x86_64) COMPOSE_ARCH=x86_64 ;;
  aarch64) COMPOSE_ARCH=aarch64 ;;
  *) echo "Desteklenmeyen mimari: $(uname -m)" >&2; exit 1 ;;
esac
COMPOSE_URL="https://github.com/docker/compose/releases/download/$COMPOSE_VERSION/docker-compose-linux-$COMPOSE_ARCH"
TMP_DIR="$(mktemp -d)"
curl -fsSL --retry 5 -o "$TMP_DIR/docker-compose" "$COMPOSE_URL"
curl -fsSL --retry 5 -o "$TMP_DIR/docker-compose.sha256" "$COMPOSE_URL.sha256"
EXPECTED_SHA="$(awk '{print $1}' "$TMP_DIR/docker-compose.sha256")"
ACTUAL_SHA="$(sha256sum "$TMP_DIR/docker-compose" | awk '{print $1}')"
if [ -z "$EXPECTED_SHA" ] || [ "$EXPECTED_SHA" != "$ACTUAL_SHA" ]; then
  echo "Docker Compose sha256 doğrulaması başarısız" >&2
  exit 1
fi
install -d -m 0755 /usr/local/lib/docker/cli-plugins
install -m 0755 "$TMP_DIR/docker-compose" /usr/local/lib/docker/cli-plugins/docker-compose
rm -rf "$TMP_DIR"
docker compose version

# --- SSH sıkılaştırma: yalnız anahtarla ve yalnız ec2-user ile giriş -------------------
cat > /etc/ssh/sshd_config.d/10-boatbi.conf <<'SSHD'
PasswordAuthentication no
KbdInteractiveAuthentication no
PermitRootLogin no
PermitEmptyPasswords no
MaxAuthTries 3
LoginGraceTime 30
X11Forwarding no
AllowUsers ec2-user
SSHD
chmod 600 /etc/ssh/sshd_config.d/10-boatbi.conf
sshd -t && systemctl reload sshd

# --- Swap (küçük instance'larda build/peak bellek için) ---------------------------
if ! swapon --show | grep -q '/swapfile'; then
  if [ ! -f /swapfile ]; then
    dd if=/dev/zero of=/swapfile bs=1M count=1024 status=none
    chmod 600 /swapfile
    mkswap /swapfile
  fi
  swapon /swapfile
  grep -q '^/swapfile ' /etc/fstab || echo '/swapfile none swap sw 0 0' >> /etc/fstab
fi

# --- Kalıcı veri diski ----------------------------------------------------------
# Volume attachment instance oluştuktan sonra yapılır; cihazın görünmesini bekle.
DEVICE=""
for _ in $(seq 1 120); do
  for candidate in "$DATA_DEVICE_ID" /dev/sdf /dev/xvdf; do
    if [ -b "$candidate" ]; then
      DEVICE="$(readlink -f "$candidate")"
      break 2
    fi
  done
  sleep 5
done
if [ -z "$DEVICE" ]; then
  echo "Veri diski bulunamadı (${data_volume_id})" >&2
  exit 1
fi

# Dosya sistemi yoksa oluştur; varsa (instance yeniden yaratıldıysa) ASLA biçimlendirme.
if ! blkid "$DEVICE" >/dev/null 2>&1; then
  # XFS etiketi en fazla 12 karakter olabilir.
  mkfs.xfs -L "$(printf %.12s "${project_name}")" "$DEVICE"
fi
DATA_UUID="$(blkid -s UUID -o value "$DEVICE")"
install -d -m 0755 "$DATA_DIR"
if ! grep -q "UUID=$DATA_UUID" /etc/fstab; then
  echo "UUID=$DATA_UUID $DATA_DIR xfs defaults,nofail,x-systemd.device-timeout=60 0 2" >> /etc/fstab
fi
systemctl daemon-reload
mountpoint -q "$DATA_DIR" || mount "$DATA_DIR"
mountpoint -q "$DATA_DIR"

install -d -m 0700 "$DATA_DIR/postgres" "$DATA_DIR/backups" "$DATA_DIR/letsencrypt"
install -d -m 0755 "$DATA_DIR/acme-webroot"

# --- Uygulama dizinleri ve host config (secret değil) --------------------------------
install -d -m 0750 "$APP_DIR" "$APP_DIR/releases" "$APP_DIR/shared"
install -d -m 0755 /etc/${project_name}
cat > /etc/${project_name}/host.env <<EOF
APP_DIR=$APP_DIR
DATA_DIR=$DATA_DIR
COMPOSE_PROJECT_NAME=${project_name}
EOF
chmod 0644 /etc/${project_name}/host.env

echo "[user-data] tamamlandı: $(date -u +%FT%TZ)"
