#!/usr/bin/env bash
# PostgreSQL yedekleme / listeleme / geri yükleme.
#
# Kullanım:
#   backup.sh backup [etiket]        pg_dump (custom format) -> $BACKUP_DIR, doğrular, eski yedekleri temizler
#   backup.sh list                   mevcut yedekleri listeler
#   backup.sh restore DOSYA --yes    önce güvenlik yedeği alır, backend'i durdurur, geri yükler, başlatır
#
# Ortam (EC2'de /etc/tekneturu/host.env'den okunur, hepsi override edilebilir):
#   COMPOSE_PROJECT_NAME   (varsayılan: tekneturu) — db container'ı bu Compose projesinde aranır
#   DATA_DIR               (varsayılan: /srv/tekneturu)
#   BACKUP_DIR             (varsayılan: $DATA_DIR/backups)
#   BACKUP_RETENTION_DAYS  (varsayılan: 14)
#
# Yedekler veri EBS diskindedir; disk kaybına karşı ek katman Terraform'daki
# günlük EBS snapshot (DLM) politikasıdır. Kimlik bilgisi gerekmez: pg_dump db
# container'ı içinde yerel soket üzerinden çalışır.
set -Eeuo pipefail
umask 077

HOST_ENV="${HOST_ENV:-/etc/tekneturu/host.env}"
if [[ -r "$HOST_ENV" ]]; then
  set -a
  # shellcheck disable=SC1090
  source "$HOST_ENV"
  set +a
fi

COMPOSE_PROJECT_NAME="${COMPOSE_PROJECT_NAME:-tekneturu}"
DATA_DIR="${DATA_DIR:-/srv/tekneturu}"
BACKUP_DIR="${BACKUP_DIR:-$DATA_DIR/backups}"
BACKUP_RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-14}"
LOCK_FILE="${BACKUP_LOCK_FILE:-/tmp/${COMPOSE_PROJECT_NAME}-backup.lock}"

log() { printf '[backup %s] %s\n' "$(date -u +%FT%TZ)" "$*"; }
die() { log "HATA: $*" >&2; exit 1; }

usage() {
  sed -n '2,9p' "$0" | sed 's/^# \{0,1\}//'
  exit "${1:-0}"
}

service_container() {
  docker ps -q \
    --filter "label=com.docker.compose.project=${COMPOSE_PROJECT_NAME}" \
    --filter "label=com.docker.compose.service=$1" \
    --filter "status=running" | head -n 1
}

db_container() {
  local id
  id="$(service_container db)"
  [[ -n "$id" ]] || die "Çalışan db container'ı bulunamadı (proje: ${COMPOSE_PROJECT_NAME})"
  printf '%s' "$id"
}

acquire_lock() {
  exec 9>"$LOCK_FILE"
  flock -w 600 9 || die "Başka bir yedekleme/geri yükleme işlemi sürüyor"
}

do_backup() {
  local label="${1:-manual}"
  [[ "$label" =~ ^[A-Za-z0-9_-]{1,40}$ ]] || die "Geçersiz etiket: $label"

  local db ts target tmp
  db="$(db_container)"
  ts="$(date -u +%Y%m%dT%H%M%SZ)"
  mkdir -p "$BACKUP_DIR"
  chmod 700 "$BACKUP_DIR"
  target="$BACKUP_DIR/${COMPOSE_PROJECT_NAME}-${ts}-${label}.dump"
  tmp="${target}.partial"

  log "Yedek alınıyor: $target"
  # shellcheck disable=SC2016  # değişkenler container içinde genişler
  if ! docker exec "$db" sh -c 'exec pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" --format=custom --compress=6 --no-owner' >"$tmp"; then
    rm -f "$tmp"
    die "pg_dump başarısız"
  fi

  [[ -s "$tmp" ]] || { rm -f "$tmp"; die "Yedek dosyası boş"; }
  if ! docker exec -i "$db" pg_restore --list >/dev/null <"$tmp"; then
    rm -f "$tmp"
    die "Yedek doğrulanamadı (pg_restore --list)"
  fi

  mv "$tmp" "$target"
  chmod 600 "$target"
  log "Yedek tamam: $target ($(du -h "$target" | cut -f1))"

  if [[ "$BACKUP_RETENTION_DAYS" =~ ^[0-9]+$ ]] && (( BACKUP_RETENTION_DAYS > 0 )); then
    find "$BACKUP_DIR" -maxdepth 1 -type f -name "${COMPOSE_PROJECT_NAME}-*.dump" \
      -mtime "+${BACKUP_RETENTION_DAYS}" -print -delete | sed 's/^/[backup] silindi: /' || true
    find "$BACKUP_DIR" -maxdepth 1 -type f -name '*.partial' -mmin +120 -delete || true
  fi
}

do_list() {
  [[ -d "$BACKUP_DIR" ]] || { log "Yedek dizini yok: $BACKUP_DIR"; return 0; }
  find "$BACKUP_DIR" -maxdepth 1 -type f -name "${COMPOSE_PROJECT_NAME}-*.dump" -printf '%TY-%Tm-%Td %TH:%TM  %10s  %p\n' | sort
}

do_restore() {
  local file="${1:-}" confirm="${2:-}"
  [[ -n "$file" ]] || usage 1
  [[ "$confirm" == "--yes" ]] || die "Geri yükleme mevcut veritabanının ÜZERİNE YAZAR. Onay için: restore DOSYA --yes"
  [[ -f "$file" ]] || die "Dosya yok: $file"

  local db backend
  db="$(db_container)"
  docker exec -i "$db" pg_restore --list >/dev/null <"$file" || die "Geçersiz yedek dosyası: $file"

  log "Geri yükleme öncesi güvenlik yedeği alınıyor"
  do_backup pre-restore

  backend="$(service_container backend)"
  if [[ -n "$backend" ]]; then
    log "Backend durduruluyor"
    docker stop "$backend" >/dev/null
  fi

  log "Geri yükleniyor: $file"
  local rc=0
  # shellcheck disable=SC2016
  docker exec -i "$db" sh -c 'exec pg_restore -U "$POSTGRES_USER" -d "$POSTGRES_DB" --clean --if-exists --no-owner --single-transaction --exit-on-error' <"$file" || rc=$?

  if [[ -n "$backend" ]]; then
    log "Backend başlatılıyor"
    docker start "$backend" >/dev/null
  fi

  (( rc == 0 )) || die "pg_restore başarısız (çıkış kodu $rc). Veritabanı tek transaction olduğu için değişmedi."
  log "Geri yükleme tamam"
}

main() {
  local cmd="${1:-backup}"
  shift || true
  case "$cmd" in
    backup) acquire_lock; do_backup "$@" ;;
    list) do_list ;;
    restore) acquire_lock; do_restore "$@" ;;
    -h | --help | help) usage 0 ;;
    *) usage 1 ;;
  esac
}

main "$@"
