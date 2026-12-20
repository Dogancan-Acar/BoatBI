#!/usr/bin/env bash
# Yerelden (Mac) EC2'ye SSH ile production deployment.
#
# Kullanım:
#   scripts/ship.sh [--init] [--seed] [--host IP]
#
#   --init   İlk kurulum: sunucuda secrets.env'i rastgele şifrelerle oluşturur (varsa korur).
#            GEMINI_API_KEY / GEMINI_MODEL yerel .env'den SSH stdin'i ile aktarılır.
#            Yeni panel şifreleri yalnız ilk oluşturmada ~/.boatbi/prod-credentials.txt'e (0600) yazılır.
#   --seed   Deploy sonrası demo verisini yükler (tekrar çalıştırılabilir; mevcut kayıtları silmez).
#   --host   Sunucu adresi. Boşsa `terraform output public_ip` kullanılır.
#
# Ortam: SSH_KEY (~/.ssh/boatbi), SSH_USER (ec2-user), DOMAIN (boatbi.space),
#        LETSENCRYPT_EMAIL (boş), IMAGE_PLATFORM (linux/arm64), PROJECT (tekneturu)
#
# Akış: commit SHA etiketiyle backend/frontend imajlarını yerelde derler, `docker save`
# ile SSH üzerinden sunucuya yükler, release paketini (compose.prod.yaml, nginx, scripts)
# kopyalar ve sunucuda `deploy.sh deploy` çalıştırır (yedek, migration, TLS, smoke, rollback).
set -euo pipefail

cd "$(dirname "$0")/.."

init=false seed=false host=""
while (($#)); do
  case "$1" in
    --init) init=true; shift ;;
    --seed) seed=true; shift ;;
    --host) host="${2:-}"; shift 2 ;;
    -h | --help) sed -n '2,19p' "$0" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Bilinmeyen argüman: $1" >&2; exit 2 ;;
  esac
done

SSH_KEY="${SSH_KEY:-$HOME/.ssh/boatbi}"
SSH_USER="${SSH_USER:-ec2-user}"
DOMAIN="${DOMAIN:-boatbi.space}"
LETSENCRYPT_EMAIL="${LETSENCRYPT_EMAIL:-}"
IMAGE_PLATFORM="${IMAGE_PLATFORM:-linux/arm64}"
PROJECT="${PROJECT:-tekneturu}"
APP_DIR="/opt/$PROJECT"

log() { printf '[ship] %s\n' "$*"; }
die() { printf '[ship] HATA: %s\n' "$*" >&2; exit 1; }

[[ -f "$SSH_KEY" ]] || die "SSH anahtarı yok: $SSH_KEY"
if [[ -z "$host" ]]; then
  host="$(terraform -chdir=terraform output -raw public_ip 2>/dev/null)" || die "--host verin ya da terraform apply çalıştırın"
fi

# Yalnız commit edilmiş kod yayınlanır: release etiketi = commit SHA.
git diff --quiet && git diff --cached --quiet || die "Commit edilmemiş değişiklik var; önce commit edin"
sha="$(git rev-parse --short=12 HEAD)"
backend_image="$PROJECT-backend:$sha"
frontend_image="$PROJECT-frontend:$sha"
release_dir="$APP_DIR/releases/$sha"

ssh_opts=(-i "$SSH_KEY" -o IdentitiesOnly=yes -o ServerAliveInterval=30 -o ServerAliveCountMax=4)
if [[ "${GITHUB_ACTIONS:-}" == true ]]; then
  [[ -s "${SSH_KNOWN_HOSTS:-}" ]] || die "SSH sunucu anahtarı eksik"
  ssh_opts+=(-o BatchMode=yes -o StrictHostKeyChecking=yes -o "UserKnownHostsFile=$SSH_KNOWN_HOSTS")
else
  ssh_opts+=(-o StrictHostKeyChecking=accept-new)
fi
remote() { ssh "${ssh_opts[@]}" "$SSH_USER@$host" "$@"; }

log "Sunucu: $host · release: $sha · platform: $IMAGE_PLATFORM"
remote 'sudo docker info >/dev/null' || die "Sunucuda Docker hazır değil (user_data tamamlandı mı?)"

log "İmajlar derleniyor"
docker build --platform "$IMAGE_PLATFORM" -t "$backend_image" backend
docker build --platform "$IMAGE_PLATFORM" -t "$frontend_image" frontend

log "İmajlar sunucuya gönderiliyor"
docker save "$backend_image" "$frontend_image" | gzip -1 | remote 'gunzip | sudo docker load'

log "Release paketi kopyalanıyor"
tar -czf - compose.prod.yaml nginx/prod.conf scripts/deploy.sh scripts/backup.sh \
  | remote "sudo install -d -m 0750 '$release_dir' && sudo tar -xzf - -C '$release_dir'"

if [[ "$init" == true ]]; then
  log "secrets.env hazırlanıyor"
  email_args=()
  [[ -n "$LETSENCRYPT_EMAIL" ]] && email_args=(--email "$LETSENCRYPT_EMAIL")
  # Gemini ayarları argüman değil stdin ile gider (süreç listesinde ve kabuk geçmişinde görünmez).
  out="$({ grep -E '^GEMINI_(API_KEY|MODEL)=' .env 2>/dev/null || true; } \
    | remote "sudo bash '$release_dir/scripts/deploy.sh' init-secrets --domain '$DOMAIN' ${email_args[*]:+${email_args[*]}} --stdin")"
  printf '%s\n' "$out" | grep -v '^BOATBI_CREDENTIALS' || true
  if creds="$(printf '%s\n' "$out" | grep '^BOATBI_CREDENTIALS')"; then
    read -r _ u1 p1 u2 p2 <<<"$creds"
    install -d -m 0700 "$HOME/.boatbi"
    umask 077
    printf 'Boat BI canlı panel girişleri (https://%s/admin/login)\n%s / %s\n%s / %s\n' \
      "$DOMAIN" "$u1" "$p1" "$u2" "$p2" >"$HOME/.boatbi/prod-credentials.txt"
    log "Panel şifreleri kaydedildi: ~/.boatbi/prod-credentials.txt"
  fi
fi

log "Deploy başlıyor"
remote "sudo bash '$release_dir/scripts/deploy.sh' deploy --release '$sha' --backend-image '$backend_image' --frontend-image '$frontend_image'"

active="$(remote "sudo readlink '$APP_DIR/current'")"
[[ "$active" == "$release_dir" ]] || die "Beklenen sürüm $sha etkinleşmedi"
log "Aktif sürüm doğrulandı: $sha"

if [[ "$seed" == true ]]; then
  log "Demo verisi yükleniyor"
  remote "sudo bash '$APP_DIR/current/scripts/deploy.sh' seed"
fi

log "Tamam: https://$DOMAIN"
