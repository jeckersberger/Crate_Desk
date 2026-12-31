import { contactApi, projectApi } from '../../services/api'
import { countryCode, splitAddress, type AddressParts } from '../../services/eInvoice'
import { object } from '../../services/equipmentWire'
import { lineNet, moneyInput, parseMoney, parsePercent, parseQuantity, percentInput, quantityInput } from '../../services/finance'
import { wireReader } from '../../services/moduleWire'
import { moduleVisible } from '../../stores/moduleStore'
import type { ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import type { ArticleRef, CashDiscountTerms, DocumentItem, DocumentItemInput, EInvoiceData, Invoice, InvoiceInput, LineSection, LineUsage, Quote } from '../../types/invoice'
import { translateLine } from './documentLanguage'
import { DEFAULT_UNIT } from './documentText'
import { isBilled, projectTours, tripLine } from './tripLines'
import { discountInput, projectRental, rentalLine, type LineRental } from './rentalLines'

// Eingabeform für Angebote und Rechnungen: Texte wie getippt, Umrechnung erst beim Speichern.

export interface DraftLine {
  key: string; description: string; quantity: string; unit: string; price: string; vat: string; discount: string
  section: LineSection; category: string; contents: string; duration: string; durationUnit: string
  /** 'unit': Der Preis gilt je Tag oder Stunde. 'total': Er gilt für die ganze Dauer. */
  priceFor: 'unit' | 'total'
  equipmentId?: string | null
  article?: ArticleRef
  rental?: LineRental
}
export interface DocumentDraft {
  /** Sprache des gedruckten Belegs, unabhängig von der Oberfläche. */
  language: string
  customer_id: string | null
  customer_name: string
  customer_email: string
  customer_address: string
  customer_vat_id: string
  /** Nur Rechnungen: getrennte Anschrift und Angaben zur E-Rechnung. */
  electronic: EInvoiceData
  project: ProjectChoice | null
  vat: string
  taxFree: boolean
  discount: string
  /** Skonto in Prozent und Frist in Tagen; beide leer heißt keines. */
  cashPct: string
  cashDays: string
  notes: string
  lines: DraftLine[]
}

export const emptyLine = (vat: string): DraftLine => ({ key: crypto.randomUUID(), description: '', quantity: '1', unit: DEFAULT_UNIT, price: '', vat, discount: '', section: 'other', category: '', contents: '', duration: '', durationUnit: 'Tage', priceFor: 'unit' })
/** Verbrauchsmaterial und Fahrten haben keine Dauer. */
export const hasDuration = (section: LineSection) => section !== 'consumable' && section !== 'transport'
/** Neue Art einer Position mit den üblichen Einheiten; Eingetragenes bleibt stehen. */
export function withSection(line: DraftLine, section: LineSection): DraftLine {
  const unit = section === 'staff' && line.unit === DEFAULT_UNIT ? 'Personen' : section !== 'staff' && line.unit === 'Personen' ? DEFAULT_UNIT : line.unit
  return { ...line, section, unit, durationUnit: line.duration ? line.durationUnit : section === 'staff' ? 'Stunden' : 'Tage' }
}
const noAddress: AddressParts = { customer_street: '', customer_address_extra: '', customer_zip: '', customer_city: '', customer_country: 'DE' }
const emptyElectronic: EInvoiceData = {
  ...noAddress, e_invoice_format: 'zugferd', customer_electronic_address: '', customer_electronic_address_scheme: '', leitweg_id: '', customer_reference: '', purchase_order_number: '',
  payment_means_code: '58', tax_exemption_category: '', tax_exemption_reason: '',
}
export const emptyDraft = (taxFree: boolean, terms = { cashPct: 0, cashDays: 0 }): DocumentDraft => ({
  language: 'de', customer_id: null, customer_name: '', customer_email: '', customer_address: '', customer_vat_id: '', electronic: emptyElectronic, project: null,
  vat: taxFree ? '0' : '19', taxFree, discount: '', cashPct: terms.cashPct ? percentInput(terms.cashPct) : '', cashDays: terms.cashDays ? String(terms.cashDays) : '', notes: '', lines: [emptyLine(taxFree ? '0' : '19')],
})

export const hasStreetAddress = (data: AddressParts) => [data.customer_street, data.customer_address_extra, data.customer_zip, data.customer_city].some(value => value.trim())

/** Ältere Entwürfe kennen nur den Anschriftstext; er wird aufgeteilt, wenn das eindeutig ist. */
function electronicFrom(invoice: Invoice): EInvoiceData {
  const data = Object.fromEntries(Object.keys(emptyElectronic).map(key => [key, invoice[key as keyof EInvoiceData]])) as unknown as EInvoiceData
  const address = hasStreetAddress(data) ? null : splitAddress(invoice.customer_address)
  return { ...data, customer_country: data.customer_country || 'DE', payment_means_code: data.payment_means_code || '58', ...address }
}

export function draftFrom(document: Invoice | Quote, items: DocumentItem[]): DocumentDraft {
  return {
    language: document.language, customer_id: document.customer_id, customer_name: document.customer_name, customer_email: document.customer_email, customer_address: document.customer_address,
    customer_vat_id: 'customer_vat_id' in document ? document.customer_vat_id : '', electronic: 'customer_vat_id' in document ? electronicFrom(document) : emptyElectronic, project: document.project_id ? { id: document.project_id, name: 'Zugeordnetes Projekt' } : null,
    vat: percentInput(document.vat_rate), taxFree: document.kleinunternehmer, discount: document.discount_pct ? percentInput(document.discount_pct) : '', notes: document.notes,
    cashPct: document.cash_discount_pct ? percentInput(document.cash_discount_pct) : '', cashDays: document.cash_discount_days ? String(document.cash_discount_days) : '',
    lines: items.map(item => ({
      key: item.id, description: item.description, quantity: quantityInput(item.quantity), unit: item.unit, price: moneyInput(item.duration_rate || item.unit_price),
      section: item.section, category: item.category, contents: item.contents, duration: item.duration ? quantityInput(item.duration) : '', durationUnit: item.duration_unit || 'Tage',
      priceFor: item.duration > 0 && !item.duration_rate ? 'total' as const : 'unit' as const,
      vat: percentInput(item.vat_rate), discount: item.discount_pct ? percentInput(item.discount_pct) : '', equipmentId: item.equipment_id, article: item.article,
    })),
  }
}

export const isBlank = (line: DraftLine) => !line.description.trim() && !line.price.trim()

/** Dauer einer Zeile und der Einzelpreis, der sich daraus ergibt. */
function readUsage(line: DraftLine, price: number): { usage: LineUsage; unit_price: number } | null {
  const usage: LineUsage = { section: line.section, category: line.section === 'rental' ? line.category.trim() : '', contents: line.contents.trim(), duration: 0, duration_unit: '', duration_rate: 0 }
  if (!hasDuration(line.section) || !line.duration.trim()) return { usage, unit_price: price }
  const duration = parseQuantity(line.duration) ?? 0
  if (duration <= 0 || duration > 100_000) return null
  Object.assign(usage, { duration, duration_unit: line.durationUnit.trim() || 'Tage' })
  if (line.priceFor === 'total' || price === 0) return { usage, unit_price: price }
  return { usage: { ...usage, duration_rate: price }, unit_price: lineNet({ quantity: duration, unit_price: price, discount_pct: 0, vat_rate: 0 }) }
}

/** Wandelt eine Zeile um; der Text nennt den ersten Fehler. */
export function readLine(line: DraftLine, position: number): DocumentItemInput | string {
  const quantity = parseQuantity(line.quantity) ?? 0
  const price = parseMoney(line.price), vat_rate = parsePercent(line.vat), discount_pct = parsePercent(line.discount)
  if (!line.description.trim()) return `Position ${position}: Bitte eine Beschreibung eingeben.`
  if (quantity <= 0 || quantity > 100_000) return `Position ${position}: Bitte eine Menge größer als 0 eingeben, zum Beispiel 2 oder 2,5 (höchstens drei Nachkommastellen).`
  if (price === null || price < 0) return `Position ${position}: Bitte einen gültigen Einzelpreis eingeben, zum Beispiel 120,50.`
  if (vat_rate === null || vat_rate > 3000) return `Position ${position}: Der Steuersatz muss zwischen 0 und 30 % liegen.`
  if (discount_pct === null) return `Position ${position}: Der Rabatt muss zwischen 0 und 100 % liegen.`
  const priced = readUsage(line, price)
  if (!priced) return `Position ${position}: Bitte eine Dauer größer als 0 eingeben, zum Beispiel 3 oder 7,5, oder das Feld leer lassen.`
  return {
    ...priced.usage, description: line.description.trim(), quantity, unit: line.unit.trim() || DEFAULT_UNIT, unit_price: priced.unit_price, vat_rate, discount_pct, position,
    equipment_id: line.equipmentId ?? null, ...(line.article ? { article: line.article } : {}),
  }
}

export const previewItems = (lines: DraftLine[]) => lines.map(readLine).filter((item): item is DocumentItemInput => typeof item !== 'string')

/** Satz und Frist gehören zusammen; wirft bei halben oder ungültigen Angaben. */
export function readCashTerms(pct: string, days: string): CashDiscountTerms {
  if (!pct.trim() && !days.trim()) return { cash_discount_pct: 0, cash_discount_days: 0 }
  const cash_discount_pct = parsePercent(pct) ?? 0, cash_discount_days = /^\d{1,3}$/.test(days.trim()) ? Number(days) : 0
  if (cash_discount_pct < 1 || cash_discount_pct > 2000 || cash_discount_days < 1 || cash_discount_days > 365) throw new Error('Für Skonto bitte einen Satz bis 20 % und eine Frist von 1 bis 365 Tagen angeben, oder beide Felder leer lassen.')
  return { cash_discount_pct, cash_discount_days }
}

/** Gemeinsame Felder für den Dienst; wirft bei ungültigen Eingaben eine lesbare Meldung. */
export function readDraft(draft: DocumentDraft) {
  if (!draft.customer_name.trim()) throw new Error('Bitte den Namen des Kunden eingeben.')
  const vat_rate = parsePercent(draft.vat), discount_pct = parsePercent(draft.discount)
  if (vat_rate === null || vat_rate > 3000) throw new Error('Der Steuersatz muss zwischen 0 und 30 % liegen.')
  if (discount_pct === null) throw new Error('Der Gesamtrabatt muss zwischen 0 und 100 % liegen.')
  const items = draft.lines.filter(line => !isBlank(line)).map((line, index) => {
    const item = readLine(line, index + 1)
    if (typeof item === 'string') throw new Error(item)
    return draft.taxFree ? { ...item, vat_rate: 0 } : item
  })
  if (items.length === 0) throw new Error('Bitte mindestens eine Position eingeben.')
  return {
    language: draft.language, customer_id: draft.customer_id, customer_name: draft.customer_name.trim(), customer_email: draft.customer_email.trim(), customer_address: draft.customer_address.trim(),
    project_id: draft.project?.id ?? null, vat_rate: draft.taxFree ? 0 : vat_rate, kleinunternehmer: draft.taxFree, discount_pct, ...readCashTerms(draft.cashPct, draft.cashDays), notes: draft.notes.trim(), items,
  }
}

/** Zusätzliche Angaben einer Rechnung; ohne getrennte Anschrift bleibt der alte Text erhalten. */
export function readInvoiceDraft(draft: DocumentDraft, reverse: boolean): Omit<InvoiceInput, 'invoice_type' | 'invoice_date' | 'due_date' | 'performance_date'> {
  const input = readDraft(draft)
  const electronic = Object.fromEntries(Object.entries(draft.electronic).map(([key, value]) => [key, value.trim()])) as unknown as EInvoiceData
  const split = hasStreetAddress(electronic)
  if (split && !electronic.customer_country) throw new Error('Bitte das Land des Kunden wählen.')
  if (!needsExemption(input.items, draft.taxFree || reverse)) Object.assign(electronic, { tax_exemption_category: '', tax_exemption_reason: '' })
  return { ...input, ...electronic, customer_address: split ? '' : input.customer_address, customer_vat_id: draft.customer_vat_id.trim(), is_reverse_charge: reverse }
}

/** 0 % ohne Kleinunternehmerregelung und Reverse Charge verlangt eine Begründung. */
export const needsExemption = (items: { vat_rate: number }[], taxFree: boolean) => !taxFree && items.some(item => item.vat_rate === 0)

export interface CustomerChoice { id: string; name: string; email: string; address: string; vat_id: string; leitweg_id: string; discount: number; language: string; electronic: Partial<EInvoiceData> }

function parseCustomer(raw: unknown): CustomerChoice {
  const read = wireReader(raw, 'Kunde')
  const country = read.text('billing_address_country'), leitweg = read.text('leitweg_id')
  const place = [read.text('billing_address_zip'), read.text('billing_address_city')].filter(Boolean).join(' ')
  return {
    id: read.id('id'), name: read.text('company_name'), email: read.text('email'),
    address: [read.text('billing_address_street'), place, /^(de|deutschland|)$/i.test(country) ? '' : country].filter(Boolean).join('\n'),
    vat_id: read.text('vat_id'), leitweg_id: leitweg, discount: read.optional('discount_bp', read.number) ?? 0, language: read.optional('document_language', read.text) || 'de',
    electronic: {
      customer_street: read.text('billing_address_street'), customer_address_extra: '', customer_zip: read.text('billing_address_zip'), customer_city: read.text('billing_address_city'),
      // Ein unbekannter Ländername bleibt leer, damit niemand versehentlich „Deutschland“ übernimmt.
      customer_country: country ? countryCode(country) : 'DE',
      customer_electronic_address: read.text('electronic_address'), customer_electronic_address_scheme: read.text('electronic_address_scheme'), leitweg_id: leitweg,
    },
  }
}

export async function searchCustomers(search: string): Promise<{ items: CustomerChoice[]; total: number }> {
  const raw: unknown = await contactApi.list({ search: search || undefined })
  const rows = object(raw) && 'data' in raw ? raw.data : raw
  if (!Array.isArray(rows)) throw new Error('Die Kundenliste konnte nicht gelesen werden.')
  const total = object(raw) && object(raw.meta) && typeof raw.meta.total === 'number' ? raw.meta.total : rows.length
  return { items: rows.map(parseCustomer), total }
}
export const loadCustomer = async (id: string): Promise<CustomerChoice> => parseCustomer(await contactApi.getById(id))

/** Kunden mit Leitweg-ID sind Behörden und erhalten XRechnung; sonst bleibt die Wahl bestehen. */
function customerFormat(current: EInvoiceData, leitweg: string) {
  if (leitweg) return 'xrechnung'
  return current.leitweg_id && current.e_invoice_format === 'xrechnung' ? 'zugferd' : current.e_invoice_format
}

/** Mietzeilen bekommen den Rabatt des neuen Kunden, außer er wurde von Hand geändert. */
function applyDiscount(line: DraftLine, discount: string): DraftLine {
  if (!line.rental || line.discount !== line.rental.discount) return line
  return { ...line, discount, rental: { ...line.rental, discount } }
}

/** Wechselt die Sprache des Belegs samt der Mietzeiträume in den Positionen. */
export const inLanguage = (draft: DocumentDraft, language: string): DocumentDraft => ({ ...draft, language, lines: draft.lines.map(line => ({ ...line, description: translateLine(line.description, language) })) })

export const applyCustomer = (draft: DocumentDraft, customer: CustomerChoice): DocumentDraft => inLanguage({
  ...draft, lines: draft.lines.map(line => applyDiscount(line, discountInput(customer.discount))), customer_id: customer.id, customer_name: customer.name, customer_email: customer.email, customer_address: customer.address, customer_vat_id: customer.vat_id,
  electronic: { ...draft.electronic, ...customer.electronic, e_invoice_format: customerFormat(draft.electronic, customer.leitweg_id) },
}, customer.language)

/** Fahrten des Projekts mit Preis; ein Ausfall des Transports darf keinen Beleg verhindern. */
async function projectTrips(projectId: string, draft: DocumentDraft): Promise<{ lines: DraftLine[]; hint: string }> {
  if (!moduleVisible('team')) return { lines: [], hint: '' }
  try {
    const lines = (await projectTours(projectId)).filter(isBilled).map(tour => tripLine(emptyLine(draft.vat), tour, draft.language))
    return { lines, hint: lines.length ? ' Die Fahrten stehen als eigene Positionen am Ende.' : '' }
  } catch { return { lines: [], hint: ' Die Fahrten des Projekts konnten nicht geladen werden; bitte bei Bedarf selbst ergänzen.' } }
}

/** Füllt einen neuen Beleg aus Projekt, Kunde, Geräten und Fahrten; nichts wird erfunden. */
export async function draftFromProject(draft: DocumentDraft, projectId: string): Promise<{ draft: DocumentDraft; hint: string; end: string }> {
  const project = await projectApi.getById(projectId)
  const [rental, trips] = await Promise.all([projectRental(project), projectTrips(project.id, draft)])
  let next: DocumentDraft = { ...draft, project: { id: project.id, name: project.name, start_date: project.start_date, end_date: project.end_date, start_at: project.start_at, end_at: project.end_at } }
  const lines = [...rental.lines.map(line => rentalLine(emptyLine(draft.vat), line.request, line.priced, rental.discount, draft.language)), ...trips.lines]
  if (lines.length > 0) next.lines = lines
  if (project.customer_id) next = applyCustomer(next, await loadCustomer(project.customer_id))
  else if (project.client_name) next = { ...next, customer_name: project.client_name, customer_email: project.client_email ?? '' }
  const missing = rental.lines.filter(line => !line.priced.price).length
  const hint = rental.lines.length === 0 ? 'Dem Projekt sind keine Geräte zugewiesen; bitte die Positionen selbst eingeben.'
    : missing > 0 ? `${missing} ${missing === 1 ? 'Position hat' : 'Positionen haben'} keinen hinterlegten Mietpreis; bitte ergänzen.`
      : 'Positionen aus den Geräten des Projekts übernommen. Bitte Mietdauer und Preise prüfen.'
  return { draft: next, hint: hint + trips.hint, end: project.end_date.slice(0, 10) }
}
