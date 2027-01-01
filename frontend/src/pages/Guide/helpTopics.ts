import type { ModuleId } from '../../config/modules'

export interface HelpTopic { id: string; question: string; steps: string[]; href: string; link: string; module?: ModuleId; words?: string }

/** Kurze Anleitungen. Dieselben Texte bekommt die KI als Grundlage, damit beide dasselbe sagen. */
export const HELP_TOPICS: HelpTopic[] = [
  { id: 'device', question: 'Wie lege ich ein Gerät an?', module: 'warehouse', href: '/equipment/new', link: 'Gerät anlegen', words: 'equipment artikel neu barcode menge',
    steps: ['Unter „Equipment“ auf „Gerät anlegen“ klicken.', 'Name, Kategorie und Menge eintragen. Für einzeln verfolgte Geräte je ein Gerät mit eigenem Barcode anlegen.', 'Mietpreis je Tag eintragen, wenn das Gerät auf Angeboten stehen soll.'] },
  { id: 'import', question: 'Wie übernehme ich eine vorhandene Geräteliste?', module: 'warehouse', href: '/equipment/import', link: 'Liste einlesen', words: 'csv excel import tabelle easyjob rentman umzug',
    steps: ['Die Liste in Excel als CSV-Datei speichern.', 'Die Datei hochladen und prüfen, welche Spalte wohin gehört.', 'In der Vorschau kontrollieren und erst dann übernehmen.'] },
  { id: 'set', question: 'Wie stelle ich ein Set zusammen?', module: 'warehouse', href: '/equipment/bundles', link: 'Sets öffnen', words: 'paket bundle zusammenstellung zubehör',
    steps: ['Unter „Equipment“ den Reiter „Sets“ öffnen und ein Set anlegen.', 'Die enthaltenen Artikel mit Menge hinzufügen.', 'Das Set lässt sich danach auf Angeboten und Rechnungen wie ein Gerät auswählen.'] },
  { id: 'tiers', question: 'Wie lege ich Staffelpreise an?', module: 'warehouse', href: '/equipment/prices', link: 'Preise öffnen', words: 'rabatt mietfaktor wochenpreis tagespreis saison mengenrabatt staffel',
    steps: ['Unter „Equipment“ den Reiter „Preise“ öffnen.', 'Für alle Geräte gelten die allgemeinen Mietfaktoren, zum Beispiel ab 3 Tagen das 2-Fache des Tagespreises.', 'Mit „+ Neue Preisregel“ eigene Staffeln, Mengen- oder Saisonpreise für ein Gerät oder eine Kategorie festlegen.', 'Auf Angebot und Rechnung lässt sich jeder Preis von Hand ändern.'] },
  { id: 'places', question: 'Wie lege ich mehrere Lager und Lagerplätze an?', module: 'warehouse', href: '/warehouse/places', link: 'Lagerorte öffnen', words: 'außenlager regal zone standort lagerort',
    steps: ['Unter „Lager“ den Reiter „Lagerorte“ öffnen und jedes Lager anlegen, auch Außenlager.', 'Darin Bereiche, Regale und Plätze anlegen.', 'Material zwischen Lagern über den Reiter „Transfers“ umbuchen.'] },
  { id: 'labels', question: 'Wie drucke ich Etiketten?', module: 'warehouse', href: '/equipment/labels', link: 'Etiketten öffnen', words: 'barcode qr aufkleber drucken label',
    steps: ['Unter „Equipment“ den Reiter „Etiketten“ öffnen.', 'Geräte auswählen, Größe und Inhalt festlegen.', 'Drucken und auf das Gerät kleben. Scanner und Handykamera erkennen es dann.'] },
  { id: 'scanner', question: 'Wie richte ich einen Scanner ein?', module: 'warehouse', href: '/settings/scanner-devices', link: 'Scanner-Geräte öffnen', words: 'app handy handscanner rfid qr code koppeln anmelden installieren herunterladen apk',
    steps: ['In den Einstellungen „Scanner-Geräte“ öffnen. Dort steht „Neuen Scanner oder ein Handy einrichten“.', 'Mit dem ersten Code die App auf das Gerät laden und installieren.', 'In der App „Mit QR-Code anmelden“ antippen und den Anmeldecode einlesen.', 'Das Gerät erscheint danach in der Liste.'] },
  { id: 'lowstock', question: 'Wie werde ich bei zu wenig Verbrauchsmaterial gewarnt?', module: 'warehouse', href: '/warehouse', link: 'Bestand öffnen', words: 'mindestbestand gaffa nachbestellen warnung kabelbinder',
    steps: ['Beim Gerät den Mindestbestand eintragen.', 'Liegt weniger auf Lager, zeigt die Kachel „Unter Mindestbestand“ auf der Startseite den Artikel an. Unter „Lager“ lässt sich danach filtern.'] },
  { id: 'project', question: 'Wie plane ich einen Auftrag?', module: 'projects', href: '/projects/new', link: 'Projekt anlegen', words: 'veranstaltung event job termin buchen',
    steps: ['Ein Projekt mit Kunde, Ort und Zeitraum anlegen. Aufbau und Abbau zählen zur Belegung des Materials.', 'Im Reiter „Equipment“ Geräte zuweisen und die Packliste öffnen.', 'Im Reiter „Crew“ Personen einteilen, im Reiter „Transport“ Touren planen.', 'Oben rechts führt ein Knopf jeweils zum nächsten Schritt des Auftrags.'] },
  { id: 'issue', question: 'Wie gebe ich Material aus und nehme es zurück?', module: 'warehouse', href: '/scanner', link: 'Scanner öffnen', words: 'ausgabe rücknahme scannen packliste checkin checkout übergabe',
    steps: ['Im Projekt die Packliste öffnen oder den Scanner benutzen.', 'Bei der Ausgabe jedes Gerät scannen. Fehlt etwas, zeigt die Packliste es an.', 'Bei der Rücknahme wieder scannen und Schäden gleich melden.'] },
  { id: 'shortage', question: 'Was mache ich, wenn Material nicht reicht?', module: 'warehouse', href: '/shortages', link: 'Engpässe öffnen', words: 'engpass überbucht fehlt zumieten',
    steps: ['Unter „Equipment“ zeigt der Reiter „Engpässe“, was wann fehlt.', 'Von dort lässt sich die fehlende Menge direkt bei einer Partnerfirma anfragen.'] },
  { id: 'task', question: 'Wie verteile ich Aufgaben?', module: 'projects', href: '/tasks', link: 'Aufgaben öffnen', words: 'todo erledigen termin zuständig person',
    steps: ['Unter „Aufgaben“ oder im Projekt eine Aufgabe anlegen.', 'Person und Termin eintragen, auf Wunsch mit Uhrzeit.', 'Die Person sieht sie auf ihrer Startseite unter „Meine Aufgaben“.'] },
  { id: 'quote', question: 'Wie schreibe ich ein Angebot und lasse es annehmen?', module: 'finance', href: '/quotes/new', link: 'Angebot schreiben', words: 'offerte kunde bestätigen link unterschrift',
    steps: ['Ein Angebot anlegen, Kunde und Positionen eintragen. Freie Positionen sind möglich.', 'Per E-Mail senden oder einen Kundenlink erstellen.', 'Der Kunde nimmt über den Link an. Danach lässt es sich in eine Rechnung umwandeln.'] },
  { id: 'invoice', question: 'Wie schreibe ich eine Rechnung?', module: 'finance', href: '/invoices/new', link: 'Rechnung schreiben', words: 'faktura abschließen festschreiben nummer storno teilrechnung',
    steps: ['Aus einem Angebot oder Projekt übernehmen oder leer beginnen.', 'Den Entwurf prüfen und abschließen. Erst dann bekommt die Rechnung ihre Nummer.', 'Eine abgeschlossene Rechnung lässt sich nicht mehr ändern, nur stornieren.'] },
  { id: 'lines', question: 'Wie rechne ich Personal und Verbrauchsmaterial ab?', module: 'finance', href: '/quotes/new', link: 'Angebot schreiben', words: 'stunden techniker tontechniker mietdauer menge gaffa batterien bereich gliederung position',
    steps: ['Im Angebot oder in der Rechnung „+ Personal hinzufügen“ wählen: Anzahl der Personen, Dauer und Preis je Stunde eintragen.', 'Verbrauchsmaterial über „+ Verbrauchsmaterial hinzufügen“ oder aus dem Lager wählen. Es wird je Stück berechnet, nicht je Miettag.', 'Der Beleg gliedert sich von selbst nach Bereichen und zeigt für jeden eine Zwischensumme. Die Mietdauer steht oben, an der Position nur, wenn sie abweicht.'] },
  { id: 'layout', question: 'Wie ändere ich das Aussehen meiner Rechnungen?', module: 'finance', href: '/settings/document-layouts', link: 'Belege gestalten', words: 'logo farbe layout briefpapier vorlage fußzeile',
    steps: ['In den Einstellungen „Belege gestalten“ öffnen.', 'Logo hochladen, Farbe, Spalten, Texte und Platz der Angaben wählen.', 'Die Vorschau zeigt sofort das Ergebnis. Schon abgeschlossene Rechnungen bleiben, wie sie sind.'] },
  { id: 'payment', question: 'Wie verbuche ich eine Zahlung?', module: 'finance', href: '/banking', link: 'Bank öffnen', words: 'bezahlt überweisung kontoauszug mahnung geldeingang',
    steps: ['In der Rechnung „Zahlung erfassen“ wählen.', 'Oder unter „Bank“ den Kontoauszug als PDF, CSV oder CAMT einlesen. CrateDesk schlägt passende Rechnungen vor.', 'Offene Rechnungen lassen sich unter „Mahnungen“ anmahnen.'] },
  { id: 'expense', question: 'Wie erfasse ich eine Ausgabe?', module: 'finance', href: '/expenses', link: 'Ausgaben öffnen', words: 'beleg quittung kosten eingangsrechnung tanken foto scan auslesen einlesen',
    steps: ['Unter „Ausgaben“ auf „Beleg einlesen“ klicken und ein Foto oder PDF wählen. Ohne Beleg geht es über „+ Neue Ausgabe“.', 'CrateDesk trägt Lieferant, Betrag, Steuer und Datum ein. Gelb markierte Angaben mit dem Beleg vergleichen.', 'Mit einem Projekt verknüpft, zählt die Ausgabe in dessen Ergebnis.'] },
  { id: 'trip', question: 'Wie berechne ich Fahrtkosten?', module: 'team', href: '/transport', link: 'Transport öffnen', words: 'kilometer route anfahrt lieferung fahrzeug tour km',
    steps: ['Beim Fahrzeug den Preis je km eintragen.', 'Eine Tour zum Projekt anlegen. Mit eingerichteter Routenplanung kommen die Kilometer von selbst, sonst von Hand eintragen.', 'Auf Angebot oder Rechnung über „+ Fahrt hinzufügen“ übernehmen.'] },
  { id: 'crew', question: 'Wie teile ich Personal ein?', module: 'team', href: '/crew', link: 'Crew öffnen', words: 'mitarbeiter techniker freelancer einsatz verfügbarkeit helfer',
    steps: ['Unter „Crew“ die Personen anlegen.', 'Im Projekt im Reiter „Crew“ eine Position hinzufügen.', 'Die Person sieht ihren Einsatz unter „Meine Einsätze“, sobald ihr Konto verknüpft ist.'] },
  { id: 'users', question: 'Wie lege ich weitere Benutzer an?', href: '/settings/users', link: 'Benutzer öffnen', words: 'konto rolle rechte passwort mitarbeiter zugang admin',
    steps: ['In den Einstellungen „Benutzer“ öffnen und ein Konto anlegen.', 'Die Rolle bestimmt, was die Person darf. Einen Überblick gibt es unter „Rollen“.', 'Das Startpasswort muss bei der ersten Anmeldung geändert werden.'] },
  { id: 'partner', question: 'Wie miete ich Geräte von einer Partnerfirma zu?', module: 'federation', href: '/federation', link: 'Partner öffnen', words: 'zumietung federation verleihen freunde leihen verbinden',
    steps: ['Unter „Partner & Zumietung“ die andere Firma mit einem Code einladen.', 'Beide legen unter „Freigaben“ fest, was der Partner sehen und mieten darf.', 'Material für ein Projekt minutengenau anfragen. Der Partner sagt zu oder ab.'] },
  { id: 'partner-staff', question: 'Wie bekomme ich Personal von einer Partnerfirma?', module: 'federation', href: '/federation', link: 'Partner öffnen', words: 'techniker lichttechniker tontechniker crew leihen mieten zumietung federation',
    steps: ['Unter „Partner & Zumietung“ oder im Projekt im Reiter „Crew“ Personal anfragen: Position, Anzahl, Beginn und Ende.', 'Der Partner nennt einen Preis und teilt intern jemanden ein. Namen werden nicht übertragen.', 'Bei einer Anfrage vom Partner wird beim Zusagen die Person ausgewählt. Einsatz, Kalendereintrag und Aufgabe entstehen dann von selbst.'] },
  { id: 'echeck-import', question: 'Wie übernehme ich E-Checks aus meinem Messgerät?', module: 'workshop', href: '/maintenance/import-echeck', link: 'Import öffnen', words: 'import csv excel prüfgerät vde 0701 0702 elektrische prüfung messwerte',
    steps: ['Im Programm des Messgeräts die Prüfungen als CSV oder Excel-Datei speichern.', 'Die Datei in CrateDesk öffnen und einmal festlegen, welche Spalte was bedeutet. Beim nächsten Mal ist das bekannt.', 'In der Vorschau unklare Zeilen unter „Zu prüfen“ einem Gerät zuordnen, dann übernehmen. Nicht bestandene Geräte werden für den Verleih gesperrt.'] },
  { id: 'shop', question: 'Wie schalte ich den Webshop ein?', href: '/settings/modules', link: 'Module öffnen', words: 'online bestellen shop internet kunden',
    steps: ['In den Einstellungen unter „Module“ den Webshop einschalten.', 'Unter „Webshop“ in den Einstellungen den Shop öffnen und festlegen, ob Kunden anfragen oder bestellen.', 'Unter „Was steht im Shop“ die Artikel freigeben.'] },
  { id: 'modules', question: 'Wie blende ich Bereiche aus, die ich nicht brauche?', href: '/settings/modules', link: 'Module öffnen', words: 'menü übersichtlich abschalten ausblenden',
    steps: ['In den Einstellungen „Module“ öffnen.', 'Nicht benötigte Bereiche abschalten. Vorhandene Daten bleiben erhalten.'] },
  { id: 'backup', question: 'Wie sichere ich meine Daten?', href: '/settings/backups', link: 'Backups öffnen', words: 'datensicherung wiederherstellen kopie nas nextcloud webdav synology backup',
    steps: ['In den Einstellungen unter „Backups“ steht, wann die tägliche Sicherung zuletzt geklappt hat.', 'Dort lässt sich auch sofort eine Sicherung erstellen und herunterladen.', 'Unter „Zweiter Speicherort“ ein NAS oder einen Online-Speicher eintragen. CrateDesk kopiert dann jede Sicherung von selbst dorthin und warnt auf der Startseite, wenn das nicht klappt.', 'Die Datei .env und den Ordner keys vom Server zusätzlich getrennt aufbewahren.'] },
]

const plain = (text: string) => text.toLocaleLowerCase('de').normalize('NFD').replace(/[\u0300-\u036f]/g, '')
// Füllwörter würden sonst jede Anleitung treffen.
const SMALL = new Set(['wie', 'was', 'ich', 'kann', 'man', 'ein', 'eine', 'einen', 'der', 'die', 'das', 'den', 'und', 'mit', 'von', 'zu', 'in', 'an', 'am', 'auf', 'fur', 'mein', 'meine', 'meinen', 'how', 'do', 'the', 'can', 'to', 'my', 'of'])

/** Passende Anleitungen, die beste zuerst; ohne Suchwort alle. */
export function findTopics(topics: HelpTopic[], query: string): HelpTopic[] {
  const words = plain(query).split(/[^a-z0-9]+/).filter(word => word.length > 1 && !SMALL.has(word))
  if (!words.length) return topics
  return topics.map((topic, index) => {
    const title = plain(topic.question), extra = plain(`${topic.words ?? ''} ${topic.link}`), body = plain(topic.steps.join(' '))
    const score = words.reduce((sum, word) => sum + (title.includes(word) ? 4 : extra.includes(word) ? 3 : body.includes(word) ? 1 : 0), 0)
    return { topic, score, index }
  }).filter(entry => entry.score > 0).sort((a, b) => b.score - a.score || a.index - b.index).map(entry => entry.topic)
}
