import axios from 'axios'
import { api } from './api'
import { addDays, fetchFile, fetchPage, listOf, percentOf, today, type Page } from './finance'
import { object } from './equipmentWire'
import { wireReader, wireRequest } from './moduleWire'
import {
  ARTICLE_KINDS, DUNNING_LEVEL_LABELS, DUNNING_STATUS_LABELS, E_INVOICE_FORMAT_LABELS, INVOICE_PAYMENT_LABELS, INVOICE_STATUS_LABELS, INVOICE_TYPE_LABELS, MATCH_LABELS, QUOTE_STATUS_LABELS,
  type Advance, type BankImport, type BankTransaction, type CashDiscountTerms, type Deduction, type DocumentItem, type DunningConfig, type DunningDelivery, type DunningEntry, type DunningLevel, type EInvoiceCheck, type EInvoiceData, type EInvoiceFormat, type Invoice,
  type InvoiceFilter, type InvoiceInput, type InvoicePayment, type InvoicePaymentEntry, type InvoiceStats, type InvoiceStatus, type InvoiceType, type MatchResult, type OverdueInvoice, type PaymentInput, type InvoicePaymentMethod, type PublicQuote,
  type Quote, type QuoteInput, type QuoteStatus,
  LINE_SECTIONS, type LineSection, type LineUsage,
} from '../types/invoice'

const INVOICES = '/api/v1/invoices'
const QUOTES = '/api/v1/quotes'
const DUNNING = '/api/v1/dunning'
const BANKING = '/api/v1/banking'
const NO_ID = '00000000-0000-0000-0000-000000000000'

type Reader = ReturnType<typeof wireReader>
/** Der Dienst lässt leere Texte bei einigen Feldern weg. */
const optionalText = (read: Reader, key: string) => read.optional(key, read.text) ?? ''
const optionalNumber = (read: Reader, key: string) => read.optional(key, read.number) ?? 0
const documentLanguage = (read: Reader) => optionalText(read, 'language') || 'de'

const cashTerms = (read: Reader): CashDiscountTerms => ({ cash_discount_pct: optionalNumber(read, 'cash_discount_pct'), cash_discount_days: optionalNumber(read, 'cash_discount_days') })

const format = (read: Reader, key: string): EInvoiceFormat => optionalText(read, key) ? read.oneOf<EInvoiceFormat>(key, E_INVOICE_FORMAT_LABELS) : ''

const eInvoiceData = (read: Reader): EInvoiceData => ({
  e_invoice_format: format(read, 'e_invoice_format'), customer_street: optionalText(read, 'customer_street'), customer_address_extra: optionalText(read, 'customer_address_extra'),
  customer_zip: optionalText(read, 'customer_zip'), customer_city: optionalText(read, 'customer_city'), customer_country: optionalText(read, 'customer_country'),
  customer_electronic_address: optionalText(read, 'customer_electronic_address'), customer_electronic_address_scheme: optionalText(read, 'customer_electronic_address_scheme'),
  leitweg_id: optionalText(read, 'leitweg_id'), customer_reference: optionalText(read, 'customer_reference'), purchase_order_number: optionalText(read, 'purchase_order_number'),
  payment_means_code: optionalText(read, 'payment_means_code'), tax_exemption_category: optionalText(read, 'tax_exemption_category'), tax_exemption_reason: optionalText(read, 'tax_exemption_reason'),
})

function parseCheck(raw: unknown): EInvoiceCheck {
  const read = wireReader(raw, 'E-Rechnung')
  return {
    format: format(read, 'format'),
    missing: read.list('missing', entry => { if (typeof entry !== 'string') throw new Error('E-Rechnung: Die Antwort des Servers ist unvollständig. Bitte neu laden.'); return entry }),
  }
}

function parseDeduction(raw: unknown): Deduction {
  const read = wireReader(raw, 'Abschlag')
  return {
    invoice_id: read.optional('invoice_id', read.id), invoice_type: read.oneOf('invoice_type', { ...INVOICE_TYPE_LABELS, rounding: '' }), number: read.text('number'), date: read.optional('date', read.day) ?? '',
    groups: read.list('groups', group => { const row = wireReader(group, 'Abschlag'); return { rate: row.number('rate'), net: row.number('net'), vat: row.number('vat') } }),
  }
}

function parseAdvance(raw: unknown): Advance {
  const read = wireReader(raw, 'Abschlag')
  return { ...parseDeduction(raw), open: read.number('open'), credited: read.number('credited'), own: read.flag('own') }
}

function parseInvoice(raw: unknown): Invoice {
  const read = wireReader(raw, 'Rechnung')
  return {
    id: read.id('id'), language: documentLanguage(read), invoice_number: read.text('invoice_number'), invoice_type: read.oneOf('invoice_type', INVOICE_TYPE_LABELS), status: read.oneOf('status', INVOICE_STATUS_LABELS),
    customer_name: read.text('customer_name'), customer_email: read.text('customer_email'), customer_address: read.text('customer_address'), customer_vat_id: optionalText(read, 'customer_vat_id'),
    customer_id: read.optional('customer_id', read.id), project_id: read.optional('project_id', read.id), quote_id: read.optional('quote_id', read.id),
    invoice_date: read.day('invoice_date'), due_date: read.day('due_date'), performance_date: read.optional('performance_date', read.day) ?? '',
    vat_rate: read.number('vat_rate'), kleinunternehmer: read.flag('kleinunternehmer'), is_reverse_charge: read.flag('is_reverse_charge'), discount_pct: read.number('discount_pct'), ...cashTerms(read),
    total_net: read.number('total_net'), total_vat: read.number('total_vat'), total_gross: read.number('total_gross'), amount_paid: read.number('amount_paid'),
    amount_credited: optionalNumber(read, 'amount_credited'), amount_discounted: optionalNumber(read, 'amount_discounted'), deductions: read.optional('deductions', key => read.list(key, parseDeduction)) ?? [], notes: read.text('notes'),
    original_invoice_id: read.optional('original_invoice_id', read.id), reversal_invoice_id: read.optional('reversal_invoice_id', read.id), cancellation_reason: optionalText(read, 'cancellation_reason'),
    tax_note: optionalText(read, 'tax_note'), ...eInvoiceData(read),
    partial_percentage: read.optional('partial_percentage', read.number), finalized_at: read.optional('finalized_at', read.time), sent_at: read.optional('sent_at', read.time), created_at: read.time('created_at'),
  }
}

/** Belege aus älteren Ständen kennen Abschnitt und Dauer noch nicht. */
function parseUsage(read: ReturnType<typeof wireReader>): LineUsage {
  const section = read.optional('section', read.text) ?? ''
  return {
    section: section in LINE_SECTIONS ? section as LineSection : 'other', category: read.optional('category', read.text) ?? '', contents: read.optional('contents', read.text) ?? '',
    duration: read.optional('duration', read.quantity) ?? 0, duration_unit: read.optional('duration_unit', read.text) ?? '', duration_rate: read.optional('duration_rate', read.number) ?? 0,
  }
}

function parseItem(raw: unknown): DocumentItem {
  const read = wireReader(raw, 'Position')
  const article = read.optional('article', key => { const ref = wireReader((raw as Record<string, unknown>)[key], 'Position'); return { kind: ref.oneOf('kind', ARTICLE_KINDS), id: ref.id('id') } })
  return {
    id: read.id('id'), description: read.text('description'), quantity: read.quantity('quantity'), unit: read.text('unit'), unit_price: read.number('unit_price'),
    vat_rate: read.number('vat_rate'), discount_pct: read.number('discount_pct'), position: read.number('position'), equipment_id: read.optional('equipment_id', read.id),
    ...parseUsage(read), ...(article ? { article } : {}),
  }
}

function parsePayment(raw: unknown): InvoicePayment {
  const read = wireReader(raw, 'Zahlung'), method = read.text('payment_method')
  // Altbestände enthalten frei eingegebene Zahlungsarten.
  return { id: read.id('id'), amount: read.number('amount'), discount: optionalNumber(read, 'discount'), payment_date: read.day('payment_date'), payment_method: method in INVOICE_PAYMENT_LABELS ? method as InvoicePaymentMethod : 'other', reference: read.text('reference'), reversed: read.flag('reversed'), reverses_payment_id: read.optional('reverses_payment_id', read.id) }
}

function parsePaymentEntry(raw: unknown): InvoicePaymentEntry {
  const read = wireReader(raw, 'Zahlung')
  return { ...parsePayment(raw), invoice_id: read.id('invoice_id'), invoice_number: read.text('invoice_number'), customer_name: read.text('customer_name') }
}

function parseStats(raw: unknown): InvoiceStats {
  const read = wireReader(raw, 'Rechnungsauswertung')
  return {
    discount_net: optionalNumber(read, 'discount_net'), discount_vat: optionalNumber(read, 'discount_vat'),
    invoiced_net: read.number('invoiced_net'), invoiced_vat: read.number('invoiced_vat'), invoiced_gross: read.number('invoiced_gross'), received: read.number('received'),
    open_amount: read.number('open_amount'), open_count: read.number('open_count'), overdue_amount: read.number('overdue_amount'), overdue_count: read.number('overdue_count'),
    months: read.list('months', month => {
      const row = wireReader(month, 'Rechnungsauswertung')
      return { month: row.text('month'), net: row.number('net'), vat: row.number('vat'), gross: row.number('gross'), received: row.number('received') }
    }),
  }
}

function parseQuote(raw: unknown): Quote {
  const read = wireReader(raw, 'Angebot')
  return {
    id: read.id('id'), language: documentLanguage(read), quote_number: read.text('quote_number'), status: read.oneOf('status', QUOTE_STATUS_LABELS),
    customer_name: read.text('customer_name'), customer_email: read.text('customer_email'), customer_address: read.text('customer_address'),
    customer_id: read.optional('customer_id', read.id), project_id: read.optional('project_id', read.id),
    subject: read.text('subject'), intro_text: read.text('intro_text'), outro_text: read.text('outro_text'), quote_date: read.day('quote_date'), valid_until: read.day('valid_until'),
    vat_rate: read.number('vat_rate'), kleinunternehmer: read.flag('kleinunternehmer'), payment_terms_days: read.number('payment_terms_days'), deposit: optionalNumber(read, 'deposit'), discount_pct: read.number('discount_pct'), ...cashTerms(read),
    total_net: read.number('total_net'), total_vat: read.number('total_vat'), total_gross: read.number('total_gross'), notes: read.text('notes'),
    converted_invoice_id: read.optional('converted_invoice_id', read.id), public_token: optionalText(read, 'public_token'),
    customer_response: optionalText(read, 'customer_response'), customer_response_message: optionalText(read, 'customer_response_message'),
    customer_response_at: read.optional('customer_response_at', read.time), created_at: read.time('created_at'),
  }
}

function parseDunning(raw: unknown): DunningEntry {
  const read = wireReader(raw, 'Mahnung')
  return {
    id: read.id('id'), invoice_id: read.id('invoice_id'), level: read.oneOf('level', DUNNING_LEVEL_LABELS), fee_cents: read.number('fee_cents'), sent_at: read.optional('sent_at', read.time),
    status: read.oneOf('status', DUNNING_STATUS_LABELS), notes: read.text('notes'), delivery: optionalText(read, 'delivery'), sent_to: optionalText(read, 'sent_to'), created_at: read.time('created_at'),
    invoice_number: optionalText(read, 'invoice_number'), customer_name: optionalText(read, 'customer_name'), customer_email: optionalText(read, 'customer_email'), remaining: optionalNumber(read, 'remaining'),
  }
}

const optionalLevel = (read: Reader, key: string) => optionalText(read, key) ? read.oneOf<DunningLevel>(key, DUNNING_LEVEL_LABELS) : null

function parseOverdue(raw: unknown): OverdueInvoice {
  const read = wireReader(raw, 'Überfällige Rechnung')
  return {
    invoice: parseInvoice(object(raw) ? raw.invoice : null), days_overdue: read.number('days_overdue'), suggested_level: optionalLevel(read, 'suggested_level'),
    suggested_fee: read.number('suggested_fee'), last_level: optionalLevel(read, 'last_level'), has_pending: read.flag('has_pending'),
  }
}

function parseConfig(raw: unknown): DunningConfig {
  const read = wireReader(raw, 'Mahneinstellungen')
  return {
    reminder_days: read.number('reminder_days'), dunning1_days: read.number('dunning1_days'), dunning2_days: read.number('dunning2_days'),
    reminder_fee: read.number('reminder_fee'), dunning1_fee: read.number('dunning1_fee'), dunning2_fee: read.number('dunning2_fee'), auto_send: read.flag('auto_send'),
  }
}

function parseTransaction(raw: unknown): BankTransaction {
  const read = wireReader(raw, 'Kontobewegung')
  return {
    id: read.id('id'), booking_date: read.day('booking_date'), amount: read.number('amount'), currency: read.text('currency'), reference: read.text('reference'),
    counterparty_name: read.text('counterparty_name'), counterparty_iban: read.text('counterparty_iban'), matched_invoice_id: read.optional('matched_invoice_id', read.id),
    match_confidence: read.oneOf('match_confidence', MATCH_LABELS), matched_invoice_number: optionalText(read, 'matched_invoice_number'), matched_customer_name: optionalText(read, 'matched_customer_name'),
  }
}

/** Beim Ändern entfernt die Null-Kennung eine Zuordnung; fehlende Felder blieben unverändert. */
const updateBody = <T extends { customer_id: string | null; project_id: string | null }>(input: T) => ({ ...input, customer_id: input.customer_id ?? NO_ID, project_id: input.project_id ?? NO_ID })

const claimTypes: InvoiceType[] = ['invoice', 'partial', 'advance', 'final'], openStatuses: InvoiceStatus[] = ['finalized', 'sent', 'partial_paid', 'overdue']
/** Belege, die eine Zahlung verlangen; Gutschrift, Storno und Proforma gehören nicht dazu. */
export const isClaim = (invoice: Invoice) => claimTypes.includes(invoice.invoice_type)
/** Was der Kunde nach Zahlungen, Gutschriften und Skonto noch schuldet. */
export const openAmount = (invoice: Invoice) => invoice.total_gross - invoice.amount_paid - invoice.amount_credited - invoice.amount_discounted
/** Skonto, das der Kunde jetzt noch abziehen kann, wie im Dienst gerechnet; until ist der letzte Tag. */
export function cashDiscount(invoice: Invoice): { amount: number; until: string } | null {
  if (!isClaim(invoice) || invoice.cash_discount_pct <= 0 || invoice.cash_discount_days <= 0 || invoice.amount_discounted > 0) return null
  const amount = percentOf(invoice.total_gross - invoice.amount_credited, invoice.cash_discount_pct)
  return amount > 0 && amount < openAmount(invoice) ? { amount, until: addDays(invoice.invoice_date, invoice.cash_discount_days) } : null
}
/** Offene Forderung wie im Dienst: abgeschlossen, nicht storniert und noch nicht voll bezahlt. */
export const isOpenInvoice = (invoice: Invoice) => isClaim(invoice) && openStatuses.includes(invoice.status) && openAmount(invoice) > 0
export const isOverdueInvoice = (invoice: Invoice) => isOpenInvoice(invoice) && invoice.due_date !== '' && invoice.due_date < today()
/** Der gespeicherte Status wechselt erst beim Mahnen auf überfällig; angezeigt wird es ab dem ersten Tag. */
export const shownStatus = (invoice: Invoice): InvoiceStatus => isOverdueInvoice(invoice) ? 'overdue' : invoice.status

export const invoicesApi = {
  list: (filter: InvoiceFilter, page: number, perPage: number): Promise<Page<Invoice>> => fetchPage(INVOICES, { ...filter, page, per_page: perPage }, 'Rechnungen', parseInvoice),
  /** Ohne Zeitraum gilt das laufende Jahr, für ein Projekt die letzten zehn Jahre (Höchstgrenze des Dienstes). */
  stats: (filter: Pick<InvoiceFilter, 'from' | 'to' | 'project_id'> = {}) => {
    const year = Number(today().slice(0, 4))
    const params = { from: `${filter.project_id ? year - 9 : year}-01-01`, to: `${year}-12-31`, ...filter }
    return api.get<unknown>(`${INVOICES}/stats`, { params }).then(response => parseStats(response.data))
  },
  get: (id: string) => wireRequest('get', `${INVOICES}/${id}`, parseInvoice),
  items: (id: string) => wireRequest('get', `${INVOICES}/${id}/items`, listOf(parseItem, 'Positionen')),
  /** Alle Zahlungen eines Jahres nach Zahltag, Gegenbuchungen und Rückzahlungen eingeschlossen. */
  paymentsOfYear: (year: string) => api.get<unknown>(`${INVOICES}/payments`, { params: { from: `${year}-01-01`, to: `${year}-12-31` } }).then(response => listOf(parsePaymentEntry, 'Zahlungen')(response.data)),
  payments: (id: string) => wireRequest('get', `${INVOICES}/${id}/payments`, listOf(parsePayment, 'Zahlungen')),
  create: (input: InvoiceInput) => wireRequest('post', INVOICES, parseInvoice, input),
  update: (id: string, input: InvoiceInput) => wireRequest('put', `${INVOICES}/${id}`, parseInvoice, updateBody(input)),
  remove: async (id: string) => { await api.delete(`${INVOICES}/${id}`) },
  /** separate bestätigt, dass die Rechnung nicht die Leistung der Abschläge im Projekt betrifft. */
  finalize: (id: string, separate = false) => wireRequest('patch', `${INVOICES}/${id}/finalize`, parseInvoice, separate ? { separate_service: true } : {}),
  addPayment: (id: string, input: PaymentInput) => wireRequest('post', `${INVOICES}/${id}/payments`, parsePayment, input),
  reversePayment: (id: string, paymentId: string, reason: string, refund_date = '') => wireRequest('post', `${INVOICES}/${id}/payments/${paymentId}/reverse`, parsePayment, { reason, refund_date }),
  reverse: (id: string, reason: string) => wireRequest('post', `${INVOICES}/${id}/reversal`, parseInvoice, { reason }),
  createPartial: (id: string, percentage: number) => wireRequest('post', `${INVOICES}/${id}/partial`, parseInvoice, { percentage }),
  createFinal: (id: string) => wireRequest('post', `${INVOICES}/${id}/final`, parseInvoice, {}),
  createCreditNote: (id: string) => wireRequest('post', `${INVOICES}/${id}/credit-note`, parseInvoice, {}),
  /** Abschläge, die bei einem Entwurf noch abzuziehen wären. */
  advances: (id: string) => wireRequest('get', `${INVOICES}/${id}/advances`, listOf(parseAdvance, 'Abschläge')),
  related: (id: string) => wireRequest('get', `${INVOICES}/${id}/related`, listOf(parseInvoice, 'Verknüpfte Belege')),
  send: async (id: string) => { await api.post(`${INVOICES}/${id}/send`, {}) },
  markSent: async (id: string) => { await api.post(`${INVOICES}/${id}/mark-sent`, {}) },
  pdf: (id: string) => fetchFile(`${INVOICES}/${id}/pdf`),
  /** Was einem Entwurf bis zur E-Rechnung noch fehlt. */
  checkEInvoice: (id: string) => wireRequest('get', `${INVOICES}/${id}/e-invoice/check`, parseCheck),
  xml: (id: string) => fetchFile(`${INVOICES}/${id}/e-invoice`),
}

export const quotesApi = {
  list: (filter: { status?: string; q?: string; project_id?: string }, page: number, perPage: number): Promise<Page<Quote>> => fetchPage(QUOTES, { ...filter, page, per_page: perPage }, 'Angebote', parseQuote),
  get: (id: string) => wireRequest('get', `${QUOTES}/${id}`, parseQuote),
  items: (id: string) => wireRequest('get', `${QUOTES}/${id}/items`, listOf(parseItem, 'Positionen')),
  create: (input: QuoteInput) => wireRequest('post', QUOTES, parseQuote, input),
  update: (id: string, input: QuoteInput) => wireRequest('put', `${QUOTES}/${id}`, parseQuote, updateBody(input)),
  remove: async (id: string) => { await api.delete(`${QUOTES}/${id}`) },
  setStatus: (id: string, status: QuoteStatus) => wireRequest('patch', `${QUOTES}/${id}/status`, parseQuote, { status }),
  linkProject: (id: string, projectId: string) => wireRequest('patch', `${QUOTES}/${id}/project`, parseQuote, { project_id: projectId }),
  convert: (id: string, performance_date: string) => wireRequest('post', `${QUOTES}/${id}/convert-to-invoice`, parseInvoice, { performance_date }),
  pdf: (id: string) => fetchFile(`${QUOTES}/${id}/pdf`),
  /** Der Kundenlink zeigt immer auf die Adresse, unter der CrateDesk gerade läuft. */
  share: (id: string) => wireRequest('post', `${QUOTES}/${id}/share`, raw => {
    const link = shareLink(wireReader(raw, 'Kundenlink').text('token'))
    if (!link) throw new Error('Der Server hat keinen gültigen Kundenlink geliefert.')
    return link
  }, {}),
  revokeShare: async (id: string) => { await api.delete(`${QUOTES}/${id}/share`) },
  send: async (id: string) => { await api.post(`${QUOTES}/${id}/send`, {}) },
}

/** Leer, wenn kein gültiger Schlüssel vorliegt; der Dienst erneuert veraltete beim Teilen. */
export const shareLink = (token: string) => /^[A-Za-z0-9_-]{43}$/.test(token) ? `${window.location.origin}/portal/quote/${token}` : ''

function parsePublicQuote(raw: unknown): PublicQuote {
  if (!object(raw)) throw new Error('Angebot: Die Antwort des Servers ist unvollständig. Bitte neu laden.')
  const read = wireReader(raw.quote, 'Angebot'), company = wireReader(raw.company, 'Angebot')
  return {
    language: documentLanguage(read), quote_number: read.text('quote_number'), status: read.oneOf('status', QUOTE_STATUS_LABELS), customer_name: read.text('customer_name'), subject: read.text('subject'),
    intro_text: read.text('intro_text'), outro_text: read.text('outro_text'), quote_date: read.day('quote_date'), valid_until: read.day('valid_until'),
    kleinunternehmer: read.flag('kleinunternehmer'), payment_terms_days: read.number('payment_terms_days'), deposit: optionalNumber(read, 'deposit'), discount_pct: read.number('discount_pct'), ...cashTerms(read),
    total_net: read.number('total_net'), total_vat: read.number('total_vat'), total_gross: read.number('total_gross'),
    vat_groups: read.list('vat_groups', group => { const row = wireReader(group, 'Angebot'); return { rate: row.number('rate'), net: row.number('net'), vat: row.number('vat') } }),
    customer_response: read.text('customer_response'), responded_at: read.optional('responded_at', read.time), can_respond: read.flag('can_respond'),
    items: listOf(item => {
      const row = wireReader(item, 'Angebot')
      return { description: row.text('description'), quantity: row.quantity('quantity'), unit: row.text('unit'), unit_price: row.number('unit_price'), vat_rate: row.number('vat_rate'), discount_pct: row.number('discount_pct'), position: row.number('position'), total_net: row.number('total_net'), ...parseUsage(row) }
    }, 'Angebot')(raw.items),
    company: { name: company.text('name'), street: company.text('street'), zip: company.text('zip'), city: company.text('city'), phone: company.text('phone'), email: company.text('email') },
  }
}

const publicUrl = (token: string, action = '') => `${api.defaults.baseURL || ''}/api/v1/public/quotes/${encodeURIComponent(token)}${action}`
const publicData = (value: unknown) => parsePublicQuote(object(value) && 'data' in value ? value.data : value)

/** Öffentliche Kundenansicht: bewusst ohne Anmeldung und ohne Token des Benutzers. */
export const publicQuotesApi = {
  get: (token: string) => axios.get<unknown>(publicUrl(token)).then(response => publicData(response.data)),
  respond: (token: string, response: 'accepted' | 'declined', message: string) => axios.post<unknown>(publicUrl(token, '/respond'), { response, message }).then(result => publicData(result.data)),
  pdf: (token: string) => axios.get<Blob>(publicUrl(token, '/pdf'), { responseType: 'blob' }),
}

export const dunningApi = {
  overdue: () => wireRequest('get', `${DUNNING}/overdue`, listOf(parseOverdue, 'Überfällige Rechnungen')),
  pending: () => wireRequest('get', `${DUNNING}/pending`, listOf(parseDunning, 'Vorgemerkte Mahnungen')),
  entries: (invoiceId: string) => wireRequest('get', `${DUNNING}/entries/${invoiceId}`, listOf(parseDunning, 'Mahnungen')),
  create: (invoiceId: string, notes: string, delivery: DunningDelivery) => wireRequest('post', `${DUNNING}/send-reminder`, parseDunning, { invoice_id: invoiceId, notes, delivery }),
  send: (entryId: string, delivery: DunningDelivery) => wireRequest('post', `${DUNNING}/entries/${entryId}/send`, parseDunning, { delivery }),
  cancel: (entryId: string) => wireRequest('post', `${DUNNING}/entries/${entryId}/cancel`, parseDunning, {}),
  pdf: (entryId: string) => fetchFile(`${DUNNING}/entries/${entryId}/pdf`),
  run: () => wireRequest('post', `${DUNNING}/check`, listOf(parseDunning, 'Mahnlauf'), {}),
  config: () => wireRequest('get', `${DUNNING}/config`, parseConfig),
  saveConfig: (config: DunningConfig) => wireRequest('put', `${DUNNING}/config`, parseConfig, config),
}

export const bankingApi = {
  transactions: (matched: boolean) => wireRequest('get', `${BANKING}/transactions?matched=${matched}`, listOf(parseTransaction, 'Kontobewegungen')),
  /** Der Server erkennt das Format am Inhalt. force übernimmt auch Buchungen, die es nach Tag und Betrag schon gibt. */
  import: async ({ file, force }: { file: File; force: boolean }): Promise<BankImport> => {
    const { data } = await api.post<unknown>(`${BANKING}/import${force ? '?force=true' : ''}`, await file.arrayBuffer(), { headers: { 'Content-Type': 'application/octet-stream' } })
    const read = wireReader(data, 'Bankimport')
    return {
      imported: read.number('imported'), duplicates: read.number('duplicates'),
      skipped: read.list('skipped', line => { const row = wireReader(line, 'Bankimport'); return { line: row.number('line'), reason: row.text('reason') } }),
      suspected: read.list('suspected', parseTransaction),
    }
  },
  autoMatch: () => wireRequest('post', `${BANKING}/auto-match`, raw => wireReader(raw, 'Zuordnung').number('matched'), {}),
  /** acceptDiscount erkennt Skonto auch nach Ablauf der Frist an. */
  confirm: (transactionId: string, invoiceId: string, acceptDiscount = false): Promise<MatchResult> => wireRequest('post', `${BANKING}/confirm-match`, raw => {
    const read = wireReader(raw, 'Zuordnung')
    return { payment_amount: read.number('payment_amount'), excess: read.number('excess'), discount: optionalNumber(read, 'discount'), invoice_status: read.oneOf('invoice_status', INVOICE_STATUS_LABELS) }
  }, { transaction_id: transactionId, invoice_id: invoiceId, ...(acceptDiscount ? { accept_discount: true } : {}) }),
}

/** Kurzform für Suche, Startseite und Seitenleiste: die neuesten Rechnungen, Beträge in Euro. */
export const invoiceApi = {
  list: async (page = 1, limit = 50) => {
    const perPage = Math.min(limit, 100)
    const result = await invoicesApi.list({}, page, perPage)
    for (let next = page + 1; perPage < limit && result.items.length < Math.min(limit, result.total); next++) {
      const more = await invoicesApi.list({}, next, perPage)
      if (more.items.length === 0) break
      result.items.push(...more.items)
    }
    const data = result.items.map(invoice => ({ ...invoice, status: shownStatus(invoice), number: invoice.invoice_number, client_name: invoice.customer_name, issue_date: invoice.invoice_date, total: invoice.total_gross / 100 }))
    return { data, items: data, total: result.total, page, limit }
  },
}
