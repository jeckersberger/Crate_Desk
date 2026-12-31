// i18n: aus – die Auskunft geht an die betroffene Person
import type { Disclosure, Row } from './disclosure'
import { object, uuid } from './equipmentWire'
import { formatMoney, formatPercent } from './finance'
import { formatDateTime } from './moduleWire'

/** Technische Werte, die der betroffenen Person nichts sagen; in der JSON-Fassung bleiben sie. */
const HIDDEN = new Set(['revision', 'hash', 'previous_hash', 'checksum', 'prev_checksum', 'sequence_number', 'sha256', 'mime_type', 'has_content', 'reference_type', 'can_edit', 'can_delete', 'color'])
const MONEY = new Set(['delivery_net', 'total_net', 'total_vat', 'total_gross', 'amount_paid', 'amount_credited', 'amount_discounted', 'unit_price', 'unit_price_net', 'hourly_rate', 'budget', 'total_cost_cents', 'km_rate_cents', 'charge_cents', 'deposit', 'received', 'returned', 'retained', 'offset', 'held'])
const PERCENT = new Set(['discount_bp', 'discount_pct', 'cash_discount_pct', 'vat_rate'])

const LABELS: Record<string, string> = {
  name: 'Bezeichnung', company_name: 'Name', customer_number: 'Kundennummer', first_name: 'Vorname', last_name: 'Nachname', username: 'Benutzername',
  email: 'E-Mail', phone: 'Telefon', mobile: 'Mobil', website: 'Internetseite', position: 'Funktion', notes: 'Notizen', note: 'Notiz', content: 'Notiz', person: 'Person',
  billing_address_street: 'Rechnungsanschrift: Straße', billing_address_zip: 'Rechnungsanschrift: PLZ', billing_address_city: 'Rechnungsanschrift: Ort', billing_address_country: 'Rechnungsanschrift: Land',
  shipping_address_street: 'Lieferanschrift: Straße', shipping_address_zip: 'Lieferanschrift: PLZ', shipping_address_city: 'Lieferanschrift: Ort', shipping_address_country: 'Lieferanschrift: Land',
  tax_id: 'Steuerkennung', vat_id: 'USt-IdNr.', tax_number: 'Steuernummer', leitweg_id: 'Leitweg-ID', electronic_address: 'Elektronische Adresse', electronic_address_scheme: 'Art der elektronischen Adresse',
  discount_bp: 'Rabatt', document_language: 'Sprache der Belege', language: 'Sprache des Belegs', is_active: 'Aktiv', is_primary: 'Hauptansprechpartner', created_at: 'Angelegt', updated_at: 'Geändert', created_by_name: 'Angelegt von',
  role: 'Rolle', last_login: 'Letzte Anmeldung', failed_logins: 'Fehlversuche', locked_until: 'Gesperrt bis', must_change_password: 'Passwort muss geändert werden', two_factor_since: 'Zweiter Schritt seit',
  ip_address: 'IP-Adresse', user_agent: 'Gerät und Browser', last_activity: 'Letzte Aktivität', expires_at: 'Läuft ab', anonymized_at: 'Anonymisiert',
  project_number: 'Projektnummer', description: 'Beschreibung', status: 'Status', contact_name: 'Ansprechpartner', contact_email: 'E-Mail des Ansprechpartners', contact_phone: 'Telefon des Ansprechpartners',
  venue_name: 'Veranstaltungsort', venue_address: 'Anschrift des Orts', start_date: 'Beginn', end_date: 'Ende', setup_date: 'Aufbau', teardown_date: 'Abbau',
  title: 'Titel', assignee_name: 'Zugewiesen an', completed_by_name: 'Erledigt von', completed_at: 'Erledigt', due_at: 'Fällig', customer_name: 'Kunde', customer_email: 'E-Mail des Kunden', customer_address: 'Anschrift des Kunden',
  invoice_number: 'Rechnungsnummer', quote_number: 'Angebotsnummer', invoice_date: 'Rechnungsdatum', due_date: 'Fällig am', quote_date: 'Angebotsdatum', valid_until: 'Gültig bis', subject: 'Betreff',
  total_net: 'Netto', total_vat: 'Steuer', total_gross: 'Brutto', amount_paid: 'Bezahlt', file_name: 'Dateiname', file_size: 'Größe in Byte',
  pickup_address: 'Abholanschrift', delivery_address: 'Lieferanschrift', scheduled_at: 'Geplante Abfahrt', arrival_at: 'Geplante Ankunft',
  skills: 'Fähigkeiten', hourly_rate: 'Stundensatz', certificate_number: 'Zertifikatsnummer', issued_at: 'Ausgestellt', project_name: 'Projekt', response_message: 'Antwort', message: 'Nachricht',
  block_type: 'Art der Sperrzeit', date: 'Tag', activity: 'Tätigkeit', check_in_time: 'Arbeitsbeginn', check_out_time: 'Arbeitsende', break_minutes: 'Pause in Minuten', duration_minutes: 'Dauer in Minuten',
  action: 'Aktion', entity_type: 'Bereich', step: 'Teilschritt', details: 'Einzelheiten',
  venue_lat: 'Breitengrad des Orts', venue_lng: 'Längengrad des Orts', budget: 'Budget', currency: 'Währung', priority: 'Dringlichkeit', due_time: 'Uhrzeit', overdue: 'Überfällig', equipment_name: 'Gerät',
  invoice_type: 'Art der Rechnung', vat_rate: 'Steuersatz', kleinunternehmer: 'Kleinunternehmer', amount_credited: 'Gutgeschrieben', amount_discounted: 'Gewährtes Skonto', cash_discount_pct: 'Skonto', cash_discount_days: 'Skontofrist in Tagen', finalized_at: 'Festgeschrieben', issuer_tax_number: 'Steuernummer des Ausstellers',
  issuer_vat_id: 'USt-IdNr. des Ausstellers', performance_date: 'Leistungsdatum', customer_vat_id: 'USt-IdNr. des Kunden', is_reverse_charge: 'Steuerschuldnerschaft des Empfängers', cancellation_reason: 'Stornogrund',
  partial_percentage: 'Teilbetrag in Prozent', discount_pct: 'Rabatt', sent_at: 'Versendet', deductions: 'Abzüge', tax_note: 'Steuerhinweis', items: 'Positionen', quantity: 'Menge', unit: 'Einheit', unit_price: 'Einzelpreis',
  intro_text: 'Einleitung', outro_text: 'Schlusstext', payment_terms_days: 'Zahlungsziel in Tagen', customer_response: 'Antwort des Kunden', customer_response_message: 'Nachricht des Kunden', customer_response_at: 'Geantwortet',
  number: 'Nummer', mode: 'Art der Bestellung', company: 'Firma', street: 'Straße', zip: 'PLZ', city: 'Ort', country: 'Land', fulfilment: 'Übergabe', delivery_street: 'Lieferung: Straße', delivery_zip: 'Lieferung: PLZ', delivery_city: 'Lieferung: Ort',
  remark: 'Bemerkung', starts_at: 'Beginn', ends_at: 'Ende', days: 'Miettage', prices_shown: 'Preise gezeigt', delivery_net: 'Lieferkosten netto', delivery_km: 'Entfernung (km)', terms_text: 'Mietbedingungen', terms_accepted_at: 'Mietbedingungen zugestimmt', internal_note: 'Interne Notiz', closed_at: 'Abgeschlossen', unit_price_net: 'Einzelpreis netto', included: 'Enthalten', kind: 'Art',
  type: 'Art', km_start: 'Kilometerstand Beginn', km_end: 'Kilometerstand Ende', item_count: 'Anzahl Positionen', loaded_weight_kg: 'Gewicht in kg', loaded_volume_m3: 'Volumen in m³', total_cost_cents: 'Eigene Kosten', distance_km: 'Einfache Strecke in km', round_trip: 'Hin- und Rückfahrt', route_minutes: 'Fahrzeit in Minuten', km_rate_cents: 'Preis je km', billable: 'Wird berechnet', billed_km: 'Berechnete Kilometer', charge_cents: 'Fahrtpreis', has_delivery_proof: 'Liefernachweis vorhanden',
  deposit: 'Kaution', amount: 'Betrag', received: 'Erhalten', returned: 'Zurückgezahlt', retained: 'Einbehalten', offset: 'Verrechnet', held: 'Verwahrt', movements: 'Buchungen', method: 'Zahlungsart', reason: 'Grund', reversed: 'Storniert',
  hours_planned: 'Geplante Stunden', hours_actual: 'Geleistete Stunden', responded_at: 'Geantwortet', crew_member_name: 'Name', crew_member_email: 'E-Mail', location: 'Ort', break_seconds: 'Pause in Sekunden', break_started_at: 'Laufende Pause seit', avatar_url: 'Profilbild',
}

const VALUES: Record<string, string> = {
  draft: 'Entwurf', open: 'Offen', sent: 'Versendet', paid: 'Bezahlt', partially_paid: 'Teilweise bezahlt', overdue: 'Überfällig', cancelled: 'Storniert', accepted: 'Angenommen', declined: 'Abgelehnt', rejected: 'Abgelehnt', expired: 'Abgelaufen',
  planned: 'Geplant', confirmed: 'Bestätigt', pending: 'Ausstehend', active: 'Aktiv', completed: 'Abgeschlossen', in_progress: 'In Arbeit', in_transit: 'Unterwegs', invoiced: 'Abgerechnet', archived: 'Archiviert',
  received: 'Eingang', returned: 'Rückzahlung', retained: 'Einbehalt', offset: 'Verrechnung', partial: 'Teilweise erhalten', held: 'Verwahrt', settled: 'Abgeschlossen',
  bank_transfer: 'Überweisung', cash: 'Bar', card: 'Karte', paypal: 'PayPal', direct_debit: 'Lastschrift', other: 'Sonstige',
  quoted: 'Angebot erstellt', confirming: 'Wird bestätigt', request: 'Unverbindliche Anfrage', order: 'Zahlungspflichtige Bestellung', pickup: 'Abholung', delivery: 'Lieferung', device: 'Gerät', set: 'Set',
  admin: 'Administrator', manager: 'Manager', user: 'Mitarbeiter', viewer: 'Nur Ansicht', create: 'Angelegt', update: 'Geändert', delete: 'Gelöscht', execute: 'Ausgeführt', login: 'Angemeldet',
}
/** Nur in diesen Feldern stehen feste Werte; freie Texte bleiben, wie sie sind. */
const CODED = new Set(['status', 'role', 'action', 'mode', 'fulfilment', 'kind', 'method'])

const ENTITIES: Record<string, string> = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }
const escape = (value: string) => value.replace(/[&<>"']/g, sign => ENTITIES[sign])

const empty = (value: unknown) => value == null || value === '' || (Array.isArray(value) && value.length === 0) || (typeof value === 'object' && Object.keys(value).length === 0)

function shown(key: string, value: unknown): string {
  if (Array.isArray(value)) return value.every(item => typeof item !== 'object') ? escape(value.join(', ')) : value.map(item => object(item) ? entry(item) : escape(String(item))).join('')
  if (object(value)) return entry(value)
  if (typeof value === 'boolean') return value ? 'Ja' : 'Nein'
  if (typeof value === 'number' && MONEY.has(key)) return escape(formatMoney(value))
  if (typeof value === 'number' && PERCENT.has(key)) return escape(formatPercent(value))
  if (typeof value !== 'string') return escape(String(value))
  if (/^\d{4}-\d\d-\d\dT\d\d:\d\d/.test(value) && !Number.isNaN(Date.parse(value))) return escape(formatDateTime(value))
  if (/^\d{4}-\d\d-\d\d$/.test(value)) return value.split('-').reverse().join('.')
  return escape(CODED.has(key) ? VALUES[value] ?? value : value)
}

/** Interne Kennungen stehen nur in der JSON-Fassung. */
function entry(row: Row): string {
  const fields = Object.entries(row).filter(([key, value]) => !HIDDEN.has(key) && !empty(value) && !uuid(value))
  return `<dl>${fields.map(([key, value]) => `<div><dt>${escape(LABELS[key] ?? key)}</dt><dd>${shown(key, value)}</dd></div>`).join('')}</dl>`
}

const list = (items: string[]) => `<ul>${items.map(item => `<li>${escape(item)}</li>`).join('')}</ul>`

/** Lesbare Fassung ohne Skripte und ohne Verweise nach außen; alle Werte werden als Text ausgegeben. */
export function disclosureHtml(data: Disclosure): string {
  const gaps = data.sections.filter(section => section.missing)
  return `<!doctype html>
<html lang="de"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<title>Auskunft über gespeicherte Personendaten: ${escape(data.name)}</title>
<style>
body{max-width:52rem;margin:2rem auto;padding:0 1rem;font:16px/1.5 system-ui,sans-serif;color:#1b1f24;background:#fff}
h1{font-size:1.5rem}h2{margin-top:2.5rem;font-size:1.2rem;border-bottom:2px solid #d0d7de;padding-bottom:.3rem}
dl{margin:0 0 1rem;padding:.75rem 1rem;border:1px solid #d0d7de;border-radius:.4rem;break-inside:avoid}
dl div{display:grid;grid-template-columns:minmax(8rem,15rem) 1fr;gap:1rem}dt{color:#57606a}dd{margin:0;white-space:pre-wrap;overflow-wrap:anywhere}
.gap{padding:.75rem 1rem;border:1px solid #b35900;border-radius:.4rem;background:#fff8f0}
@media(max-width:36rem){dl div{grid-template-columns:1fr;gap:0;margin-bottom:.5rem}}
</style></head><body>
<h1>Auskunft über gespeicherte Personendaten</h1>
<p><strong>${escape(data.name)}</strong><br>Stand: ${escape(formatDateTime(data.createdAt))}</p>
${gaps.length ? `<div class="gap"><strong>Diese Auskunft ist unvollständig.</strong>${list(gaps.map(section => `${section.title}: ${section.missing}`))}</div>` : ''}
<p>Vor der Weitergabe bitte prüfen, ob Angaben über andere Personen enthalten sind, zum Beispiel in Notizen und Aufgaben. Interne Kennungen stehen nur in der JSON-Fassung.</p>
${data.sections.map(section => `<h2>${escape(section.title)}</h2>${section.missing ? `<p class="gap">${escape(section.missing)}</p>` : ''}${section.rows.length ? section.rows.map(entry).join('\n') : section.missing ? '' : '<p>Keine Angaben gespeichert.</p>'}`).join('\n')}
<h2>Nicht in dieser Datei enthalten</h2>
<p>Diese Stellen können ebenfalls Angaben zur Person enthalten und müssen einzeln geprüft werden:</p>
${list(data.notIncluded)}
</body></html>
`
}

export const disclosureJson = (data: Disclosure) => JSON.stringify({
  titel: 'Auskunft über gespeicherte Personendaten', person: data.name, stand: data.createdAt,
  vollstaendig: data.sections.every(section => !section.missing),
  bereiche: data.sections.map(section => ({ titel: section.title, ...(section.missing ? { hinweis: section.missing } : {}), eintraege: section.rows })),
  nicht_enthalten: data.notIncluded,
}, null, 2)

/** Dateiname ohne den Namen der Person, damit er nicht in Verläufen und Ordnerlisten auftaucht. */
export const disclosureName = (data: Disclosure, extension: string) => `auskunft-personendaten-${data.createdAt.slice(0, 10)}.${extension}`
