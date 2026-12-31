import type { Terms } from '../i18n/terms'

export type ReadingKind = 'hours' | 'km' | 'fuel' | 'count'
/** Vorschlag für eine Kategorie: was bei Ausgabe und Rückgabe erfasst wird und ob danach gereinigt wird. */
export interface CategoryProposal { name: string; readings: ReadingKind[]; clean: boolean }
export type FieldKind = 'text' | 'date' | 'number'
/** Eigenes Feld für jedes Gerät, zum Beispiel ein Kennzeichen. */
export interface DeviceField { name: string; kind: FieldKind }
/** Vorlage für einen Wartungsplan. Abstand in Tagen. */
export interface InspectionTemplate { name: string; days: number; steps: string[] }

export interface IndustryProfile {
  id: string
  label: string
  terms: Partial<Terms>
  /** Module, die über die allgemeine Empfehlung hinaus sinnvoll sind. */
  modules: string[]
  categories: CategoryProposal[]
  fields: DeviceField[]
  inspections: InspectionTemplate[]
}

export interface IndustryGroup { id: string; label: string; icon: string; profiles: string[] }

export const INDUSTRY_GROUPS: IndustryGroup[] = [
  { id: 'technik', label: 'Technik', icon: 'Monitor', profiles: ['event_tech', 'film_tech', 'it_rental'] },
  { id: 'maschinen', label: 'Maschinen & Werkzeuge', icon: 'Wrench', profiles: ['construction', 'tool_rental', 'scaffolding', 'landscaping', 'electrical'] },
  { id: 'ausstattung', label: 'Ausstattung & Mobiliar', icon: 'Sofa', profiles: ['party_rental', 'exhibition', 'gastro', 'textile', 'staging'] },
  { id: 'fahrzeuge', label: 'Fahrzeuge & Outdoor', icon: 'Truck', profiles: ['vehicle_rental', 'camping', 'sports'] },
  { id: 'sonstiges', label: 'Sonstiges', icon: 'Package', profiles: ['container', 'medical', 'general'] },
]

const plain = (...names: string[]): CategoryProposal[] => names.map(name => ({ name, readings: [], clean: false }))
const washed = (...names: string[]): CategoryProposal[] => names.map(name => ({ name, readings: [], clean: true }))
const machine = (readings: ReadingKind[], ...names: string[]): CategoryProposal[] => names.map(name => ({ name, readings, clean: true }))
const text = (...names: string[]): DeviceField[] => names.map(name => ({ name, kind: 'text' }))
const date = (...names: string[]): DeviceField[] => names.map(name => ({ name, kind: 'date' }))
const number = (...names: string[]): DeviceField[] => names.map(name => ({ name, kind: 'number' }))
const yearly = (name: string, ...steps: string[]): InspectionTemplate => ({ name, days: 365, steps })

const harness = yearly('Prüfung Absturzsicherung (PSA)', 'Ablegereife und Herstellungsdatum prüfen', 'Gurtbänder und Nähte prüfen', 'Verbindungselemente prüfen', 'Kennzeichnung lesbar')
const ladder = yearly('Leiterprüfung', 'Holme und Sprossen prüfen', 'Gelenke und Sperren prüfen', 'Leiterfüße prüfen', 'Kennzeichnung lesbar')
const gas: InspectionTemplate = { name: 'Prüfung Flüssiggasanlage', days: 730, steps: ['Dichtheit prüfen', 'Schlauch und Druckregler prüfen', 'Flammenüberwachung prüfen', 'Prüfbescheinigung ablegen'] }
const mainInspection = yearly('Hauptuntersuchung (HU/AU)', 'Termin vereinbaren', 'Mängel beheben', 'Prüfbericht ablegen')
const vehicleSafety = yearly('UVV-Prüfung Fahrzeug', 'Bremsen und Beleuchtung prüfen', 'Reifen und Räder prüfen', 'Verbandkasten, Warndreieck und Weste prüfen', 'Ladungssicherung prüfen')

const list: IndustryProfile[] = [
  {
    id: 'event_tech', label: 'Veranstaltungstechnik', terms: {}, modules: ['team', 'workshop'],
    categories: plain('Licht', 'Ton', 'Video', 'Rigging', 'Strom', 'Bühne', 'Kabel', 'Zubehör'),
    fields: [...text('Steckertyp'), ...number('Leistung (W)', 'Traglast (kg)')],
    inspections: [yearly('Prüfung Kettenzug', 'Kette und Haken prüfen', 'Bremse und Endschalter prüfen', 'Probelauf mit Last', 'Prüfbuch eintragen'), yearly('Prüfung Traversen und Anschlagmittel', 'Schweißnähte und Gurtrohre prüfen', 'Verbinder und Bolzen prüfen', 'Ablegereife beurteilen'), harness],
  },
  {
    id: 'film_tech', label: 'Film & TV', terms: { project: 'produktion', crew: 'team', warehouse: 'fundus' }, modules: ['team', 'workshop'],
    categories: plain('Kamera', 'Objektive', 'Licht', 'Ton', 'Grip', 'Strom', 'Kabel', 'Zubehör'),
    fields: text('Mount', 'Sensorformat', 'Brennweite', 'Firmware'),
    inspections: [{ name: 'Service Kamera und Objektive', days: 182, steps: ['Sensor reinigen', 'Auflagemaß prüfen', 'Firmware prüfen', 'Kontakte reinigen'] }, yearly('Prüfung Stative und Grip', 'Klemmungen und Sicherungen prüfen', 'Traglast und Kennzeichnung prüfen')],
  },
  {
    id: 'it_rental', label: 'IT & Bürotechnik', terms: { project: 'auftrag', crew: 'team' }, modules: ['workshop'],
    categories: [...plain('Laptops', 'Monitore'), { name: 'Drucker', readings: ['count'], clean: false }, ...plain('Netzwerk', 'Server', 'Zubehör', 'Kabel', 'Möbel')],
    fields: [...text('Inventarnummer', 'Prozessor', 'Arbeitsspeicher', 'Speicher', 'Betriebssystem'), ...date('Garantie bis')],
    inspections: [{ name: 'Datenträger und Zustand prüfen', days: 182, steps: ['Kundendaten gelöscht', 'Updates eingespielt', 'Akku geprüft', 'Gehäuse gereinigt'] }],
  },
  {
    id: 'construction', label: 'Baumaschinen', terms: { project: 'baustelle', crew: 'kolonne', warehouse: 'depot' }, modules: ['workshop', 'team'],
    categories: [...machine(['hours', 'fuel'], 'Bagger', 'Radlader', 'Generatoren'), ...machine(['hours'], 'Krane', 'Verdichter'), ...washed('Anhänger', 'Kleingeräte'), ...plain('Zubehör')],
    fields: [...number('Baujahr', 'Betriebsgewicht (kg)'), ...text('Schnellwechsler', 'Kraftstoff', 'Kennzeichen')],
    inspections: [yearly('UVV-Prüfung Baumaschine', 'Bremsen und Lenkung prüfen', 'Hydraulik und Schläuche prüfen', 'Warneinrichtungen und Beleuchtung prüfen', 'Rückhaltesystem prüfen', 'Prüfplakette anbringen'), yearly('Kranprüfung', 'Seile, Ketten und Haken prüfen', 'Sicherheitseinrichtungen prüfen', 'Prüfbuch eintragen')],
  },
  {
    id: 'tool_rental', label: 'Werkzeugverleih', terms: { project: 'auftrag', crew: 'team' }, modules: ['workshop'],
    categories: [...washed('Bohrmaschinen', 'Sägen', 'Schleifer'), ...plain('Messgeräte'), ...washed('Elektrowerkzeug', 'Handwerkzeug'), ...plain('Zubehör')],
    fields: [...number('Leistung (W)'), ...text('Aufnahme', 'Akkutyp'), ...date('Garantie bis')],
    inspections: [yearly('UVV-Prüfung Werkzeug', 'Schutzhauben prüfen', 'Schalter und Kabel prüfen', 'Probelauf'), yearly('Kalibrierung Messgerät', 'Kalibrierschein ablegen', 'Plakette anbringen')],
  },
  {
    id: 'scaffolding', label: 'Gerüstbau', terms: { project: 'baustelle', crew: 'kolonne' }, modules: ['team', 'workshop'],
    categories: plain('Rahmen', 'Riegel', 'Diagonalen', 'Böden', 'Kupplungen', 'Konsolen', 'Treppen', 'Zubehör'),
    fields: [...text('System', 'Material', 'Zulassungsnummer'), ...number('Lastklasse')],
    inspections: [yearly('Sichtprüfung Gerüstbauteile', 'Verformungen prüfen', 'Schweißnähte und Rost prüfen', 'Schadhafte Teile aussortieren'), ladder, harness],
  },
  {
    id: 'landscaping', label: 'Landschaftsbau', terms: { project: 'baustelle', crew: 'kolonne' }, modules: ['workshop', 'team'],
    categories: [...machine(['hours', 'fuel'], 'Mäher', 'Häcksler'), ...washed('Heckenscheren', 'Motorsägen', 'Pumpen', 'Anhänger', 'Handgeräte'), ...plain('Zubehör')],
    fields: [...text('Kraftstoff'), ...number('Schnittbreite (cm)', 'Baujahr')],
    inspections: [yearly('UVV-Prüfung Gartenmaschine', 'Messer und Schutzvorrichtungen prüfen', 'Not-Aus prüfen', 'Ölstand und Filter prüfen'), yearly('Prüfung Motorsäge', 'Kettenbremse prüfen', 'Kettenfänger prüfen', 'Kette schärfen')],
  },
  {
    id: 'electrical', label: 'Elektrotechnik', terms: { project: 'baustelle', crew: 'team' }, modules: ['workshop', 'team'],
    categories: plain('Messgeräte', 'Werkzeuge', 'Kabel', 'Verteiler', 'Steckverbinder', 'Sicherheitstechnik', 'Zubehör'),
    fields: [...text('Schutzart', 'Messkategorie'), ...number('Nennstrom (A)')],
    inspections: [yearly('Kalibrierung Messgerät', 'Kalibrierschein ablegen', 'Plakette anbringen'), { name: 'Prüfung Baustromverteiler', days: 182, steps: ['Fehlerstromschutz mit Prüftaste auslösen', 'Auslösezeit messen', 'Gehäuse und Leitungen prüfen'] }, ladder],
  },
  {
    id: 'party_rental', label: 'Party & Eventausstattung', terms: { project: 'event', crew: 'team' }, modules: ['team'],
    categories: [...washed('Tische', 'Stühle', 'Zelte', 'Geschirr', 'Besteck'), ...plain('Dekoration'), ...washed('Textilien'), ...plain('Zubehör')],
    fields: text('Farbe', 'Material', 'Maße'),
    inspections: [yearly('Zeltprüfung', 'Planen und Nähte prüfen', 'Gestänge und Verbinder prüfen', 'Abspannung und Anker prüfen', 'Prüfbuch eintragen'), gas],
  },
  {
    id: 'exhibition', label: 'Messebau', terms: { project: 'messe', crew: 'team' }, modules: ['team', 'workshop'],
    categories: [...washed('Wände', 'Böden', 'Tresen', 'Vitrinen'), ...plain('Beleuchtung', 'Grafik', 'Elektrik', 'Zubehör')],
    fields: text('System', 'Oberfläche', 'Farbe', 'Brandschutzklasse'),
    inspections: [yearly('Prüfung Standbauteile', 'Verbinder prüfen', 'Oberflächen prüfen', 'Brandschutznachweis vorhanden'), ladder],
  },
  {
    id: 'gastro', label: 'Gastro-Equipment', terms: { project: 'event', crew: 'team' }, modules: ['workshop'],
    categories: [...washed('Kühlgeräte', 'Kochgeräte', 'Spülmaschinen', 'Warmhaltung', 'Zapfanlagen', 'Geschirr', 'Möbel'), ...plain('Zubehör')],
    fields: [...text('Anschluss', 'Kältemittel', 'GN-Größe'), ...number('Leistung (W)')],
    inspections: [yearly('Prüfung Kälteanlage', 'Dichtheit prüfen', 'Temperatur messen', 'Verflüssiger reinigen'), gas, { name: 'Reinigung Zapfanlage', days: 30, steps: ['Leitungen spülen', 'Zapfkopf zerlegen und reinigen', 'Nachweis eintragen'] }],
  },
  {
    id: 'textile', label: 'Textil & Kostüm', terms: { project: 'produktion', crew: 'team', warehouse: 'fundus' }, modules: [],
    categories: [...washed('Kostüme', 'Anzüge', 'Kleider', 'Schuhe', 'Accessoires', 'Stoffe'), ...plain('Requisiten', 'Zubehör')],
    fields: text('Größe', 'Farbe', 'Epoche', 'Material', 'Pflegehinweis'), inspections: [],
  },
  {
    id: 'staging', label: 'Bühnen & Tribünen', terms: { project: 'veranstaltung', crew: 'kolonne' }, modules: ['team', 'workshop'],
    categories: plain('Bühnenelemente', 'Tribünen', 'Podeste', 'Treppen', 'Geländer', 'Verkleidungen', 'Dächer', 'Zubehör'),
    fields: [...text('System', 'Maße'), ...number('Belastbarkeit (kg/m²)')],
    inspections: [yearly('Prüfung Bühnenbauteile', 'Schweißnähte und Verformungen prüfen', 'Beläge und Rutschhemmung prüfen', 'Geländer und Verbinder prüfen'), yearly('Prüfbuch Fliegende Bauten', 'Gültigkeit der Genehmigung prüfen', 'Statik liegt vor', 'Prüftermin vereinbaren')],
  },
  {
    id: 'vehicle_rental', label: 'Fahrzeugvermietung', terms: { project: 'vermietung', crew: 'team' }, modules: ['workshop'],
    categories: [...machine(['km', 'fuel'], 'PKW', 'Transporter', 'LKW', 'Spezialfahrzeuge', 'E-Fahrzeuge'), ...washed('Anhänger'), ...plain('Zubehör')],
    fields: [...text('Kennzeichen', 'Fahrgestellnummer', 'Führerscheinklasse', 'Kraftstoff', 'Reifen'), ...date('Erstzulassung')],
    inspections: [mainInspection, vehicleSafety, { name: 'Reifenwechsel', days: 182, steps: ['Profiltiefe messen', 'Luftdruck prüfen', 'Radschrauben nachziehen'] }],
  },
  {
    id: 'camping', label: 'Camping & Wohnmobile', terms: { project: 'vermietung', crew: 'team' }, modules: ['workshop'],
    categories: [...machine(['km', 'fuel'], 'Wohnmobile'), ...washed('Wohnwagen', 'Dachzelte', 'Campingmöbel', 'Kochausrüstung', 'Outdoor'), ...plain('Zubehör')],
    fields: [...text('Kennzeichen', 'Fahrgestellnummer', 'Führerscheinklasse'), ...number('Schlafplätze'), ...date('Erstzulassung')],
    inspections: [mainInspection, gas, yearly('Dichtigkeitsprüfung Aufbau', 'Feuchtigkeit messen', 'Fenster und Dachluken prüfen', 'Dichtungen prüfen')],
  },
  {
    id: 'sports', label: 'Sport & Freizeit', terms: { project: 'vermietung', crew: 'team' }, modules: ['workshop'],
    categories: washed('Ski', 'Snowboard', 'Fahrräder', 'Boote', 'Surfbretter', 'Klettern', 'Fitness', 'Zubehör'),
    fields: text('Größe', 'Länge', 'Rahmennummer'),
    inspections: [yearly('Service Ski und Snowboard', 'Bindung einstellen und prüfen', 'Kanten schleifen', 'Belag wachsen'), { name: 'Inspektion Fahrrad', days: 182, steps: ['Bremsen prüfen', 'Schaltung einstellen', 'Schrauben nachziehen', 'Beleuchtung prüfen'] }, yearly('Prüfung Kletterausrüstung', 'Ablegereife prüfen', 'Nähte und Karabiner prüfen')],
  },
  {
    id: 'container', label: 'Container & Raumsysteme', terms: { project: 'baustelle', crew: 'team', warehouse: 'depot' }, modules: ['workshop', 'team'],
    categories: [...washed('Bürocontainer', 'Lagercontainer', 'Sanitärcontainer', 'Wohncontainer', 'Spezialcontainer'), ...plain('Zubehör')],
    fields: [...text('Containernummer', 'Größe (Fuß)', 'Stromanschluss', 'Schlüsselnummer'), ...number('Baujahr')],
    inspections: [yearly('Zustandsprüfung Container', 'Dach und Dichtungen prüfen', 'Türen und Schlösser prüfen', 'Staplertaschen und Ecken prüfen', 'Heizung und Beleuchtung prüfen')],
  },
  {
    id: 'medical', label: 'Medizintechnik', terms: { project: 'auftrag', crew: 'team' }, modules: ['workshop'],
    categories: [...washed('Diagnostik', 'Therapie', 'Monitoring', 'Beatmung', 'Chirurgie', 'Labor', 'Mobilität'), ...plain('Zubehör')],
    fields: text('UDI', 'Medizinproduktklasse', 'Softwarestand'),
    inspections: [{ name: 'Sicherheitstechnische Kontrolle (STK)', days: 730, steps: ['Sichtprüfung', 'Funktion und Alarme prüfen', 'Elektrische Sicherheit messen', 'Protokoll ins Medizinproduktebuch'] }, { name: 'Messtechnische Kontrolle (MTK)', days: 730, steps: ['Messabweichung prüfen', 'Kennzeichen anbringen', 'Protokoll ablegen'] }, yearly('Wartung nach Herstellerangabe', 'Verschleißteile tauschen', 'Akku prüfen')],
  },
  {
    id: 'general', label: 'Allgemeiner Verleih', terms: { project: 'auftrag', crew: 'team' }, modules: [],
    categories: plain('Geräte', 'Möbel', 'Fahrzeuge', 'Verbrauchsmaterial', 'Zubehör'), fields: text('Farbe', 'Größe'), inspections: [],
  },
]

export const INDUSTRY_PROFILES: Record<string, IndustryProfile> = Object.fromEntries(list.map(profile => [profile.id, profile]))
