# shellcheck shell=bash
# Gemeinsame Schritte von install.sh und deploy.sh. Wird im CrateDesk-Ordner eingebunden.

REPOSITORY="jeckersberger/Crate_Desk"
# shellcheck disable=SC2034 # von deploy.sh verwendet
RAW="https://raw.githubusercontent.com/${REPOSITORY}/main"

app_services() { docker compose config --services | grep -vxE 'postgres|redis|traefik'; }

# Setzt einen Wert in .env, ohne die übrigen Zeilen anzufassen.
set_env() {
    local temp
    temp="$(mktemp .env.XXXXXX)"
    { grep -v "^$1=" .env || true; printf '%s=%s\n' "$1" "$2"; } >"${temp}"
    chmod 600 "${temp}"
    mv -f "${temp}" .env
}

# Ergänzt Schlüssel, die eine ältere Installation noch nicht hat. Vorhandene bleiben unverändert.
# Wird von fetch_or_build gerufen, weil beim Update noch das deploy.sh der alten Version läuft.
add_missing_keys() {
    local name
    for name in FEDERATION_ENCRYPTION_KEY SMTP_ENCRYPTION_KEY; do
        grep -qE "^${name}=.+" .env || set_env "${name}" "$(openssl rand -base64 32)"
    done
    for name in MAIL_SERVICE_CREDENTIAL NOTIFICATION_SERVICE_CREDENTIAL; do
        grep -qE "^${name}=.+" .env || set_env "${name}" "$(openssl rand -hex 32)"
    done
}

# Holt die fertigen Pakete dieser Version. Ohne sie wird auf dem Gerät gebaut, nacheinander,
# damit kleine Server (4 GB RAM) nicht überlaufen.
fetch_or_build() {
    add_missing_keys
    docker compose pull --quiet postgres redis traefik
    if [ "$1" = "release" ]; then
        # shellcheck disable=SC2046
        if docker compose pull --quiet $(app_services); then
            echo "  Fertige Pakete geladen."
            return
        fi
        echo "  Keine fertigen Pakete verfügbar, baue auf diesem Gerät (dauert länger)."
    fi
    local service
    for service in $(app_services); do
        echo "  ${service}"
        docker compose build --quiet "${service}"
    done
}

# Wartet, bis alle Dienste antworten. PENDING enthält danach die Dienste ohne Antwort.
wait_ready() {
    local still service
    PENDING="$(app_services | grep -vx frontend | tr '\n' ' ')"
    for _ in $(seq "${1:-60}"); do
        still=""
        for service in ${PENDING}; do
            # shellcheck disable=SC2016
            docker compose exec -T "${service}" sh -c 'wget -qO /dev/null -T 3 "http://127.0.0.1:${PORT}/health"' </dev/null 2>/dev/null \
                || still="${still} ${service}"
        done
        PENDING="${still}"
        [ -z "${PENDING}" ] && return 0
        sleep 2
    done
    return 1
}
