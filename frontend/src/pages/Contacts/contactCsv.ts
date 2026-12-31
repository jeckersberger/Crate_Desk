import Papa from 'papaparse'
import { CUSTOMER_FIELDS, emptyCustomer } from '../../services/customers'
import type { ContactPersonInput, CustomerInput, CustomerTexts } from '../../types/customer'

/** Zielfelder einer CSV-Spalte; Vor- und Nachname ergeben einen Ansprechpartner. */
export type ImportField = keyof CustomerTexts | 'tax_id' | 'house_number' | 'first_name' | 'last_name'
export const IMPORT_FIELDS: { value: ImportField; label: string }[] = [
  ...(Object.keys(CUSTOMER_FIELDS) as (keyof CustomerTexts)[]).map(value => ({ value, label: CUSTOMER_FIELDS[value].label })),
  { value: 'tax_id', label: 'USt-IdNr. oder Steuernummer' }, { value: 'house_number', label: 'Hausnummer' }, { value: 'first_name', label: 'Vorname' }, { value: 'last_name', label: 'Nachname' },
]

const ALIASES: Record<string, ImportField> = {
  firma: 'company_name', firmenname: 'company_name', company: 'company_name', kunde: 'company_name', kundennr: 'customer_number', 'kunden-nr': 'customer_number', 'e-mail': 'email', mail: 'email',
  'e-mail-adresse': 'email', telefonnummer: 'phone', phone: 'phone', handy: 'mobile', mobile: 'mobile', website: 'website', webseite: 'website', 'straße': 'billing_address_street',
  strasse: 'billing_address_street', street: 'billing_address_street', adresse: 'billing_address_street', hausnummer: 'house_number', postleitzahl: 'billing_address_zip', zip: 'billing_address_zip',
  stadt: 'billing_address_city', city: 'billing_address_city', country: 'billing_address_country', 'ust-id': 'vat_id', ustid: 'vat_id', 'ust-idnr': 'vat_id', 'umsatzsteuer-id': 'vat_id',
  notiz: 'notes', bemerkung: 'notes', vorname: 'first_name', nachname: 'last_name',
}

export function guessField(header: string): ImportField | '' {
  const key = header.trim().toLowerCase()
  return ALIASES[key] ?? IMPORT_FIELDS.find(field => field.label.toLowerCase() === key || field.value === key)?.value ?? ''
}

export interface CsvTable { headers: string[]; rows: string[][] }

/** Liest UTF-8 und die ältere Windows-Kodierung aus Excel, damit Umlaute erhalten bleiben. */
export async function readCsv(file: File): Promise<CsvTable> {
  if (file.size > 5 * 1024 * 1024) throw new Error('Die Datei ist größer als 5 MB.')
  const bytes = await file.arrayBuffer()
  let text: string
  try { text = new TextDecoder('utf-8', { fatal: true }).decode(bytes) } catch { text = new TextDecoder('windows-1252').decode(bytes) }
  const [headers, ...rows] = Papa.parse<string[]>(text, { skipEmptyLines: 'greedy' }).data
  if (!headers || rows.length === 0) throw new Error('Die Datei braucht eine Kopfzeile und mindestens eine Datenzeile.')
  if (rows.length > 2000) throw new Error('Bitte höchstens 2.000 Kontakte auf einmal importieren.')
  return { headers: headers.map(header => header.trim()), rows }
}

// Frühere Exporte führen USt-IdNr. und Steuernummer in einer Spalte.
const looksLikeVatId = (value: string) => /^(?!HR[AB])[A-Z]{2}[0-9A-Z+*]*\d{5}[0-9A-Z+*]*$/.test(value)

export interface ImportRow { line: number; customer: CustomerInput; person: ContactPersonInput | null }

/** Null, wenn die Zeile weder Firma noch Namen enthält. */
export function importRow(cells: string[], fields: (ImportField | '')[], line: number): ImportRow | null {
  const values: Partial<Record<ImportField, string>> = {}
  fields.forEach((field, index) => { const value = cells[index]?.trim(); if (field && value) values[field] = value })
  const { tax_id = '', house_number, first_name = '', last_name = '', ...customer } = values
  const personName = `${first_name} ${last_name}`.trim()
  if (!customer.company_name && !personName) return null
  if (customer.billing_address_street && house_number) customer.billing_address_street += ` ${house_number}`
  const vatId = tax_id.toUpperCase().replace(/[\s./-]/g, '')
  if (looksLikeVatId(vatId)) customer.vat_id ??= vatId
  else if (tax_id) customer.tax_number ??= tax_id
  return {
    line,
    customer: { ...emptyCustomer(), ...customer, company_name: customer.company_name || personName },
    person: customer.company_name && first_name && last_name ? { first_name, last_name, position: '', email: '', phone: '', mobile: '', notes: '', is_primary: true } : null,
  }
}
