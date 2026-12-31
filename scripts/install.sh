#!/bin/bash
# =============================================================================
# CrateDesk auf einem Server oder NAS mit Docker einrichten.
#
#   curl -fsSL https://raw.githubusercontent.com/jeckersberger/Crate_Desk/main/scripts/install.sh | bash
#
# Ohne Rückfragen: CRATEDESK_PORT=8090 CRATEDESK_URL=https://lager.example.de CRATEDESK_YES=1
# Ordner: CRATEDESK_DIR, sonst ./cratedesk. Vorhandene Passwörter und Schlüssel bleiben unverändert.
# =============================================================================
set -euo pipefail

fail() { echo "FEHLER: $*" >&2; exit 1; }

port_free() { ! (exec 3<>"/dev/tcp/127.0.0.1/$1") 2>/dev/null; }

first_free() {
    local port
    for port in "$@"; do
        if port_free "${port}"; then echo "${port}"; return; fi
    done
    fail "Keiner dieser Ports ist frei: $*"
}

# Fragt am Terminal, auch wenn das Skript über eine Pipe kommt.
ask() {
    local answer=""
    if [ -z "${CRATEDESK_YES:-}" ] && { true </dev/tty; } 2>/dev/null; then
        read -r -p "$1 [$2]: " answer </dev/tty
    fi
    echo "${answer:-$2}"
}

local_address() {
    local address
    address="$(ip -4 route get 1.1.1.1 2>/dev/null | sed -nE 's/.* src ([0-9.]+).*/\1/p' | head -1)"
    [ -n "${address}" ] || address="$(hostname -I 2>/dev/null | awk '{print $1}')"
    echo "${address:-127.0.0.1}"
}

check_tools() {
    local tool
    for tool in docker openssl curl tar; do
        command -v "${tool}" >/dev/null || fail "${tool} fehlt auf diesem Gerät."
    done
    docker info >/dev/null 2>&1 || fail "Docker läuft nicht oder der Zugriff fehlt. Auf einem NAS als Administrator mit 'sudo bash' ausführen."
    docker compose version >/dev/null 2>&1 || fail "Docker Compose fehlt. Unter Synology den Container Manager installieren."
}

# Nur veröffentlichte Versionen installieren, nie einen halben Zwischenstand.
download() {
    local version
    version="$(curl -fsSL "https://raw.githubusercontent.com/jeckersberger/Crate_Desk/main/VERSION" | tr -d '[:space:]')"
    [[ "${version}" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "Die aktuelle Versionsnummer ist nicht lesbar."
    echo "Lade CrateDesk ${version} nach $1"
    mkdir -p "$1"
    curl -fsSL "https://github.com/jeckersberger/Crate_Desk/archive/refs/tags/v${version}.tar.gz" \
        | tar -xz --strip-components=1 -C "$1" || fail "Version ${version} konnte nicht geladen werden."
}

write_env() {
    local port url allow_http=false
    port="${CRATEDESK_PORT:-$(ask "Port für CrateDesk" "$(first_free 80 8090 8091 8092)")}"
    [[ "${port}" =~ ^[0-9]{1,5}$ ]] && [ "${port}" -ge 1 ] && [ "${port}" -le 65535 ] || fail "Ungültiger Port: ${port}"
    port_free "${port}" || fail "Port ${port} ist schon belegt."
    url="http://$(local_address)"
    [ "${port}" = 80 ] || url="${url}:${port}"
    url="${CRATEDESK_URL:-$(ask "Adresse, unter der CrateDesk aufgerufen wird" "${url}")}"
    url="${url%/}"
    [[ "${url}" =~ ^https?://[A-Za-z0-9.:-]+$ ]] || fail "Die Adresse muss wie http://192.168.1.20:8090 oder https://lager.example.de aussehen."
    [[ "${url}" == http://* ]] && allow_http=true
    (
        umask 077
        cat >.env <<ENV
# Von scripts/install.sh erzeugt. Diese Datei und den Ordner keys/ getrennt sichern:
# Ohne sie lassen sich Sicherungen und gespeicherte Mail-Zugänge nicht mehr verwenden.
COMPOSE_PROJECT_NAME=cratedesk
CRATEDESK_VERSION=$(tr -d '[:space:]' <VERSION)
PUBLIC_APP_URL=${url}
PUBLIC_APP_URL_ALLOW_LOCAL_HTTP=${allow_http}
TRAEFIK_HTTP_PORT=${port}
TRAEFIK_DASHBOARD_PORT=$(first_free 8080 18080 28080)
POSTGRES_PORT=$(first_free 5432 15432 25432)
REDIS_PORT=$(first_free 6379 16379 26379)
POSTGRES_USER=cratedesk
POSTGRES_PASSWORD=$(openssl rand -hex 24)
REDIS_PASSWORD=$(openssl rand -hex 24)
SMTP_ENCRYPTION_KEY=$(openssl rand -base64 32)
FEDERATION_ENCRYPTION_KEY=$(openssl rand -base64 32)
FEDERATION_ALLOW_PRIVATE=false
MAIL_SERVICE_CREDENTIAL=$(openssl rand -hex 32)
NOTIFICATION_SERVICE_CREDENTIAL=$(openssl rand -hex 32)
ENV
    )
}

write_keys() {
    mkdir -p keys scanner-releases backups
    [ -s keys/private.pem ] && [ -s keys/public.pem ] && return
    [ ! -e keys/private.pem ] || fail "keys/private.pem ist vorhanden, keys/public.pem fehlt. Bitte prüfen."
    (
        umask 077
        openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out keys/private.pem 2>/dev/null
        openssl pkey -in keys/private.pem -pubout -out keys/public.pem
    )
}

main() {
    check_tools
    local here directory
    here="$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]:-.}")/.." 2>/dev/null && pwd || true)"
    if [ -n "${BASH_SOURCE[0]:-}" ] && [ -f "${here}/docker-compose.yml" ] && [ -f "${here}/scripts/common.sh" ]; then
        directory="${here}"
    else
        directory="${CRATEDESK_DIR:-${PWD}/cratedesk}"
        [ -f "${directory}/docker-compose.yml" ] || download "${directory}"
    fi
    cd "${directory}"
    # shellcheck source=scripts/common.sh
    . scripts/common.sh

    if [ -s .env ]; then echo "Einstellungen aus ${directory}/.env werden beibehalten."; else write_env; fi
    write_keys
    docker compose config --quiet

    echo "=== Pakete holen ==="
    fetch_or_build release
    echo "=== Starten ==="
    docker compose up -d --remove-orphans
    wait_ready 90 || fail "Nicht bereit:${PENDING}. Meldungen anzeigen: docker compose logs --tail 50${PENDING}"
    bash scripts/fetch-scanner.sh || echo "Hinweis: Die Scanner-App lässt sich später mit 'bash scripts/fetch-scanner.sh' laden."

    local url token
    url="$(sed -n 's/^PUBLIC_APP_URL=//p' .env)"
    token="$(docker compose logs --no-color --no-log-prefix auth 2>/dev/null \
        | sed -E 's/\x1b\[[0-9;]*m//g' | sed -nE 's/.*setup_token"?[=:]"?([^" ]+).*/\1/p' | tail -1 || true)"
    # Nach der Ersteinrichtung steht das Token noch in den Meldungen, gilt aber nicht mehr.
    if curl -fsS -m 10 "http://127.0.0.1:$(sed -n 's/^TRAEFIK_HTTP_PORT=//p' .env)/api/v1/setup/status" 2>/dev/null \
        | grep -q '"is_completed":true'; then token=""; fi
    echo
    echo "CrateDesk läuft: ${url}"
    [ -z "${token}" ] || echo "Token für die Ersteinrichtung im Browser: ${token}"
    echo "Ordner: ${directory}"
    echo "Bitte ${directory}/.env und ${directory}/keys an einem sicheren Ort aufbewahren."
    if [[ "${url}" == http://* ]]; then
        echo "Hinweis: Ohne HTTPS funktionieren Kamera-Scan und Offline-Betrieb im Browser nicht. Anleitung: README.md, Abschnitt HTTPS."
    fi
}

# Erst vollständig lesen, dann ausführen: eine abgebrochene Übertragung startet nichts.
main "$@"
