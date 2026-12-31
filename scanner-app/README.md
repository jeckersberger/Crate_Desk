# CrateDesk Scanner

Android-App (Kotlin) für Ausgabe, Rücknahme, Inventur, Umlagerung und RFID-Zuordnung mit CrateDesk.
Dazu kommen „Mein Tag“ mit Einsätzen, Touren und Aufgaben, Zählerstände, Reinigung und Fotos.
Ausgabe und Rücknahme funktionieren auch ohne Netz; „Mein Tag“, Zählerstände und Reinigung brauchen eine Verbindung.
Mindestens Android 9 (API 28). Zielgerät ist das Urovo RFIDUH7-PRO.

## Bauen und prüfen

Voraussetzungen: JDK 17 oder neuer, Android SDK 35 (`ANDROID_HOME` oder `sdk.dir` in `local.properties`).

```bash
./gradlew testDebugUnitTest assembleDebug lintDebug
```

Der RFID-Treiber `rfiddrive-release.aar` gehört dem Hersteller des Geräts und liegt deshalb nicht im Repository. Er
stammt aus dem Entwicklerpaket (SDK) zum Gerät und gehört nach `app/libs/`. Ohne ihn lässt sich die App bauen und
testen, sie liest dann aber nur Barcodes. Ein Release ohne Treiber bricht mit einer Meldung ab.

## Release bauen

Android installiert ein Update nur, wenn es mit **demselben** Schlüssel signiert ist wie die installierte App.
Der Schlüssel gehört deshalb nicht ins Repository, muss aber dauerhaft und mit Sicherung aufbewahrt werden.
Geht er verloren, muss die App auf jedem Gerät deinstalliert und neu installiert werden. Nicht übertragene
Buchungen auf dem Gerät gehen dabei verloren.

1. Einmalig einen Schlüssel anlegen, falls es noch keinen gibt (Passwort wird abgefragt):

   ```bash
   keytool -genkeypair -keystore /sicherer/ort/cratedesk-scanner.jks -alias cratedesk-scanner -keyalg RSA -keysize 4096 -validity 10000
   ```

2. Vier Angaben in `local.properties` (wird von Git ignoriert) oder als gleichnamige Umgebungsvariablen setzen:

   | Name | Inhalt |
   |---|---|
   | `RELEASE_STORE_FILE` | Pfad der Schlüsseldatei, unter Windows mit `/` |
   | `RELEASE_STORE_PASSWORD` | Passwort der Schlüsseldatei |
   | `RELEASE_KEY_ALIAS` | Name des Schlüssels |
   | `RELEASE_KEY_PASSWORD` | Passwort des Schlüssels |

3. Die Nummer in `VERSION` erhöhen und die Änderungen in `CHANGELOG.md` eintragen.
4. `./gradlew assembleRelease` ausführen. Ergebnis: `app/build/outputs/apk/release/app-release.apk`.
   Fehlt eine Angabe, bricht der Build mit einer Meldung ab.
5. Im Hauptordner von CrateDesk die Dateien für das Update erzeugen (`ANDROID_HOME` muss gesetzt sein):
   `RELEASES_DIR=/pfad/ausgabe bash scripts/publish-scanner.sh /pfad/app-release.apk`. Das Skript prüft die APK und
   legt sie mit `latest.json` im Ausgabeordner ab.
6. Beide Dateien bei GitHub in die Veröffentlichung `scanner` hochladen, zuerst die App. Die Server holen sie von dort:

   ```bash
   gh release create scanner --latest=false --title "Scanner-App" --notes "Aktuelle Scanner-App"   # nur beim ersten Mal
   gh release upload scanner /pfad/ausgabe/*.apk
   gh release upload scanner /pfad/ausgabe/latest.json --clobber
   ```

## Update auf die Geräte bringen

1. Der CrateDesk-Server sucht täglich auf GitHub nach einer neuen Version und zeigt sie unter Einstellungen → Updates.
2. `bash scripts/fetch-scanner.sh` auf dem Server holt die App; `bash scripts/deploy.sh` macht das bei jedem
   Server-Update mit.
3. Einstellungen → Scanner-Geräte → „Scanner aktualisieren“. Jedes Gerät mit älterer Version lädt die App, sobald es
   das nächste Mal Verbindung hat. Am Gerät muss die Installation einmal bestätigt werden; das verlangt Android.
   Beim ersten Mal muss dort außerdem „Unbekannte Apps installieren“ für CrateDesk erlaubt werden.

Zusätzlich fragt die App selbst einmal täglich ihren Server (`<Server-Adresse>/scanner-app/latest.json`). Die Dateien
dort sind ohne Anmeldung abrufbar. Vor der Installation prüft die App Größe und Prüfsumme (Pflicht), den Paketnamen,
die höhere Versionsnummer und dass die Datei mit demselben Schlüssel signiert ist wie die installierte App.
Weiterleitungen folgt sie nicht.

Versionen bis 2.3.14 suchen Updates noch auf GitHub. Diese Geräte einmalig von Hand aktualisieren.

## Server-Adresse

HTTPS ist Pflicht. `http://` nimmt die App nur für Adressen im lokalen Netz an (z. B. `192.168.…`, `10.…`,
`.local`, `.lan`), weil dort oft kein öffentlich gültiges Zertifikat möglich ist. In diesem Fall kann jeder im
selben Netz die Anmeldung mitlesen; ein eigenes WLAN für das Lager ist dann ratsam.

## Sprachen

Deutsch steht in `app/src/main/res/values`, jede weitere Sprache in einem eigenen Ordner wie `values-en`. Für eine neue
Sprache genügt ein Ordner `values-xx` mit allen Texten aus `values/strings*.xml`; sie erscheint danach von selbst in den
Einstellungen. Fehlt ein Text oder passt ein Platzhalter nicht, brechen `testDebugUnitTest` und `lintDebug` ab.
Meldungen, die der Server schickt, bleiben in der Sprache des Servers.

## Offline

Projekte, Packlisten, Lagerplätze und der Bestand der geplanten Geräte werden je Server und Konto auf dem Gerät
aufgehoben: jede geöffnete Packliste und bei jeder neuen Verbindung bis zu fünf Projekte, die laufen oder in den
nächsten drei Tagen beginnen. Ohne Verbindung zeigt die App diesen Stand mit Datum und zieht eigene, noch nicht
gesendete Buchungen ab. Nach 14 Tagen verfällt er. Antwortet der Server mit einem Fehler, gilt der Fehler.

Buchungen werden vor dem Senden auf dem Gerät gespeichert und behalten ihre Kennung, damit der Server
Wiederholungen erkennt. Vom Server abgelehnte Buchungen bleiben mit Begründung in der Offline-Warteschlange,
bis sie dort ausdrücklich entfernt werden. Vor einem Gerätetausch muss die Warteschlange leer sein: Android-
Sicherung und Geräteübertragung sind für diese App abgeschaltet.
