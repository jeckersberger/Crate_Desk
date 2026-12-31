#!/bin/bash
# =============================================================================
# Holt die veröffentlichte Scanner-App von GitHub nach scanner-releases/.
# Danach in CrateDesk unter Einstellungen → Scanner-Geräte "Scanner aktualisieren".
# Die Geräte installieren nur Dateien, die mit dem Schlüssel der App signiert sind.
# =============================================================================
set -euo pipefail

SOURCE="${SCANNER_RELEASE_URL:-https://github.com/jeckersberger/Crate_Desk/releases/download/scanner}"
cd "$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd)"
TARGET="${RELEASES_DIR:-scanner-releases}"

fail() { echo "FEHLER: $*" >&2; exit 1; }
field() { sed -nE "s/.*\"$1\": *\"?([A-Za-z0-9._-]+)\"?.*/\1/p" "$2" | head -1; }

mkdir -p "${TARGET}"
TEMP="$(mktemp -d "${TARGET}/.fetch.XXXXXX")"
trap 'rm -rf "${TEMP}"' EXIT

STATUS="$(curl -sSL --max-time 30 --max-filesize 16384 -o "${TEMP}/latest.json" -w '%{http_code}' "${SOURCE}/latest.json")" || fail "GitHub ist nicht erreichbar."
if [ "${STATUS}" = 404 ]; then echo "Auf GitHub ist noch keine Scanner-App veröffentlicht."; exit 0; fi
[ "${STATUS}" = 200 ] || fail "Die Versionsangabe der Scanner-App ist nicht lesbar (HTTP ${STATUS})."

VERSION="$(field version "${TEMP}/latest.json")"; CODE="$(field version_code "${TEMP}/latest.json")"
FILE="$(field file "${TEMP}/latest.json")"; SIZE="$(field size "${TEMP}/latest.json")"; SHA256="$(field sha256 "${TEMP}/latest.json")"
[[ "${CODE}" =~ ^[1-9][0-9]{0,8}$ && "${SIZE}" =~ ^[1-9][0-9]{0,8}$ && "${SHA256}" =~ ^[0-9a-f]{64}$ ]] || fail "Die Versionsangabe der Scanner-App ist unvollständig."
[[ "${FILE}" =~ ^[A-Za-z0-9][A-Za-z0-9._-]{0,127}\.apk$ && "${VERSION}" =~ ^[0-9.]{1,40}$ ]] || fail "Unerwarteter Dateiname der Scanner-App."

if [ -e "${TARGET}/latest.json" ]; then
    OLD="$(field version_code "${TARGET}/latest.json")"
    [[ "${OLD}" =~ ^[0-9]+$ ]] || fail "${TARGET}/latest.json ist nicht lesbar. Bitte prüfen."
    if [ "${CODE}" -le "${OLD}" ]; then echo "Die Scanner-App ist aktuell ($(field version "${TARGET}/latest.json"))."; exit 0; fi
fi

curl -fsSL --max-time 900 --max-filesize "${SIZE}" -o "${TEMP}/app.apk" "${SOURCE}/${FILE}" || fail "Die Scanner-App konnte nicht geladen werden."
[ "$(wc -c <"${TEMP}/app.apk" | tr -d ' ')" = "${SIZE}" ] || fail "Die geladene Datei hat nicht die angekündigte Größe."
[ "$(sha256sum <"${TEMP}/app.apk" | cut -d' ' -f1)" = "${SHA256}" ] || fail "Die Prüfsumme der Scanner-App stimmt nicht."

# latest.json zuletzt: sie verweist nie auf eine fehlende oder halbe Datei.
chmod 755 "${TARGET}"
chmod 644 "${TEMP}/app.apk" "${TEMP}/latest.json"
mv -f "${TEMP}/app.apk" "${TARGET}/${FILE}"
mv -f "${TEMP}/latest.json" "${TARGET}/latest.json"
echo "Scanner-App ${VERSION} liegt bereit. Update anstoßen: Einstellungen → Scanner-Geräte."
