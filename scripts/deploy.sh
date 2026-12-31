#!/bin/bash
# =============================================================================
# CrateDesk aktualisieren: sichern, Sicherung proben, neue Version holen, starten.
#
# Im CrateDesk-Ordner: bash scripts/deploy.sh [version|branch]
# Ohne Angabe: die auf GitHub main veröffentlichte Version.
# =============================================================================
set -euo pipefail

# Git-Installation: Version, sonst Branch oder (für den Rückweg) ein früherer Stand. TARGET_KIND sagt, ob es fertige Pakete geben kann.
checkout_git() {
    git fetch --quiet --tags origin
    if git rev-parse --verify --quiet "refs/tags/v${1#v}^{commit}" >/dev/null; then
        git checkout --quiet --detach "refs/tags/v${1#v}"
        TARGET_KIND=release
    else
        git checkout --quiet --detach "$(git rev-parse --verify --quiet "refs/remotes/origin/$1^{commit}" || git rev-parse --verify "$1^{commit}")"
        TARGET_KIND=branch
    fi
}

# Installation ohne Git (NAS): Archiv der Version über den Ordner legen.
# .env, keys/, backups/ und scanner-releases/ sind nicht im Archiv und bleiben unberührt.
unpack_release() {
    local archive
    [[ "$1" =~ ^v?[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "ERROR: Ohne Git sind nur Versionsnummern möglich: $1" >&2; return 1; }
    archive="$(mktemp)"
    if ! curl -fsSL "https://github.com/${REPOSITORY}/archive/refs/tags/v${1#v}.tar.gz" -o "${archive}" || ! tar -tzf "${archive}" >/dev/null; then
        rm -f "${archive}"
        echo "ERROR: Version $1 konnte nicht geladen werden. Eine neue Version ist erst einige Minuten nach dem Hochladen fertig." >&2
        return 1
    fi
    tar -xzf "${archive}" --strip-components=1
    rm -f "${archive}"
    TARGET_KIND=release
}

main() {
    cd "$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
    # shellcheck source=scripts/common.sh
    . scripts/common.sh
    local ref="${1:-}" previous latest="" version
    if [ -z "${ref}" ]; then
        ref="$(curl -fsSL "${RAW}/VERSION" | tr -d '[:space:]')" || { echo "ERROR: GitHub ist nicht erreichbar." >&2; exit 1; }
    fi
    previous="$(tr -d '[:space:]' <VERSION 2>/dev/null || true)"
    echo "=== CrateDesk: ${previous:-unbekannt} -> ${ref} ($(date '+%Y-%m-%d %H:%M')) ==="
    [ -s .env ] || { echo "ERROR: .env fehlt. Erstinstallation: bash scripts/install.sh" >&2; exit 1; }

    if [ -e .git ]; then
        if [ -n "$(git status --porcelain --untracked-files=no)" ]; then
            echo "ERROR: Auf dem Server wurden Dateien geaendert. Erst sichern oder verwerfen:" >&2
            git status --short --untracked-files=no >&2
            exit 1
        fi
        previous="$(git rev-parse HEAD)"
    fi

    echo "=== 1/6 Sicherung anlegen und Wiederherstellung proben ==="
    if [ "$(docker inspect -f '{{.State.Running}}' "${CONTAINER_NAME:-cratedesk-postgres}" 2>/dev/null)" = true ]; then
        BACKUP_DIR="${BACKUP_DIR:-${PWD}/backups}"
        export BACKUP_DIR
        bash scripts/backup.sh
        latest="$(ls -t "${BACKUP_DIR}"/cratedesk_*.sql.gz | head -1)"
        DB_USER="$(docker exec "${CONTAINER_NAME:-cratedesk-postgres}" printenv POSTGRES_USER)" bash scripts/verify-backup.sh "${latest}"
    else
        echo "Datenbank laeuft nicht: keine Sicherung moeglich."
    fi

    echo "=== 2/6 Version holen ==="
    TARGET_KIND=branch
    if [ -e .git ]; then checkout_git "${ref}"; else unpack_release "${ref}"; fi
    # shellcheck source=scripts/common.sh
    . scripts/common.sh
    version="$(tr -d '[:space:]' <VERSION)"
    [ "${TARGET_KIND}" = release ] || version=local
    set_env CRATEDESK_VERSION "${version}"

    echo "=== 3/6 Konfiguration pruefen ==="
    docker compose config --quiet
    for key in keys/private.pem keys/public.pem; do
        [ -s "${key}" ] || { echo "ERROR: ${key} fehlt" >&2; exit 1; }
    done

    echo "=== 4/6 Pakete holen oder bauen ==="
    fetch_or_build "${TARGET_KIND}"

    echo "=== 5/6 Starten ==="
    docker compose up -d --remove-orphans

    echo "=== 6/6 Warten, bis alle Dienste antworten ==="
    if ! wait_ready 60; then
        docker compose ps --format "table {{.Name}}\t{{.Status}}"
        echo "ERROR: Nicht bereit:${PENDING}" >&2
        echo "Logs: docker compose logs --tail 50${PENDING}" >&2
        echo "Zurueck zur vorigen Version: bash scripts/deploy.sh ${previous:-<version>}" >&2
        echo "Datenbankaenderungen macht das nicht rueckgaengig; dafuer scripts/restore.sh mit ${latest:-der letzten Sicherung}." >&2
        exit 1
    fi
    docker compose ps --format "table {{.Name}}\t{{.Status}}"
    bash scripts/fetch-scanner.sh || echo "Hinweis: Die Scanner-App wurde nicht aktualisiert."
    echo "=== Fertig: $(tr -d '[:space:]' <VERSION) ==="
}

# Erst vollständig lesen, dann ausführen: das Update ersetzt auch dieses Skript.
main "$@"; exit $?
