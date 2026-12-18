#!/usr/bin/env bash
# Yalnızca yerel, seed yüklenmiş demo veya CI ortamı için.
set -euo pipefail
cd "$(dirname "$0")/.."

# TEST_LAST_SEAT=1 geçici "Test ..." tekneleri oluşturur; API'de silme olmadığı için
# test bitince (başarılı ya da başarısız) Compose veritabanından temizlenir.
cleanup_test_boats() {
  docker compose exec -T db sh -c 'psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -d "$POSTGRES_DB" -q' <<'SQL' || echo "Uyarı: test tekneleri temizlenemedi" >&2
BEGIN;
CREATE TEMP TABLE test_boats ON COMMIT DROP AS
  SELECT id FROM boats WHERE name LIKE 'Test %' AND slug LIKE 'test-%' AND capacity = 1;
DELETE FROM reservations WHERE trip_id IN (SELECT id FROM trips WHERE boat_id IN (SELECT id FROM test_boats));
DELETE FROM trips WHERE boat_id IN (SELECT id FROM test_boats);
DELETE FROM campaigns WHERE boat_id IN (SELECT id FROM test_boats);
DELETE FROM boats WHERE id IN (SELECT id FROM test_boats);
COMMIT;
SQL
}
if [[ "${TEST_LAST_SEAT:-}" == "1" ]]; then
  trap cleanup_test_boats EXIT
fi

python3 scripts/smoke.py
