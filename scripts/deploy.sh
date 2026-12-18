#!/usr/bin/env bash
# EC2 üzerinde production deployment, rollback ve bakım komutları.
# GitHub Actions CD tarafından SSM Run Command ile root olarak çalıştırılır;
# manuel kullanım SSM Session Manager üzerinden aynı komutlarla yapılır.
#
# Kullanım:
#   deploy.sh deploy --release SHA --backend-image REF@sha256:.. --frontend-image REF@sha256:..
#   deploy.sh rollback      bir önceki başarılı release'e döner (migration'lar geri alınmaz)
#   deploy.sh seed          demo/sentetik seed'i AÇIKÇA çalıştırır (deploy'da otomatik çalışmaz)
#   deploy.sh renew-cert    Let's Encrypt yenileme + nginx reload (systemd timer kullanır)
#   deploy.sh status        aktif release ve container durumları
#
# Dizinler (Terraform user_data hazırlar, /etc/tekneturu/host.env):
#   $APP_DIR/releases/<sha>/   immutable release paketi (compose.prod.yaml, nginx/, scripts/) + release.env
#   $APP_DIR/current, previous symlink'leri
#   $APP_DIR/shared/app.env    SSM Parameter Store'dan üretilen secret/config (0600)
#   $DATA_DIR/{postgres,letsencrypt,acme-webroot,backups}  kalıcı EBS veri diski
#
# Kurallar: PostgreSQL verisi asla silinmez (`down -v` yok); deploy öncesi DB yedeği
# alınır; yeni sürüm sağlıklı değilse önceki digest'lere dönülür ve komut hata verir.
set -Eeuo pipefail
umask 027

HOST_ENV="${HOST_ENV:-/etc/tekneturu/host.env}"
if [[ -r "$HOST_ENV" ]]; then
  # shellcheck disable=SC1090
  set -a; source "$HOST_ENV"; set +a
fi

export COMPOSE_PROJECT_NAME="${COMPOSE_PROJECT_NAME:-tekneturu}"
export DATA_DIR="${DATA_DIR:-/srv/tekneturu}"
AWS_REGION="${AWS_REGION:-}"
SSM_PARAMETER_PREFIX="${SSM_PARAMETER_PREFIX:-/tekneturu/prod}"
APP_DIR="${APP_DIR:-/opt/tekneturu}"

RELEASES_DIR="$APP_DIR/releases"
SHARED_DIR="$APP_DIR/shared"
APP_ENV_FILE="$SHARED_DIR/app.env"
CURRENT_LINK="$APP_DIR/current"
PREVIOUS_LINK="$APP_DIR/previous"
LOCK_FILE="/run/lock/${COMPOSE_PROJECT_NAME}-deploy.lock"
KEEP_RELEASES="${KEEP_RELEASES:-5}"
WAIT_TIMEOUT="${WAIT_TIMEOUT:-180}"

# SSM'den app.env'e aktarılmasına izin verilen anahtarlar (geri kalanlar yok sayılır).
ALLOWED_KEYS=(
  POSTGRES_DB POSTGRES_USER POSTGRES_PASSWORD
  ADMIN_USERNAME ADMIN_PASSWORD SESSION_SECRET ALLOWED_ORIGINS
  DEMO2_ADMIN_USERNAME DEMO2_ADMIN_PASSWORD
  GEMINI_API_KEY GEMINI_MODEL GEMINI_TIMEOUT_SECONDS
  APP_TIMEZONE DEMO_TODAY
  DOMAIN LETSENCRYPT_EMAIL LETSENCRYPT_STAGING
)

log() { printf '[deploy %s] %s\n' "$(date -u +%FT%TZ)" "$*"; }
die() { log "HATA: $*" >&2; exit 1; }
trap 'log "HATA: beklenmeyen çıkış (satır $LINENO)" >&2' ERR

usage() {
  sed -n '2,15p' "$0" | sed 's/^# \{0,1\}//'
  exit "${1:-0}"
}

require_root() {
  [[ "${EUID}" -eq 0 ]] || die "root olarak çalıştırılmalı (SSM Run Command root kullanır)"
}

acquire_lock() {
  exec 8>"$LOCK_FILE"
  flock -w 900 8 || die "Başka bir deploy/bakım işlemi sürüyor"
}

# compose DIR [docker compose argümanları...]
compose() {
  local dir="$1"
  shift
  docker compose \
    -p "$COMPOSE_PROJECT_NAME" \
    --project-directory "$dir" \
    -f "$dir/compose.prod.yaml" \
    --env-file "$APP_ENV_FILE" \
    --env-file "$dir/release.env" \
    "$@"
}

env_get() {
  local key="$1" line
  line="$(grep -m1 "^${key}=" "$APP_ENV_FILE" 2>/dev/null || true)"
  line="${line#*=}"
  line="${line#\'}"
  line="${line%\'}"
  printf '%s' "$line"
}

release_sha_of() {
  local dir="$1"
  [[ -n "$dir" && -f "$dir/release.env" ]] || return 0
  grep -m1 '^RELEASE_SHA=' "$dir/release.env" | cut -d= -f2-
}

resolve_link() {
  [[ -L "$1" ]] && readlink -f "$1" || true
}

is_true() {
  [[ "${1,,}" =~ ^(1|true|yes)$ ]]
}

# ---------------------------------------------------------------------------
# Secret/config: SSM Parameter Store -> $APP_ENV_FILE (0600)
# ---------------------------------------------------------------------------

urlencode() {
  jq -rn --arg v "$1" '$v|@uri'
}

render_app_env() {
  [[ -n "$AWS_REGION" ]] || die "AWS_REGION tanımlı değil ($HOST_ENV)"
  install -d -m 0700 "$SHARED_DIR"

  local raw
  if ! raw="$(aws ssm get-parameters-by-path \
      --region "$AWS_REGION" \
      --path "$SSM_PARAMETER_PREFIX" \
      --no-recursive \
      --with-decryption \
      --output json)"; then
    if [[ -s "$APP_ENV_FILE" ]]; then
      log "UYARI: SSM parametreleri okunamadı; mevcut app.env kullanılıyor"
      return 0
    fi
    die "SSM parametreleri okunamadı ve mevcut app.env yok"
  fi

  declare -A values=()
  local name value_b64 value key
  while IFS=$'\t' read -r name value_b64; do
    [[ -n "$name" ]] || continue
    value="$(printf '%s' "$value_b64" | base64 -d)"
    if [[ ! " ${ALLOWED_KEYS[*]} " == *" $name "* ]]; then
      log "UYARI: bilinmeyen parametre yok sayıldı: $SSM_PARAMETER_PREFIX/$name"
      continue
    fi
    if [[ "$value" == *$'\n'* || "$value" == *"'"* ]]; then
      die "$name değeri yeni satır veya tek tırnak içeremez"
    fi
    values[$name]="$value"
  done < <(jq -r '.Parameters[] | [(.Name | split("/") | last), (.Value | @base64)] | @tsv' <<<"$raw")

  : "${values[POSTGRES_DB]:=tekneturu}"
  : "${values[POSTGRES_USER]:=tekneturu}"
  : "${values[ADMIN_USERNAME]:=admin}"
  : "${values[GEMINI_MODEL]:=gemini-4-hydrogen}"
  : "${values[GEMINI_TIMEOUT_SECONDS]:=20}"
  : "${values[APP_TIMEZONE]:=Europe/Istanbul}"

  for key in POSTGRES_PASSWORD ADMIN_PASSWORD SESSION_SECRET DOMAIN; do
    [[ -n "${values[$key]:-}" ]] || die "Zorunlu parametre eksik: $SSM_PARAMETER_PREFIX/$key"
  done
  (( ${#values[SESSION_SECRET]} >= 32 )) || die "SESSION_SECRET en az 32 karakter olmalı"
  [[ "${values[DOMAIN]}" =~ ^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$ ]] \
    || die "DOMAIN geçerli bir küçük harfli hostname olmalı"
  [[ "${values[POSTGRES_USER]}" =~ ^[a-z_][a-z0-9_]*$ && "${values[POSTGRES_DB]}" =~ ^[a-z_][a-z0-9_]*$ ]] \
    || die "POSTGRES_USER/POSTGRES_DB yalnız küçük harf, rakam ve alt çizgi içermeli"
  : "${values[ALLOWED_ORIGINS]:=https://${values[DOMAIN]}}"

  # Not: POSTGRES_PASSWORD yalnız ilk DB oluşturulurken uygulanır; sonradan
  # değiştirilirse DB içinde ALTER ROLE ile de güncellenmelidir.
  values[DATABASE_URL]="postgres://$(urlencode "${values[POSTGRES_USER]}"):$(urlencode "${values[POSTGRES_PASSWORD]}")@db:5432/${values[POSTGRES_DB]}?sslmode=disable"

  local tmp
  tmp="$(mktemp "$SHARED_DIR/.app.env.XXXXXX")"
  chmod 600 "$tmp"
  {
    echo "# $(date -u +%FT%TZ) SSM $SSM_PARAMETER_PREFIX'den üretildi. Elle düzenlemeyin."
    for key in $(printf '%s\n' "${!values[@]}" | sort); do
      printf "%s='%s'\n" "$key" "${values[$key]}"
    done
  } >"$tmp"
  mv -f "$tmp" "$APP_ENV_FILE"
  log "app.env güncellendi (${#values[@]} anahtar)"
}

# ---------------------------------------------------------------------------
# Host hazırlığı
# ---------------------------------------------------------------------------

ensure_dirs() {
  mountpoint -q "$DATA_DIR" || log "UYARI: $DATA_DIR ayrı bir disk olarak bağlı değil"
  install -d -m 0700 "$DATA_DIR/postgres" "$DATA_DIR/backups" "$DATA_DIR/letsencrypt"
  install -d -m 0755 "$DATA_DIR/acme-webroot"
  install -d -m 0750 "$RELEASES_DIR"
  install -d -m 0700 "$SHARED_DIR"
}

install_systemd_units() {
  local unit_dir=/etc/systemd/system name="$COMPOSE_PROJECT_NAME"

  cat >"$unit_dir/${name}-backup.service" <<EOF
[Unit]
Description=${name} PostgreSQL günlük yedeği
Requires=docker.service
After=docker.service

[Service]
Type=oneshot
ExecStart=/bin/bash ${CURRENT_LINK}/scripts/backup.sh backup daily
EOF

  cat >"$unit_dir/${name}-backup.timer" <<EOF
[Unit]
Description=${name} PostgreSQL günlük yedek zamanlayıcısı

[Timer]
OnCalendar=*-*-* 03:15:00 Europe/Istanbul
RandomizedDelaySec=15m
Persistent=true

[Install]
WantedBy=timers.target
EOF

  cat >"$unit_dir/${name}-cert-renew.service" <<EOF
[Unit]
Description=${name} Let's Encrypt sertifika yenileme
Requires=docker.service
After=docker.service

[Service]
Type=oneshot
ExecStart=/bin/bash ${CURRENT_LINK}/scripts/deploy.sh renew-cert
EOF

  cat >"$unit_dir/${name}-cert-renew.timer" <<EOF
[Unit]
Description=${name} sertifika yenileme zamanlayıcısı (günde iki kez)

[Timer]
OnCalendar=*-*-* 04,16:00:00
RandomizedDelaySec=1h
Persistent=true

[Install]
WantedBy=timers.target
EOF

  systemctl daemon-reload
  systemctl enable --now "${name}-backup.timer" "${name}-cert-renew.timer" >/dev/null
}

ecr_login() {
  local registry
  for registry in "$@"; do
    aws ecr get-login-password --region "$AWS_REGION" \
      | docker login --username AWS --password-stdin "$registry" >/dev/null
  done
}

# ---------------------------------------------------------------------------
# TLS: ilk sertifika standalone (HTTPS config henüz yüklenmeden), yenileme webroot
# ---------------------------------------------------------------------------

ensure_certificate() {
  local dir="$1" domain email
  domain="$(env_get DOMAIN)"
  if [[ -f "$DATA_DIR/letsencrypt/live/$domain/fullchain.pem" ]]; then
    return 0
  fi

  log "Sertifika yok; Let's Encrypt ile ilk sertifika alınıyor: $domain"
  log "DNS A kaydı bu sunucunun public IP'sine işaret etmeli ve 80/tcp açık olmalı"

  # Standalone doğrulama 80 portunu kullanır; varsa frontend kısa süre durdurulur.
  compose "$dir" stop frontend >/dev/null 2>&1 || true

  local args=(certonly --standalone --non-interactive --agree-tos --keep-until-expiring
    --preferred-challenges http -d "$domain")
  email="$(env_get LETSENCRYPT_EMAIL)"
  if [[ -n "$email" ]]; then
    args+=(--email "$email")
  else
    args+=(--register-unsafely-without-email)
  fi
  if is_true "$(env_get LETSENCRYPT_STAGING)"; then
    args+=(--staging)
  fi

  compose "$dir" --profile tools run --rm --no-deps --publish 80:80 certbot "${args[@]}" \
    || die "Sertifika alınamadı. DNS kaydını ve 80/tcp erişimini kontrol edin."

  [[ -f "$DATA_DIR/letsencrypt/live/$domain/fullchain.pem" ]] || die "Sertifika dosyası oluşmadı"
  log "Sertifika alındı"
}

# ---------------------------------------------------------------------------
# Sağlık ve smoke kontrolleri (sunucu üzerinde, DNS'ten bağımsız)
# ---------------------------------------------------------------------------

retry() {
  local attempts="$1" delay="$2"
  shift 2
  local i
  for ((i = 1; i <= attempts; i++)); do
    if "$@"; then
      return 0
    fi
    sleep "$delay"
  done
  return 1
}

https_ok() {
  local domain="$1" path="$2" expect_type="${3:-}" ctype
  local opts=(-fsS -o /dev/null --max-time 10 --resolve "$domain:443:127.0.0.1" -w '%{content_type}')
  if is_true "$(env_get LETSENCRYPT_STAGING)"; then
    opts+=(-k)
  fi
  ctype="$(curl "${opts[@]}" "https://$domain$path" 2>/dev/null)" || return 1
  [[ -z "$expect_type" || "$ctype" == "$expect_type"* ]]
}

http_redirects() {
  local domain="$1" code location
  read -r code location < <(curl -sS -o /dev/null --max-time 10 -H "Host: $domain" \
    -w '%{http_code} %{redirect_url}\n' "http://127.0.0.1/book/smoke" 2>/dev/null) || return 1
  [[ "$code" == "301" && "$location" == "https://$domain/book/smoke" ]]
}

smoke_check() {
  local domain
  domain="$(env_get DOMAIN)"
  log "Smoke test: https://$domain"
  retry 12 5 https_ok "$domain" /healthz || { log "  /healthz başarısız"; return 1; }
  retry 3 3 https_ok "$domain" /api/v1/healthz || { log "  /api/v1/healthz başarısız"; return 1; }
  retry 3 3 https_ok "$domain" /book/smoke-check text/html || { log "  /book SPA sayfası başarısız"; return 1; }
  retry 3 3 https_ok "$domain" /admin/login text/html || { log "  /admin SPA sayfası başarısız"; return 1; }
  retry 3 3 http_redirects "$domain" || { log "  HTTP->HTTPS yönlendirmesi başarısız"; return 1; }
  log "Smoke test başarılı"
}

dump_diagnostics() {
  local dir="$1"
  log "Container durumu:"
  compose "$dir" ps -a || true
  log "Son loglar (backend, frontend):"
  compose "$dir" logs --no-color --tail 40 backend frontend 2>&1 | sed 's/^/  /' || true
}

start_app() {
  local dir="$1"
  compose "$dir" up -d --wait --wait-timeout "$WAIT_TIMEOUT" --remove-orphans backend frontend
}

# ---------------------------------------------------------------------------
# Komutlar
# ---------------------------------------------------------------------------

rollback_to() {
  local dir="$1"
  if [[ -z "$dir" || ! -f "$dir/release.env" ]]; then
    log "Önceki release yok; rollback yapılamadı"
    return 1
  fi
  log "Rollback: $(release_sha_of "$dir") imajlarına dönülüyor (DB migration'ları geri alınmaz)"
  if start_app "$dir" && smoke_check; then
    log "Rollback başarılı: $(release_sha_of "$dir")"
    return 0
  fi
  log "Rollback da başarısız!"
  dump_diagnostics "$dir"
  return 1
}

switch_current() {
  local new_dir="$1" old_dir
  old_dir="$(resolve_link "$CURRENT_LINK")"
  if [[ -n "$old_dir" && "$old_dir" != "$new_dir" ]]; then
    ln -sfn "$old_dir" "$PREVIOUS_LINK"
  fi
  ln -sfn "$new_dir" "$CURRENT_LINK"
}

prune_releases() {
  local keep_current keep_previous dir count=0
  keep_current="$(resolve_link "$CURRENT_LINK")"
  keep_previous="$(resolve_link "$PREVIOUS_LINK")"
  while IFS= read -r dir; do
    dir="${dir%/}"
    [[ "$dir" == "$keep_current" || "$dir" == "$keep_previous" ]] && continue
    count=$((count + 1))
    if (( count > KEEP_RELEASES )); then
      rm -rf -- "$dir"
    fi
  done < <(ls -1dt "$RELEASES_DIR"/*/ 2>/dev/null || true)
}

cmd_deploy() {
  local sha="" backend_image="" frontend_image=""
  while (($#)); do
    case "$1" in
      --release) sha="${2:-}"; shift 2 ;;
      --backend-image) backend_image="${2:-}"; shift 2 ;;
      --frontend-image) frontend_image="${2:-}"; shift 2 ;;
      *) die "Bilinmeyen argüman: $1" ;;
    esac
  done

  [[ "$sha" =~ ^[0-9a-f]{7,40}$ ]] || die "--release geçerli bir commit SHA olmalı"
  local ref_re='^[a-z0-9.-]+(:[0-9]+)?/[a-z0-9._/-]+@sha256:[a-f0-9]{64}$'
  [[ "$backend_image" =~ $ref_re ]] || die "--backend-image digest ile sabitlenmiş olmalı (repo@sha256:...)"
  [[ "$frontend_image" =~ $ref_re ]] || die "--frontend-image digest ile sabitlenmiş olmalı (repo@sha256:...)"

  require_root
  acquire_lock

  local release_dir="$RELEASES_DIR/$sha"
  [[ -f "$release_dir/compose.prod.yaml" && -f "$release_dir/nginx/prod.conf" ]] \
    || die "Release paketi eksik: $release_dir"

  local previous_dir
  previous_dir="$(resolve_link "$CURRENT_LINK")"
  [[ "$previous_dir" == "$release_dir" ]] && previous_dir="$(resolve_link "$PREVIOUS_LINK")"

  log "Deploy başlıyor: release=$sha önceki=$(release_sha_of "$previous_dir")"
  log "  backend : $backend_image"
  log "  frontend: $frontend_image"

  ensure_dirs
  render_app_env

  cat >"$release_dir/release.env" <<EOF
RELEASE_SHA=$sha
BACKEND_IMAGE=$backend_image
FRONTEND_IMAGE=$frontend_image
EOF

  compose "$release_dir" config --quiet || die "compose.prod.yaml doğrulanamadı"

  local registries
  mapfile -t registries < <(printf '%s\n%s\n' "${backend_image%%/*}" "${frontend_image%%/*}" | sort -u)
  ecr_login "${registries[@]}"
  log "İmajlar çekiliyor"
  compose "$release_dir" pull --quiet db backend frontend

  # Mevcut veritabanı varsa migration öncesi yedek.
  if [[ -n "$(docker ps -q --filter "label=com.docker.compose.project=$COMPOSE_PROJECT_NAME" --filter "label=com.docker.compose.service=db" --filter status=running)" ]]; then
    bash "$release_dir/scripts/backup.sh" backup "pre-deploy-${sha:0:12}" || die "Deploy öncesi yedek alınamadı; deploy durduruldu"
  else
    log "Çalışan DB yok (ilk kurulum); deploy öncesi yedek atlandı"
  fi

  log "Veritabanı başlatılıyor"
  compose "$release_dir" up -d --wait --wait-timeout "$WAIT_TIMEOUT" db

  log "Migration çalıştırılıyor"
  if ! compose "$release_dir" --profile ops run --rm migrate; then
    dump_diagnostics "$release_dir"
    die "Migration başarısız; uygulama container'ları değiştirilmedi"
  fi

  ensure_certificate "$release_dir"

  log "Uygulama container'ları güncelleniyor"
  if start_app "$release_dir" && smoke_check; then
    switch_current "$release_dir"
    install_systemd_units
    prune_releases
    docker image prune -f >/dev/null || true
    log "Deploy başarılı: release=$sha url=https://$(env_get DOMAIN)"
    return 0
  fi

  log "Yeni sürüm sağlıklı değil"
  dump_diagnostics "$release_dir"
  rollback_to "$previous_dir" || true
  die "Deploy başarısız: release=$sha"
}

cmd_rollback() {
  require_root
  acquire_lock
  local current_dir previous_dir
  current_dir="$(resolve_link "$CURRENT_LINK")"
  previous_dir="$(resolve_link "$PREVIOUS_LINK")"
  [[ -n "$previous_dir" && "$previous_dir" != "$current_dir" ]] || die "Dönülecek önceki release yok"
  [[ -s "$APP_ENV_FILE" ]] || die "app.env yok"

  if rollback_to "$previous_dir"; then
    ln -sfn "$previous_dir" "$CURRENT_LINK"
    [[ -n "$current_dir" ]] && ln -sfn "$current_dir" "$PREVIOUS_LINK"
    log "Aktif release: $(release_sha_of "$previous_dir")"
  else
    die "Rollback başarısız"
  fi
}

cmd_seed() {
  require_root
  acquire_lock
  local dir
  dir="$(resolve_link "$CURRENT_LINK")"
  [[ -n "$dir" ]] || die "Aktif release yok; önce deploy edin"
  log "Seed AÇIKÇA çalıştırılıyor (release $(release_sha_of "$dir"))"
  bash "$dir/scripts/backup.sh" backup pre-seed
  compose "$dir" --profile seed run --rm seed
  log "Seed tamam"
}

cmd_renew_cert() {
  require_root
  acquire_lock
  local dir
  dir="$(resolve_link "$CURRENT_LINK")"
  [[ -n "$dir" ]] || { log "Aktif release yok; yenileme atlandı"; return 0; }
  compose "$dir" --profile tools run --rm --no-deps certbot renew \
    --webroot -w /var/www/certbot --non-interactive --quiet
  compose "$dir" exec -T frontend nginx -s reload
  log "Sertifika yenileme kontrolü tamam"
}

cmd_status() {
  local dir
  dir="$(resolve_link "$CURRENT_LINK")"
  echo "current : $(release_sha_of "$dir") ($dir)"
  echo "previous: $(release_sha_of "$(resolve_link "$PREVIOUS_LINK")")"
  [[ -n "$dir" ]] && compose "$dir" ps
}

main() {
  local cmd="${1:-}"
  shift || true
  case "$cmd" in
    deploy) cmd_deploy "$@" ;;
    rollback) cmd_rollback ;;
    seed) cmd_seed ;;
    renew-cert) cmd_renew_cert ;;
    status) require_root; cmd_status ;;
    -h | --help | help) usage 0 ;;
    *) usage 1 ;;
  esac
}

main "$@"
