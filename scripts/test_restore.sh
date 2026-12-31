#!/bin/bash
set -euo pipefail

# Probt Sicherung und Wiederherstellung in einem eigenen Compose-Projekt.
# Beruehrt weder die laufende Installation noch deren Daten.

SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
WORK="$(mktemp -d)"
export COMPOSE_PROJECT_NAME="cratedesk-restore-test-$$"
export CONTAINER_NAME="${COMPOSE_PROJECT_NAME}-pg" PROJECT_DIR="${WORK}" DB_USER=cratedesk NAS_HOST=""
cat > "${WORK}/docker-compose.yml" <<YAML
services:
  postgres:
    image: postgres:16-alpine
    container_name: ${CONTAINER_NAME}
    environment: {POSTGRES_USER: cratedesk, POSTGRES_HOST_AUTH_METHOD: trust, POSTGRES_DB: cratedesk}
  app:
    image: postgres:16-alpine
    command: ["sleep", "600"]
    init: true
YAML
cleanup() { (cd "${WORK}" && docker compose down -v >/dev/null 2>&1) || true; rm -rf "${WORK}"; }
trap cleanup EXIT

sql() { docker exec "${CONTAINER_NAME}" psql -qAtX -h 127.0.0.1 -U cratedesk -v ON_ERROR_STOP=1 -d "$1" -c "$2"; }
(cd "${WORK}" && docker compose up -d >/dev/null 2>&1)
for _ in $(seq 60); do docker exec "${CONTAINER_NAME}" pg_isready -q -h 127.0.0.1 -U cratedesk && break; sleep 1; done

sql postgres "CREATE DATABASE auth_service"
sql auth_service "CREATE TABLE geraete (id int PRIMARY KEY, name text); INSERT INTO geraete SELECT g, 'Gerät ' || g FROM generate_series(1, 500) g"
sql auth_service "INSERT INTO geraete VALUES (501, 'DROP ROLE IF EXISTS cratedesk;')"
# Fotos, Dateien und Zubehör in den echten Tabellen; die Binärdaten müssen bitgenau zurückkommen.
for service in document inventory; do
    sql postgres "CREATE DATABASE ${service}_service"
    for migration in "${SCRIPT_DIR}/../services/${service}/migrations/"*.sql; do
        docker exec -i "${CONTAINER_NAME}" psql -qX -h 127.0.0.1 -U cratedesk -v ON_ERROR_STOP=1 -1 -d "${service}_service" < "${migration}" >/dev/null 2>&1 \
            || { echo "FAIL: migration ${migration}" >&2; exit 1; }
    done
done
sql document_service "INSERT INTO photos (id, tenant_id, reference_type, reference_id, position, shop_visible, width, height, large, thumbnail)
    SELECT gen_random_uuid(), gen_random_uuid(), 'equipment', gen_random_uuid(), 0, true, 1600, 1200,
           (SELECT string_agg(sha512((g || random()::text)::bytea), ''::bytea) FROM generate_series(1, 8000) g), decode('ffd8ff00015c270aff', 'hex')"
sql inventory_service "WITH t AS (SELECT gen_random_uuid() AS id),
    e AS (INSERT INTO equipment (tenant_id, name, shop_visible, shop_description) SELECT id, n, true, 'Für Bühnen' FROM t, unnest(ARRAY['Scheinwerfer', 'Kabel']) n RETURNING id, tenant_id, name)
    SELECT 1 FROM e LIMIT 1" >/dev/null
sql inventory_service "INSERT INTO equipment_accessories (tenant_id, equipment_id, accessory_id, quantity, required)
    SELECT a.tenant_id, a.id, b.id, 2, true FROM equipment a JOIN equipment b USING (tenant_id) WHERE a.name = 'Scheinwerfer' AND b.name = 'Kabel'"
PHOTOS="SELECT count(*), md5(string_agg(photos::text, '')) FROM photos"
ACCESSORIES="SELECT count(*), md5(string_agg(a::text || e.shop_visible || e.shop_description, '')) FROM equipment_accessories a JOIN equipment e ON e.id = a.equipment_id"
photos="$(sql document_service "${PHOTOS}")"; accessories="$(sql inventory_service "${ACCESSORIES}")"
[ "${photos%%|*}${accessories%%|*}" = 11 ] || { echo "FAIL: sample data missing" >&2; exit 1; }

BACKUP_DIR="${WORK}/bk" bash "${SCRIPT_DIR}/backup.sh" >/dev/null
sql auth_service "DELETE FROM geraete WHERE id > 10"
sql document_service "DELETE FROM photos"
sql inventory_service "DELETE FROM equipment_accessories"

RESTORE_CONFIRMED=YES bash "${SCRIPT_DIR}/restore.sh" "${WORK}"/bk/cratedesk_*.sql.gz >"${WORK}/restore.log" 2>&1 \
    || { cat "${WORK}/restore.log" >&2; echo "FAIL: restore" >&2; exit 1; }
[ "$(sql auth_service 'SELECT count(*) FROM geraete')" = 501 ] || { echo "FAIL: rows missing after restore" >&2; exit 1; }
[ "$(sql auth_service "SELECT count(*) FROM geraete WHERE name LIKE 'DROP ROLE%'")" = 1 ] || { echo "FAIL: user data was filtered" >&2; exit 1; }
[ "$(sql document_service "${PHOTOS}")" = "${photos}" ] || { echo "FAIL: photos differ after restore" >&2; exit 1; }
[ "$(sql inventory_service "${ACCESSORIES}")" = "${accessories}" ] || { echo "FAIL: accessories differ after restore" >&2; exit 1; }

# Ein unbrauchbares Archiv darf die bestehenden Daten nicht anfassen.
{ { gunzip -c "${WORK}"/bk/cratedesk_*.sql.gz || true; } 2>/dev/null | head -c 65536 | sed 's/CREATE TABLE/CREATE TABEL/'; } | gzip > "${WORK}/broken.sql.gz"
if RESTORE_CONFIRMED=YES bash "${SCRIPT_DIR}/restore.sh" "${WORK}/broken.sql.gz" >/dev/null 2>&1; then echo "FAIL: broken archive accepted" >&2; exit 1; fi
[ "$(sql auth_service 'SELECT count(*) FROM geraete')" = 501 ] || { echo "FAIL: broken archive changed data" >&2; exit 1; }
echo "OK: backup, restore and rejection of a broken archive verified"
