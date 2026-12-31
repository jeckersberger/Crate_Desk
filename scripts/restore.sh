#!/bin/bash
set -euo pipefail

# CrateDesk Database Restore Script
# Usage: RESTORE_CONFIRMED=YES ./restore.sh <backup-file.sql.gz>

BACKUP_FILE="${1:?Usage: restore.sh <backup.sql.gz>}"
CONTAINER_NAME="${CONTAINER_NAME:-cratedesk-postgres}"
DB_USER="${DB_USER:-}"
if [ -z "${DB_USER}" ]; then
    DB_USER="$(docker exec "${CONTAINER_NAME}" printenv POSTGRES_USER 2>/dev/null || true)"
fi
DB_USER="${DB_USER:-cratedesk}"
SCRIPT_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
PROJECT_DIR="${PROJECT_DIR:-$(dirname "${SCRIPT_DIR}")}"

if [ ! -f "${BACKUP_FILE}" ]; then
    echo "ERROR: File not found: ${BACKUP_FILE}" >&2
    exit 1
fi

if [ "${RESTORE_CONFIRMED:-}" != "YES" ]; then
    echo "ERROR: Set RESTORE_CONFIRMED=YES after verifying the selected archive." >&2
    exit 1
fi

if ! gzip -t "${BACKUP_FILE}"; then
    echo "ERROR: Backup archive is corrupt" >&2
    exit 1
fi

HEADER_PROBE="$(gunzip -c "${BACKUP_FILE}" | head -c 65536 || true)"
case "${HEADER_PROBE}" in
*"PostgreSQL database cluster dump"*) ;;
*)
    echo "ERROR: File is not a PostgreSQL cluster backup" >&2
    exit 1
    ;;
esac

echo "========================================"
echo "  CrateDesk Database Restore"
echo "========================================"
echo "File:      ${BACKUP_FILE}"
echo "Container: ${CONTAINER_NAME}"
echo "User:      ${DB_USER}"
echo ""
echo "ACHTUNG: Alle Datenbanken werden ueberschrieben."
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Testing the archive in a throwaway database..."
DB_USER="${DB_USER}" bash "${SCRIPT_DIR}/verify-backup.sh" "${BACKUP_FILE}"
echo "[$(date '+%Y-%m-%d %H:%M:%S')] Creating pre-restore safety backup..."
NAS_HOST="" BACKUP_DIR="${PRE_RESTORE_BACKUP_DIR:-${PROJECT_DIR}/backups}" bash "${SCRIPT_DIR}/backup.sh"

cd "${PROJECT_DIR}"
SERVICES="$(docker compose config --services | grep -v '^postgres$' | tr '\n' ' ')"
restart_services() {
    echo "[$(date '+%Y-%m-%d %H:%M:%S')] Starting application services..."
    docker compose up -d
}
trap restart_services EXIT

echo "[$(date '+%Y-%m-%d %H:%M:%S')] Stopping application connections..."
# shellcheck disable=SC2086
docker compose stop ${SERVICES}
docker compose up -d postgres
docker exec "${CONTAINER_NAME}" psql -U "${DB_USER}" -d postgres -v ON_ERROR_STOP=1 -c \
    "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE pid <> pg_backend_pid() AND datname IS NOT NULL;" >/dev/null

echo "[$(date '+%Y-%m-%d %H:%M:%S')] Starting restore..."
if ! gunzip -c "${BACKUP_FILE}" | awk -v role="${DB_USER}" -f "${SCRIPT_DIR}/backup-roles.awk" \
    | docker exec -i "${CONTAINER_NAME}" psql -U "${DB_USER}" -d postgres -v ON_ERROR_STOP=1; then
    echo "ERROR: Restore failed; application services will be restarted" >&2
    exit 1
fi

echo "[$(date '+%Y-%m-%d %H:%M:%S')] Restore completed successfully"
