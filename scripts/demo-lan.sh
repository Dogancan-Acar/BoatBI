#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'HELP'
Kullanım: scripts/demo-lan.sh [--local | --tunnel]

  Varsayılan   Yerel adrese ek olarak aynı ağdaki telefonlara yayın yapar.
  --local      Yalnız bu bilgisayardan erişime döner.
  --tunnel     Yerel yayını korur, QR koduna PUBLIC_BASE_URL adresini yazar.

Ortam değişkenleri:
  LAN_IP              Otomatik algılama yerine kullanılacak yerel IPv4 adresi
  HTTP_PORT           Yayın portu (varsayılan 8088)
  PUBLIC_BASE_URL     --tunnel için tünelin http/https adresi
  COMPOSE_PROJECT_NAME  Mevcut Compose projesi (varsayılan pruva)
  APP_ENV_FILE        Alternatif Compose ortam dosyası (varsayılan .env)

Mevcut Compose projesini ve PostgreSQL volume'unu kullanır.
HELP
}

if [[ $# -gt 1 ]]; then
  usage >&2
  exit 2
fi
case "${1:-}" in
  "" | --local | --tunnel) ;;
  -h | --help) usage; exit 0 ;;
  *) usage >&2; exit 2 ;;
esac

cd "$(dirname "${BASH_SOURCE[0]}")/.."
port="${HTTP_PORT:-8088}"
if ! [[ "$port" =~ ^[1-9][0-9]{0,4}$ ]] || ((port > 65535)); then
  echo "HTTP_PORT geçersiz: $port" >&2
  exit 2
fi

detect_ip() {
  local ip="" interface
  if command -v ipconfig >/dev/null 2>&1; then
    for interface in en0 en1; do
      ip="$(ipconfig getifaddr "$interface" 2>/dev/null || true)"
      [[ -z "$ip" ]] || break
    done
  elif command -v ip >/dev/null 2>&1; then
    ip="$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i=1; i<NF; i++) if ($i == "src") {print $(i+1); exit}}' || true)"
  fi
  printf '%s\n' "$ip"
}

valid_lan_ip() {
  local a b c d octet
  [[ "$1" =~ ^(0|[1-9][0-9]{0,2})(\.(0|[1-9][0-9]{0,2})){3}$ ]] || return 1
  IFS=. read -r a b c d <<<"$1"
  ((a > 0 && a != 127 && a < 224)) || return 1
  for octet in "$b" "$c" "$d"; do
    ((octet <= 255)) || return 1
  done
}

compose=(docker compose -f compose.yaml)
if [[ -n "${APP_ENV_FILE:-}" ]]; then
  compose+=(--env-file "$APP_ENV_FILE")
fi

export HTTP_BIND=127.0.0.1 HTTP_PORT="$port"
case "${1:-}" in
  --local)
    export PUBLIC_BASE_URL=""
    ;;
  --tunnel)
    public_base_url="${PUBLIC_BASE_URL:-}"
    export PUBLIC_BASE_URL="${public_base_url%/}"
    if ! [[ "$PUBLIC_BASE_URL" =~ ^https?://[^/?#@,[:space:]]+$ ]]; then
      echo "PUBLIC_BASE_URL yol içermeyen bir http/https adresi olmalı." >&2
      exit 2
    fi
    ;;
  "")
    lan_ip="${LAN_IP:-$(detect_ip)}"
    if ! valid_lan_ip "$lan_ip"; then
      echo "Yerel IPv4 adresi bulunamadı. LAN_IP=192.168.1.20 scripts/demo-lan.sh biçiminde ağdaki adresinizi belirtin." >&2
      exit 2
    fi
    export LAN_IP="$lan_ip" PUBLIC_BASE_URL="http://$lan_ip:$port"
    compose+=(-f compose.lan.yaml)
    ;;
esac

"${compose[@]}" up -d --build --wait backend frontend

echo "Yönetim paneli: http://localhost:$port/admin"
if [[ -n "$PUBLIC_BASE_URL" ]]; then
  echo "QR adresi: $PUBLIC_BASE_URL"
  echo "Tekneler sayfasını yenileyin ve QR kodunu yeniden yazdırın."
  if [[ "${1:-}" != --tunnel ]]; then
    echo "Telefonu aynı ağa bağlayın. Ağ veya IP değişirse betiği yeniden çalıştırın."
  fi
  echo "Yerel moda dönmek için: scripts/demo-lan.sh --local"
fi
