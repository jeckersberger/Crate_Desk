import { captureAuthSession } from '../../../services/authSession'

export type Field = 'code' | 'serial' | 'date' | 'result' | 'conductor' | 'insulation' | 'leakage' | 'inspector' | 'device' | 'next' | 'visual' | 'functional' | 'limit' | 'notes'
export type Measured = 'conductor' | 'insulation' | 'leakage' | 'limit'
export type Mapping = Partial<Record<Field, number>>

export interface ImportSettings {
  /** Zeile mit den Überschriften, ab 0. */
  header: number
  mapping: Mapping
  units: Record<Measured, string>
  inspector: string
  device: string
  standard: '' | 'vde_0701' | 'vde_0702'
  /** Monate bis zur nächsten Prüfung, falls die Datei keinen Termin nennt; 0: ohne. */
  months: number
  /** Die prüfende Person bestätigt Sicht- und Funktionsprüfung der bestandenen Geräte. */
  inspected: boolean
  /** Eigener Schutzleiter-Grenzwert des Messgeräts, zum Beispiel bei langen Leitungen. */
  ownLimit: boolean
  limitReason: string
}

export const FIELDS: ReadonlyArray<{ field: Field; label: string; hint?: string; required?: boolean }> = [
  { field: 'code', label: 'Gerätenummer', hint: 'Barcode, Seriennummer oder Artikelnummer', required: true },
  { field: 'date', label: 'Prüfdatum', required: true },
  { field: 'result', label: 'Ergebnis', required: true },
  { field: 'conductor', label: 'Schutzleiterwiderstand' },
  { field: 'insulation', label: 'Isolationswiderstand' },
  { field: 'leakage', label: 'Ableitstrom' },
  { field: 'inspector', label: 'Prüfer' },
  { field: 'next', label: 'Nächste Prüfung' },
  { field: 'serial', label: 'Zweite Nummer', hint: 'Hilft, wenn die Gerätenummer unbekannt ist' },
  { field: 'visual', label: 'Sichtprüfung' },
  { field: 'functional', label: 'Funktionsprüfung' },
  { field: 'limit', label: 'Schutzleiter-Grenzwert' },
  { field: 'device', label: 'Messgerät' },
  { field: 'notes', label: 'Bemerkung' },
]

export const UNITS: Record<Measured, Record<string, number>> = {
  conductor: { Ω: 1, mΩ: 0.001 }, limit: { Ω: 1, mΩ: 0.001 }, insulation: { MΩ: 1, kΩ: 0.001, GΩ: 1000 }, leakage: { mA: 1, µA: 0.001 },
}

const plain = (value: string) => value.toLowerCase().replace(/ä/g, 'ae').replace(/ö/g, 'oe').replace(/ü/g, 'ue').replace(/ß/g, 'ss').replace(/[[(].*?[\])]/g, '').replace(/[^a-z0-9]/g, '')

const NAMES: Record<Field, string[]> = {
  code: ['geraetenummer', 'geraetenr', 'geraeteid', 'geraetid', 'identnummer', 'identnr', 'idnummer', 'idnr', 'id', 'barcode', 'inventarnummer', 'inventarnr', 'pruefling', 'prueflingsnummer', 'prueflingnr', 'prueflingid', 'assetid', 'asset', 'applianceid', 'deviceid', 'objektnummer', 'nummer', 'artikelnummer', 'code'],
  serial: ['seriennummer', 'seriennr', 'serialnumber', 'serialno', 'serial', 'fabriknummer', 'sn'],
  date: ['pruefdatum', 'datum', 'testdatum', 'messdatum', 'datumderpruefung', 'letztepruefung', 'testdate', 'date', 'datetime', 'datumzeit', 'datumuhrzeit', 'pruefzeitpunkt'],
  result: ['ergebnis', 'pruefergebnis', 'gesamtergebnis', 'gesamtbewertung', 'bewertung', 'pruefungbestanden', 'bestanden', 'result', 'testresult', 'overallresult', 'overall', 'status', 'teststatus'],
  conductor: ['schutzleiterwiderstand', 'schutzleiter', 'rpe', 'rsl', 'rlow', 'schutzleitermesswert', 'earthbond', 'earthcontinuity', 'erdungswiderstand', 'protectiveconductor'],
  insulation: ['isolationswiderstand', 'isolation', 'riso', 'rins', 'isolationsmesswert', 'insulation', 'insulationresistance'],
  leakage: ['ableitstrom', 'schutzleiterstrom', 'ersatzableitstrom', 'ipe', 'iea', 'iabl', 'leakage', 'leakagecurrent', 'earthleakage', 'differenzstrom', 'idiff'],
  inspector: ['pruefer', 'prueferin', 'geprueftvon', 'prueferperson', 'benutzer', 'tester', 'inspector', 'operator', 'testedby', 'user', 'technician'],
  next: ['naechstepruefung', 'naechstespruefdatum', 'naechsterprueftermin', 'naechstertermin', 'faelligam', 'pruefungfaellig', 'wiederholungspruefung', 'nexttest', 'nexttestdate', 'nextdate', 'duedate', 'retestdate'],
  visual: ['sichtpruefung', 'besichtigung', 'visual', 'visualinspection', 'visualtest', 'visualcheck'],
  functional: ['funktionspruefung', 'funktionstest', 'funktion', 'functional', 'functionaltest', 'functiontest', 'functioncheck'],
  limit: ['grenzwertschutzleiter', 'schutzleitergrenzwert', 'grenzwertrpe', 'rpegrenzwert', 'rpelimit', 'grenzwertrsl'],
  device: ['messgeraet', 'pruefgeraet', 'testgeraet', 'testinstrument', 'instrument', 'testerserial'],
  notes: ['bemerkung', 'bemerkungen', 'kommentar', 'notiz', 'notizen', 'hinweis', 'maengel', 'remarks', 'comment', 'comments', 'notes'],
}

/** Ordnet Überschriften zu: erst genau, dann nach dem Wortanfang („Prüfdatum 1“). */
export function guessMapping(headers: string[]): Mapping {
  const names = headers.map(plain), mapping: Mapping = {}, used = new Set<number>()
  const fields = Object.keys(NAMES) as Field[]
  const take = (field: Field, matches: (name: string, known: string) => boolean) => {
    for (const known of NAMES[field]) {
      const at = names.findIndex((name, index) => name && !used.has(index) && matches(name, known))
      if (at >= 0) { mapping[field] = at; used.add(at); return }
    }
  }
  for (const field of fields) take(field, (name, known) => name === known)
  for (const field of fields) if (mapping[field] === undefined) take(field, (name, known) => known.length > 5 && name.startsWith(known))
  if (mapping.code === undefined && mapping.serial !== undefined) { mapping.code = mapping.serial; delete mapping.serial }
  return mapping
}

/** Vor der Tabelle stehen oft Firma, Titel und Leerzeilen. */
export function findHeader(rows: string[][]): number {
  let best = 0, most = 0
  rows.slice(0, 20).forEach((row, index) => {
    const count = Object.keys(guessMapping(row)).length
    if (count > most) { best = index; most = count }
  })
  return best
}

const UNIT_WORDS: ReadonlyArray<[RegExp, string]> = [
  [/(gω|gohm)/i, 'GΩ'], [/(kω|kohm)/i, 'kΩ'], [/(MΩ|MOhm|MOHM|Mohm)/, 'MΩ'], [/(mΩ|mOhm|mohm)/, 'mΩ'], [/(ω|ohm)/i, 'Ω'], [/([µμ]a|ua)/i, 'µA'], [/ma/i, 'mA'],
]
/** Einheit am Ende eines Messwerts oder in der Klammer einer Überschrift. */
export function unitIn(text: string): string | undefined {
  const compact = text.replace(/\s/g, '').replace(/\u2126/g, 'Ω')
  return UNIT_WORDS.find(([pattern]) => pattern.test(compact))?.[1]
}

export function guessUnits(headers: string[], mapping: Mapping): ImportSettings['units'] {
  const pick = (field: Measured) => {
    const header = mapping[field] === undefined ? '' : headers[mapping[field]!] ?? ''
    const unit = unitIn(/[[(/](.*)$/.exec(header)?.[1] ?? '')
    return unit && unit in UNITS[field] ? unit : Object.keys(UNITS[field])[0]
  }
  return { conductor: pick('conductor'), insulation: pick('insulation'), leakage: pick('leakage'), limit: pick('limit') }
}

export function suggest(rows: string[][], header = findHeader(rows)): ImportSettings {
  const mapping = guessMapping(rows[header])
  return { header, mapping, units: guessUnits(rows[header], mapping), inspector: '', device: '', standard: 'vde_0702', months: 12, inspected: false, ownLimit: false, limitReason: '' }
}

export const missingFields = (mapping: Mapping) => FIELDS.filter(({ field, required }) => required && mapping[field] === undefined).map(({ label }) => label)

// --- Einmal zugeordnet, danach gemerkt ---------------------------------------

const KEEP = 10
interface Remembered { headers: string; settings: ImportSettings }
const storeKey = () => `echeck-import:${captureAuthSession().tenantId}`
const signature = (headers: string[]) => JSON.stringify(headers)

function remembered(): Remembered[] {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(storeKey()) ?? '[]')
    return Array.isArray(value) ? value as Remembered[] : []
  } catch { return [] }
}

/** Gemerkte Zuordnung einer Datei mit genau diesen Überschriften. Bestätigungen gelten nur für eine Datei. */
export function recall(rows: string[][]): ImportSettings | null {
  const known = remembered()
  for (let header = 0; header < Math.min(rows.length, 20); header++) {
    const found = known.find(item => item?.headers === signature(rows[header]))?.settings
    if (found && !missingFields(found.mapping).length) return { ...suggest(rows, header), ...found, header, inspected: false }
  }
  return null
}

export function remember(headers: string[], settings: ImportSettings) {
  const others = remembered().filter(item => item?.headers !== signature(headers))
  try { localStorage.setItem(storeKey(), JSON.stringify([{ headers: signature(headers), settings }, ...others].slice(0, KEEP))) } catch { /* Ohne Speicher wird beim nächsten Mal neu gefragt. */ }
}
