#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077

if [ "${1:-}" = "--demo2" ]; then
    if [ ! -f .env ]; then
        echo 'Önce scripts/init-local.sh ile .env oluşturun.' >&2
        exit 1
    fi
    demo2=$(openssl rand -hex 12)
    tmp=$(mktemp .env.demo2.XXXXXX)
    trap 'rm -f "$tmp"' 0
    awk -v password="$demo2" '
        /^[[:space:]]*(export[[:space:]]+)?DEMO2_ADMIN_PASSWORD[[:space:]]*=/ {
            found = 1
            value = $0
            sub(/^[^=]*=[[:space:]]*/, "", value)
            if (value ~ /^(""|\047\047)?[[:space:]]*(#.*)?$/)
                $0 = "DEMO2_ADMIN_PASSWORD=" password
        }
        { print }
        END { if (!found) print "DEMO2_ADMIN_PASSWORD=" password }
    ' .env > "$tmp"
    if ! cmp -s .env "$tmp"; then
        mv "$tmp" .env
    fi
    echo 'Kaya Denizcilik admin ayarları hazır. Hesabı açmak için seed çalıştırın.'
    exit 0
fi

set -C
password=$(openssl rand -hex 16)
admin=$(openssl rand -hex 12)
demo2=$(openssl rand -hex 12)
secret=$(openssl rand -hex 32)
sed -e "s/^ADMIN_PASSWORD=.*/ADMIN_PASSWORD=$admin/" \
    -e "s/^DEMO2_ADMIN_PASSWORD=.*/DEMO2_ADMIN_PASSWORD=$demo2/" \
    -e "s/^SESSION_SECRET=.*/SESSION_SECRET=$secret/" \
    -e "s/change-me/$password/g" .env.example > .env
echo 'Yerel ayarlar hazır. Yönetici bilgileri .env dosyasında.'
