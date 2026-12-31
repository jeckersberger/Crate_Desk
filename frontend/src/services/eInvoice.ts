// Codelisten der E-Rechnung (EN 16931), soweit sie in Formularen auswählbar sind.
// Der Dienst prüft alle Werte noch einmal.

export interface Choice { value: string; label: string }

/** Gebräuchliche Kennungen elektronischer Adressen (EAS). */
export const ADDRESS_SCHEMES: Choice[] = [
  { value: 'EM', label: 'E-Mail (EM)' }, { value: '0204', label: 'Leitweg-ID (0204)' }, { value: '9930', label: 'USt-IdNr. Deutschland (9930)' }, { value: '0088', label: 'GLN (0088)' },
  { value: '0060', label: 'D-U-N-S (0060)' }, { value: '9914', label: 'USt-IdNr. Österreich (9914)' }, { value: '9927', label: 'USt-IdNr. Schweiz (9927)' }, { value: '9957', label: 'USt-IdNr. Frankreich (9957)' },
]
/** Behält eine über die Schnittstelle gesetzte Kennung in der Auswahl. */
export const schemeChoices = (current: string): Choice[] => !current || ADDRESS_SCHEMES.some(scheme => scheme.value === current) ? ADDRESS_SCHEMES : [...ADDRESS_SCHEMES, { value: current, label: current }]

export const PAYMENT_MEANS_LABELS: Record<string, string> = { '58': 'Überweisung (SEPA)', '10': 'Barzahlung', '68': 'Online-Bezahldienst', '97': 'Verrechnung' }

export const TAX_EXEMPTION_LABELS: Record<string, string> = {
  E: 'Steuerfrei nach § 4 UStG', Z: 'Nullsteuersatz, etwa Photovoltaik (§ 12 Abs. 3 UStG)', G: 'Ausfuhrlieferung in ein Drittland', K: 'Innergemeinschaftliche Lieferung', O: 'Im Inland nicht steuerbar',
}

/** Einheiten, für die der Dienst den Code nach UN/ECE Rec. 20 und 21 kennt. */
export const UNIT_NAMES: Record<string, string> = {
  H87: 'Stück', DAY: 'Tage', HUR: 'Stunden', LS: 'pauschal', WEE: 'Wochen', MON: 'Monate', KMT: 'km', MTR: 'm', MTK: 'm²', MTQ: 'm³', KGM: 'kg', TNE: 't', LTR: 'l', KWH: 'kWh',
  SET: 'Set', PR: 'Paar', IE: 'Personen', XPK: 'Paket', XCT: 'Karton', XCS: 'Kiste', XRO: 'Rolle', XPX: 'Palette', C62: 'Einheit', MIN: 'Minuten', ANN: 'Jahre',
}

const german = new Intl.DisplayNames(['de'], { type: 'region', fallback: 'none' })
const english = new Intl.DisplayNames(['en'], { type: 'region', fallback: 'none' })
// Regionen der Browserdaten, die nicht zur Länderliste der EN 16931 gehören.
const NO_COUNTRY = new Set('AC CP CQ CS DG EA EU EZ FQ IC NT PC QO SS SU TA UN XA XB XK YU ZZ'.split(' '))
const LETTERS = [...'ABCDEFGHIJKLMNOPQRSTUVWXYZ']

/** Alle Länder mit deutschem Namen; Deutschland, Österreich und die Schweiz zuerst. */
export const COUNTRY_CHOICES: Choice[] = (() => {
  const codes = LETTERS.flatMap(first => LETTERS.map(second => first + second)).filter(code => !NO_COUNTRY.has(code) && german.of(code) && new Intl.Locale(`und-${code}`).region === code)
  const all = codes.map(value => ({ value, label: german.of(value) ?? value })).sort((a, b) => a.label.localeCompare(b.label, 'de'))
  const near = ['DE', 'AT', 'CH']
  return [...near.flatMap(code => all.filter(country => country.value === code)), ...all.filter(country => !near.includes(country.value))]
})()

/** Übersetzt einen Code oder Ländernamen; leer, wenn das Land nicht erkannt wird. */
export function countryCode(text: string): string {
  const value = text.trim().toLowerCase()
  if (!value) return ''
  return COUNTRY_CHOICES.find(country => [country.value, country.label, english.of(country.value) ?? ''].some(name => name.toLowerCase() === value))?.value ?? ''
}
export const countryName = (code: string) => COUNTRY_CHOICES.find(country => country.value === code)?.label ?? code

export interface AddressParts { customer_street: string; customer_address_extra: string; customer_zip: string; customer_city: string; customer_country: string }

/** Teilt einen alten Anschriftstext nur auf, wenn die letzte Zeile eindeutig PLZ und Ort in Deutschland nennt. */
export function splitAddress(text: string): AddressParts | null {
  const lines = text.split('\n').map(line => line.trim()).filter(Boolean)
  const place = /^(\d{5}) +(\S.*)$/.exec(lines[lines.length - 1] ?? '')
  if (!place || lines.length < 2) return null
  return { customer_street: lines[lines.length - 2], customer_address_extra: lines.slice(0, -2).join(', '), customer_zip: place[1], customer_city: place[2], customer_country: 'DE' }
}
