#!/bin/bash
set -euo pipefail

# Spielt ein Backup in eine Wegwerf-Datenbank ein und zaehlt die Zeilen.
# Beruehrt die laufende Datenbank nicht.
# Usage: ./verify-backup.sh <backup-file.sql.gz>

BACKUP_FILE="${1:?Usage: verify-backup.sh <backup.sql.gz>}"
DB_USER="${DB_USER:-cratedesk}"
POSTGRES_IMAGE="${POSTGRES_IMAGE:-postgres:16-alpine}"
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
VERIFY_CONTAINER="cratedesk-verify-$$"

[ -f "${BACKUP_FILE}" ] || { echo "ERROR: File not found: ${BACKUP_FILE}" >&2; exit 1; }
gzip -t "${BACKUP_FILE}" || { echo "ERROR: Backup archive is corrupt" >&2; exit 1; }

cleanup() { docker rm -f "${VERIFY_CONTAINER}" >/dev/null 2>&1 || true; }
trap cleanup EXIT

# Ohne Netzwerk: die Pruefdatenbank ist von aussen nicht erreichbar.
docker run -d --rm --name "${VERIFY_CONTAINER}" --network none \
    -e POSTGRES_USER="${DB_USER}" -e POSTGRES_HOST_AUTH_METHOD=trust "${POSTGRES_IMAGE}" >/dev/null
for _ in $(seq 60); do
    # -h 127.0.0.1: der Einrichtungsserver lauscht nur auf dem Socket.
    if docker exec "${VERIFY_CONTAINER}" pg_isready -q -h 127.0.0.1 -U "${DB_USER}"; then ready=1; break; fi
    sleep 1
done
[ "${ready:-0}" = 1 ] || { echo "ERROR: Verification database did not start" >&2; exit 1; }

if ! gunzip -c "${BACKUP_FILE}" | awk -v role="${DB_USER}" -f "${SCRIPT_DIR}/backup-roles.awk" \
    | docker exec -i "${VERIFY_CONTAINER}" psql -qX -U "${DB_USER}" -d postgres -v ON_ERROR_STOP=1 >/dev/null; then
    echo "ERROR: Backup cannot be restored" >&2
    exit 1
fi

DATABASES="$(docker exec "${VERIFY_CONTAINER}" psql -AtX -U "${DB_USER}" -d postgres -c \
    "SELECT datname FROM pg_database WHERE NOT datistemplate AND datname <> 'postgres' ORDER BY 1")"
[ -n "${DATABASES}" ] || { echo "ERROR: Backup contains no application database" >&2; exit 1; }
for database in ${DATABASES}; do
    rows="$(docker exec "${VERIFY_CONTAINER}" psql -AtX -U "${DB_USER}" -d "${database}" -c \
        "SELECT count(*) || ' Tabellen, ' || coalesce(sum((xpath('/row/c/text()', query_to_xml(format('SELECT count(*) AS c FROM %I.%I', schemaname, tablename), false, true, '')))[1]::text::bigint), 0) || ' Zeilen' FROM pg_tables WHERE schemaname NOT IN ('pg_catalog', 'information_schema')")"
    echo "  ${database}: ${rows}"
done
echo "OK: Backup is restorable"
