#!/bin/bash
# =============================================================================
# CrateDesk — Neue Version der Scanner-App veroeffentlichen
# Prueft eine Release-APK und legt sie mit latest.json in scanner-releases/ ab.
# Der Webserver liefert den Ordner sofort unter /scanner-app/ aus.
#
# Usage: bash scripts/publish-scanner.sh /pfad/app-release.apk
# Benoetigt aapt und apksigner (Ubuntu: apt install aapt apksigner) oder ANDROID_HOME.
# RELEASES_DIR: anderer Zielordner (Standard: scanner-releases/ neben scripts/)
# =============================================================================
set -euo pipefail

PACKAGE="com.rentflow.scanner"
fail() { echo "ERROR: $*" >&2; exit 1; }

[ $# -eq 1 ] || fail "Usage: bash scripts/publish-scanner.sh /pfad/app-release.apk"
[ -s "$1" ] || fail "Datei fehlt oder ist leer: $1"
ROOT="$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
RELEASES_DIR="${RELEASES_DIR:-${ROOT}/scanner-releases}"
LATEST="${RELEASES_DIR}/latest.json"

# Werkzeug aus dem Suchpfad, sonst aus den neuesten Build-Tools des Android-SDK.
tool() {
    local name candidate found=""
    for name in "$@"; do
        if command -v "${name}" >/dev/null 2>&1; then command -v "${name}"; return; fi
    done
    if [ -n "${ANDROID_HOME:-}" ]; then
        while IFS= read -r candidate; do found="${candidate}"; done < <(
            for name in "$@"; do ls -d "${ANDROID_HOME}"/build-tools/*/"${name}" 2>/dev/null || true; done | sort -V)
    fi
    [ -n "${found}" ] || fail "$1 nicht gefunden. Ubuntu: apt install aapt apksigner, sonst ANDROID_HOME setzen."
    echo "${found}"
}
AAPT="$(tool aapt aapt.exe)"
APKSIGNER="$(tool apksigner apksigner.bat)"

# Fingerabdruck des Signaturzertifikats; bricht bei fehlender oder ungueltiger Signatur ab.
signer() {
    local report
    report="$("${APKSIGNER}" verify --print-certs "$1" 2>&1)" || { echo "${report}" >&2; return 1; }
    if grep -q "certificate DN:.*CN=Android Debug" <<<"${report}"; then
        echo "Datei ist mit dem Debug-Schluessel signiert" >&2
        return 1
    fi
    grep -oE "Signer #1 certificate SHA-256 digest: [0-9a-f]{64}" <<<"${report}" | grep -oE "[0-9a-f]{64}$"
}

mkdir -p "${RELEASES_DIR}"
TEMP="$(mktemp -d "${RELEASES_DIR}/.publish.XXXXXX")"
trap 'rm -rf "${TEMP}"' EXIT
# Erst kopieren, dann pruefen: geprueft wird genau die Datei, die ausgeliefert wird.
cp -- "$1" "${TEMP}/app.apk"

BADGING="$("${AAPT}" dump badging "${TEMP}/app.apk" 2>/dev/null)" || fail "Keine lesbare Android-App: $1"
IDENTITY="$(head -1 <<<"${BADGING}")"
field() { sed -nE "s/^package:.* $1='([^']*)'.*/\1/p" <<<"${IDENTITY}"; }
NAME="$(field name)"; CODE="$(field versionCode)"; VERSION="$(field versionName)"

[ "${NAME}" = "${PACKAGE}" ] || fail "Falsche App: ${NAME:-unbekannt} statt ${PACKAGE}"
[[ "${CODE}" =~ ^[1-9][0-9]{0,8}$ ]] || fail "versionCode nicht lesbar: ${CODE}"
[[ "${VERSION}" =~ ^[0-9]{1,9}(\.[0-9]{1,9}){0,3}$ ]] || fail "versionName muss aus Zahlen und Punkten bestehen: ${VERSION}"
if grep -q "^application-debuggable" <<<"${BADGING}"; then fail "Debug-Build. Bitte ./gradlew assembleRelease verwenden."; fi
SIGNER="$(signer "${TEMP}/app.apk")" || fail "Signatur nicht verwendbar."

if [ -e "${LATEST}" ]; then
    OLD_CODE="$(sed -nE 's/.*"version_code": *([0-9]+).*/\1/p' "${LATEST}")"
    OLD_FILE="$(sed -nE 's/.*"file": *"([A-Za-z0-9._-]+)".*/\1/p' "${LATEST}")"
    [ -n "${OLD_CODE}" ] || fail "${LATEST} ist nicht lesbar. Bitte pruefen."
    [ "${CODE}" -gt "${OLD_CODE}" ] || fail "versionCode ${CODE} ist nicht hoeher als der veroeffentlichte ${OLD_CODE}."
    if [ -n "${OLD_FILE}" ] && [ -s "${RELEASES_DIR}/${OLD_FILE}" ]; then
        OLD_SIGNER="$(signer "${RELEASES_DIR}/${OLD_FILE}")" || fail "Signatur der bisherigen Version nicht lesbar."
        [ "${SIGNER}" = "${OLD_SIGNER}" ] || fail "Anderer Signaturschluessel als bisher. Die Geraete wuerden das Update ablehnen."
    else
        echo "WARNUNG: Bisherige APK fehlt, Signaturschluessel konnte nicht verglichen werden." >&2
    fi
fi

FILE="cratedesk-scanner-${VERSION}-${CODE}.apk"
SIZE="$(wc -c <"${TEMP}/app.apk" | tr -d ' ')"
SHA256="$(sha256sum <"${TEMP}/app.apk" | cut -d' ' -f1)"
[ "${SIZE}" -le $((300 * 1024 * 1024)) ] || fail "Datei ist groesser als 300 MB; die App wuerde sie ablehnen."
printf '{"version": "%s", "version_code": %s, "file": "%s", "size": %s, "sha256": "%s"}\n' \
    "${VERSION}" "${CODE}" "${FILE}" "${SIZE}" "${SHA256}" >"${TEMP}/latest.json"

# latest.json zuletzt: sie verweist nie auf eine fehlende oder halbe Datei.
chmod 755 "${RELEASES_DIR}"
chmod 644 "${TEMP}/app.apk" "${TEMP}/latest.json"
mv -f "${TEMP}/app.apk" "${RELEASES_DIR}/${FILE}"
mv -f "${TEMP}/latest.json" "${LATEST}"

echo "Veroeffentlicht: Version ${VERSION} (${CODE}), ${SIZE} Bytes"
echo "SHA-256 Datei:       ${SHA256}"
echo "SHA-256 Zertifikat:  ${SIGNER}"
