#!/bin/sh
set -eu
cd "$(dirname "$0")/.."
umask 077
set -C
password=$(openssl rand -hex 16)
admin=$(openssl rand -hex 12)
secret=$(openssl rand -hex 32)
sed -e "s/^ADMIN_PASSWORD=.*/ADMIN_PASSWORD=$admin/" \
    -e "s/^SESSION_SECRET=.*/SESSION_SECRET=$secret/" \
    -e "s/change-me/$password/g" .env.example > .env
echo 'Yerel ayarlar hazır. Yönetici bilgileri .env dosyasında.'
