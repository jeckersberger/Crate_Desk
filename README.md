# CrateDesk

Selbstgehostete Verleihsoftware für die Veranstaltungstechnik.
Verwaltet Inventar, Projekte, Lager, Rechnungen, Crew, Transport und Werkstatt. Dazu gehört eine Scanner-App für Android-Handgeräte ([`scanner-app/`](scanner-app/README.md)).

## Hardwareanforderungen

| | Mindestens | Empfohlen |
|---|---|---|
| Prozessor | 2 Kerne, 64 Bit, Intel/AMD oder ARM | 4 Kerne |
| Arbeitsspeicher, Linux-Server oder NAS | 2 GB frei für CrateDesk | 4 GB frei |
| Arbeitsspeicher, Windows-Rechner | 8 GB insgesamt | 16 GB insgesamt |
| Speicherplatz | 10 GB (Windows: 20 GB) | SSD mit 50 GB, je nach Fotos und Sicherungen |
| Netzwerk | Verbindung im eigenen Netz | Kabel statt WLAN, feste Adresse im Router |

Gemessen auf einer Testinstallation mit wenigen Daten: Alle Dienste zusammen belegen im Leerlauf rund 450 MB Arbeitsspeicher,
die Programmpakete rund 2 GB auf der Platte. Beim Update liegen kurz zwei Versionen nebeneinander.
Ohne fertige Pakete baut das Gerät CrateDesk selbst. Dafür sind 4 GB Arbeitsspeicher und 20 GB Platz nötig.

- **Passende Geräte:** Mini-PC (z. B. mit Intel N100), Raspberry Pi 4 oder 5 mit 64-Bit-System und SSD, NAS mit Docker, gemieteter Server.
  Nicht geeignet sind NAS ohne Docker und Geräte mit 32-Bit-Prozessor.
- **Arbeitsplätze:** aktueller Chrome, Edge, Firefox oder Safari auf PC, Tablet oder Handy.
- **Scanner:** Android 9 oder neuer. Barcode und RFID über den eingebauten Leser sind für den Urovo DT50S entwickelt und dort geprüft.
- **Sicherungen** gehören zusätzlich auf ein zweites Gerät. CrateDesk kopiert sie auf Wunsch von selbst dorthin, siehe [Zweiter Speicherort](#zweiter-speicherort-für-sicherungen).

## Installation auf Server oder NAS

Nötig ist Docker mit Compose.
Ein Befehl richtet alles ein. Er fragt nur nach Port und Adresse, erzeugt alle Passwörter und Schlüssel selbst
und nennt am Ende die Adresse und das Token für die Ersteinrichtung im Browser:

```bash
curl -fsSL https://raw.githubusercontent.com/jeckersberger/Crate_Desk/main/scripts/install.sh | sudo bash
```

CrateDesk landet im Ordner `cratedesk` unterhalb des aktuellen Ordners. Vorher also dorthin wechseln, wo es liegen soll.

| Gerät | Vorbereitung |
|---|---|
| Linux-Server | [Docker Engine](https://docs.docker.com/engine/install/) installieren, dann `cd /opt` |
| Synology | „Container Manager“ im Paketzentrum installieren, SSH unter Systemsteuerung → Terminal einschalten, dann `cd /volume1/docker` |
| QNAP | „Container Station“ installieren, SSH einschalten, dann in einen Freigabeordner wechseln, z. B. `cd /share/Container` |
| Unraid | Plugin „Compose Manager“ installieren, Terminal öffnen, dann `cd /mnt/user/appdata` (ohne `sudo`) |

`.env` und `keys/` danach an einem sicheren Ort aufbewahren, getrennt von den Datensicherungen. Ohne sie lassen sich
Sicherungen und gespeicherte Mail-Zugänge nicht mehr verwenden. Ein erneuter Aufruf behält beides bei.

### Windows-Rechner oder Mini-PC

Windows 10 (22H2) oder Windows 11. PowerShell mit Rechtsklick „Als Administrator ausführen“ öffnen und eingeben:

```powershell
irm https://raw.githubusercontent.com/jeckersberger/Crate_Desk/main/scripts/install-windows.ps1 | iex
```

Das Skript prüft den Rechner, installiert bei Bedarf WSL mit Ubuntu und Docker Desktop, richtet CrateDesk ein, gibt den Port
im privaten Netz frei und legt Autostart und tägliche Sicherung an. Verlangt Windows zwischendurch einen Neustart, den Befehl
danach noch einmal ausführen. Mit `$env:CRATEDESK_CHECK = 1` davor prüft es nur und ändert nichts.

- CrateDesk läuft, sobald jemand an Windows angemeldet ist. Bei einem Mini-PC ohne Bildschirm deshalb die automatische Anmeldung einrichten.
- Aktualisieren: `wsl -d Ubuntu -u root -- bash /opt/cratedesk/scripts/deploy.sh`
- Docker Desktop ist für Privatpersonen und kleine Firmen kostenlos. Maßgeblich sind die Bedingungen von Docker.
- Dient der Mini-PC nur für CrateDesk, ist Linux darauf sparsamer und startet ohne Anmeldung.

### HTTPS

Im eigenen Netz läuft CrateDesk auch über `http://`. Die Browser erlauben den Kamera-Scan und den Betrieb ohne Netz
aber nur über HTTPS, und im selben Netz lässt sich die Anmeldung sonst mitlesen. Für HTTPS die Anfragen über den
Reverse-Proxy des NAS (Synology: Anmeldeportal → Erweitert) oder einen Cloudflare Tunnel an den gewählten Port leiten.
Danach in `.env` `PUBLIC_APP_URL=https://…` eintragen und `docker compose up -d` ausführen.
Den Port nicht direkt ins Internet freigeben. Zwei weitere Angaben in `.env` sind dann sinnvoll:

| Angabe | Bedeutung |
|---|---|
| `TRAEFIK_BIND_ADDRESS=127.0.0.1` | Der Port ist nur auf dem Gerät selbst erreichbar. Passt, wenn Reverse-Proxy oder Tunnel dort laufen. |
| `TRUSTED_PROXIES=192.168.1.5/32` | Adresse des Reverse-Proxys. Nur dann sieht CrateDesk die echten Absenderadressen, z. B. für die Anmeldesperre. |

### Mit Partnerfirmen verbinden

Zwei Firmen mit eigenem CrateDesk verbinden sich unter Partner & Zumietung → Partnerfirmen. Eine der beiden Seiten braucht eine https-Adresse aus dem Internet. Liegen beide im selben Netz oder VPN, auf beiden Servern `FEDERATION_ALLOW_PRIVATE=true` in `.env` eintragen. `FEDERATION_ENCRYPTION_KEY` legt die Installation selbst an; geht der Wert verloren, müssen alle Partner neu verbunden werden.

Danach legt jede Firma unter Freigaben fest, was Partner sehen und anfragen dürfen; ab Werk ist nichts freigegeben. Geräte ausleihen: Partner & Zumietung → Beim Partner suchen. Gesuchte Zeiten gelten auf die Minute, abgerechnet wird nach Tagen.

Personal anfragen geht auf demselben Weg, zum Beispiel „1 × Lichttechniker, Freitag 14:00 bis Samstag 02:00“. Der Partner teilt intern jemanden ein; im Kalender und in den Aufgaben steht der Einsatz dann von selbst. Die anfragende Firma sieht nur Position, Zeit und Preis, keine Namen.

## Versionen und Updates

Die Versionsnummer steht in `VERSION`, die Änderungen stehen in `CHANGELOG.md`. CrateDesk vergleicht beides einmal täglich
mit dem Zweig `main` auf GitHub und zeigt Administratoren neue Versionen an (abschaltbar mit `UPDATE_CHECK=off` in `.env`).
Von selbst wird nichts installiert. Einspielen auf dem Server im CrateDesk-Ordner:

```bash
bash scripts/deploy.sh
```

Das Skript sichert die Daten, probt die Wiederherstellung, holt die neue Version und die neueste Scanner-App.
Die Scanner aktualisiert man danach unter Einstellungen → Scanner-Geräte.

**Neue Version veröffentlichen:** Nummer in `VERSION` erhöhen, Änderungen in `CHANGELOG.md` eintragen und nach `main`
hochladen. Sind alle Tests bestanden, erstellt GitHub die fertigen Pakete, das Tag und die Veröffentlichung.

| Stelle | Wann erhöhen |
|---|---|
| erste (3.0.0) | Umstellung, bei der beim Update etwas zu beachten ist |
| zweite (2.1.0) | neue Funktionen |
| dritte (1.0.1) | nur Fehlerbehebungen |

## Betrieb

| Aufgabe | Befehl |
|---|---|
| Update mit Sicherung und Probe-Wiederherstellung | `bash scripts/deploy.sh` (oder mit Versionsnummer) |
| Sicherung von Hand | `bash scripts/backup.sh` |
| Tägliche Sicherung | `bash scripts/backup.sh` täglich starten: am NAS im Aufgabenplaner, am Server mit `crontab -e`: `0 3 * * * bash /pfad/zu/cratedesk/scripts/backup.sh` |
| Sicherung prüfen | `bash scripts/verify-backup.sh <datei>` |
| Wiederherstellen | `RESTORE_CONFIRMED=YES bash scripts/restore.sh <datei>` (überschreibt die laufenden Daten) |
| Der einzige Administrator hat Handy und Wiederherstellungscodes verloren | `docker compose exec auth /app/app two-factor-reset <firmenkennung> <e-mail>`, danach mit dem Passwort anmelden und den zweiten Schritt neu einrichten |
| Veröffentlichte Scanner-App holen | `bash scripts/fetch-scanner.sh` |
| Eigene Scanner-App bereitstellen | `bash scripts/publish-scanner.sh <apk>` |

Gibt es noch einen anderen Administrator, setzt er den zweiten Schritt unter Einstellungen, Benutzer zurück. `SMTP_ENCRYPTION_KEY`
verschlüsselt neben den E-Mail-Zugängen auch die Schlüssel der Authenticator-Apps und die Kennwörter des zweiten Speicherorts: Den Wert nicht ändern und getrennt von den
Datensicherungen aufbewahren. Ohne ihn gelten nur noch Wiederherstellungscodes und der Befehl oben.

### Zweiter Speicherort für Sicherungen

CrateDesk sichert täglich um 02:30 Uhr auf denselben Server. Unter Einstellungen, Backups, „Zweiter Speicherort“ lässt sich
zusätzlich ein Ziel eintragen, auf das jede neue Sicherung von selbst kopiert wird:

| Ziel | Einrichten |
|---|---|
| NAS oder Online-Speicher über WebDAV (Synology, QNAP, Nextcloud) | Adresse und Zugang in der Oberfläche eintragen |
| Eingebundener Ordner (NAS-Freigabe, USB-Platte) | Am Server einbinden, in `.env` zum Beispiel `BACKUP_COPY_PATH=/mnt/nas/cratedesk` setzen, `docker compose up -d` ausführen und in der Oberfläche „Ordner am Server“ wählen |

Die Kopien lassen sich mit einem eigenen Kennwort verschlüsseln. Es gehört wie `.env` und `keys/` an einen Ort außerhalb des
Servers, denn ohne das Kennwort sind die Kopien wertlos. Schlägt eine Kopie fehl, steht das auf der Startseite. Jede
Installation braucht einen eigenen Ordner.

#### Empfohlene Einrichtung

Drei Stände, zwei Geräte, einer davon außer Haus. Kopien verschlüsseln und 90 Tage aufbewahren.

| CrateDesk läuft | Zweiter Speicherort | Außer Haus |
|---|---|---|
| in der Firma (Server, Mini-PC) | NAS im selben Netz über WebDAV | das NAS gibt den Ordner weiter, zum Beispiel mit Hyper Backup an einen Online-Speicher |
| direkt auf dem NAS | Online-Speicher mit WebDAV oder ein zweites NAS | ist damit erledigt |
| auf einem gemieteten Server | Online-Speicher mit WebDAV, möglichst an einem anderen Standort | das NAS holt die Kopien von dort ab, zum Beispiel mit Cloud Sync; im Router muss dafür nichts geöffnet werden |

Synology als Ziel im selben Netz:

1. Im Paket-Zentrum „WebDAV Server“ installieren und dort HTTPS einschalten (Port 5006).
2. Einen gemeinsamen Ordner `cratedesk-backup` und einen eigenen Benutzer anlegen, der nur diesen Ordner lesen und beschreiben darf und WebDAV nutzen darf.
3. In CrateDesk unter Einstellungen, Backups, „Zweiten Speicherort einrichten“ die Adresse `https://<adresse-des-nas>:5006/cratedesk-backup`, Benutzer und Kennwort eintragen, ein Kennwort für die Verschlüsselung vergeben und „Prüfen und speichern“ wählen. Das eigene Zertifikat des NAS einmal bestätigen.
4. „Jetzt kopieren“ drücken und unter „Vorhandene Kopien anzeigen“ nachsehen, ob die Kopie da ist.

Holt das NAS Kopien aus einem Online-Speicher ab, in Cloud Sync nur herunterladen lassen und das Löschen am Ziel abschalten.
Sonst verschwinden sie auch auf dem NAS, wenn sie online gelöscht werden.

Nach einem Totalausfall: CrateDesk neu installieren, die aufbewahrte `.env` und `keys/` zurücklegen, denselben zweiten Speicherort
mit dem alten Kennwort eintragen, die Kopie zurückholen und mit `scripts/restore.sh` einspielen. Das zweimal im Jahr mit
`scripts/verify-backup.sh` proben; es prüft in einer Wegwerf-Datenbank und lässt die laufenden Daten unberührt.

## Entwicklung und Tests

```bash
docker compose -f docker-compose.yml -f docker-compose.dev.yml up -d --build   # Dienste auch einzeln erreichbar
make test                                   # Dienste (Datenbanktests nur mit TEST_DATABASE_URL)
python scripts/check_routes.py              # jede API-Route ist am Gateway erreichbar
cd frontend && npm ci && npm run build
npx playwright test                         # Oberfläche mit nachgebildeter API
npx playwright test --config config/playwright.offline.config.ts   # Start ohne Netz, braucht den Build
```

### Weitere Sprache

Deutsch steht im Quelltext, jede andere Sprache in eigenen Dateien mit dem deutschen Text als Schlüssel:

| Bereich | Datei | Fehlende Texte |
|---|---|---|
| Oberfläche | `frontend/src/i18n/catalog/<code>.json` und Eintrag in `LANGUAGES` (`runtime.ts`) | `cd frontend && node ../scripts/i18n.mjs --missing` |
| Meldungen des Servers | `pkg/common/language/catalog/<code>.json` | `cd pkg/common && LANGUAGE_MISSING=fehlt.json go test ./language` |
| Belege und E-Mails an Kunden | `services/invoice/internal/application/wording/<code>.json`, Einträge in `documentLanguages` (`wording.go`) und `documentLanguage.ts` | `cd services/invoice && go test ./internal/application -run Wording` |
| Scanner-App | `scanner-app/app/src/main/res/values-<code>/` | `./gradlew lintDebug` |

## Technik

| Komponente | Technologie |
|------------|-------------|
| Backend | Go 1.26, 19 Dienste, hexagonale Architektur |
| Frontend | React 18, Vite, TypeScript, SCSS |
| Datenbank | PostgreSQL 16 (eine Datenbank pro Dienst) |
| Cache | Redis 7 |
| Reverse Proxy | Traefik 3.7 |
| Anmeldung | JWT RS256, Argon2id |

## Projektstruktur

```
services/          19 Go-Microservices
pkg/common/        Geteilte Bibliothek
frontend/src/      React-Anwendung
scanner-app/       Android-App für Handscanner (Kotlin), eigene Versionsnummer
scripts/           Hilfsskripte
docs/              Plan und offene Punkte
```

## Lizenz

TBD
