import type { AdoptInput, IncomingAllowance, IncomingDocument, IncomingInvoice, IncomingInvoiceDetail, IncomingParty } from '../types/incomingInvoice'
import { api } from './api'
import { object } from './equipmentWire'
import { fetchFile, fetchPage, formatMoney } from './finance'
import { wireReader, wireRequest } from './moduleWire'

const INCOMING = '/api/v1/expenses/e-invoices'
const WHAT = 'E-Rechnung'

type Reader = ReturnType<typeof wireReader>
const incomplete = () => new Error(`${WHAT}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
const texts = (read: Reader, key: string) => read.list(key, entry => { if (typeof entry !== 'string') throw incomplete(); return entry })
const rows = <T>(read: Reader, key: string, parse: (row: Reader) => T) => read.list(key, entry => parse(wireReader(entry, WHAT)))

function parseIncoming(raw: unknown): IncomingInvoice {
  const read = wireReader(raw, WHAT)
  return {
    id: read.id('id'), file_name: read.text('file_name'), file_size: read.number('file_size'), number: read.text('number'), seller: read.text('seller'), issue_date: read.day('issue_date'), due_date: read.day('due_date'),
    gross: read.number('gross'), currency: read.text('currency'), type_code: read.text('type_code'), expense_ids: texts(read, 'expense_ids'), created_at: read.time('created_at'),
  }
}

const parseParty = (raw: unknown): IncomingParty => {
  const read = wireReader(raw, WHAT)
  return {
    name: read.text('name'), legal_info: read.text('legal_info'), street: read.text('street'), extra: read.text('extra'), zip: read.text('zip'), city: read.text('city'), country: read.text('country'),
    vat_id: read.text('vat_id'), tax_number: read.text('tax_number'), contact_name: read.text('contact_name'), contact_phone: read.text('contact_phone'), contact_email: read.text('contact_email'),
  }
}
const parseAllowance = (row: Reader): IncomingAllowance => ({ charge: row.flag('charge'), amount: row.number('amount'), reason: row.text('reason') })

function parseDocument(raw: unknown): IncomingDocument {
  if (!object(raw)) throw incomplete()
  const read = wireReader(raw, WHAT), payment = wireReader(raw.payment, WHAT), totals = wireReader(raw.totals, WHAT)
  return {
    syntax: read.text('syntax'), guideline: read.text('guideline'), delivery_date: read.text('delivery_date'), buyer_reference: read.text('buyer_reference'), order_reference: read.text('order_reference'),
    notes: texts(read, 'notes'), terms: read.text('terms'), seller: parseParty(raw.seller), buyer: parseParty(raw.buyer),
    preceding: rows(read, 'preceding', row => ({ number: row.text('number'), date: row.text('date') })),
    payment: { iban: payment.text('iban'), account_name: payment.text('account_name'), bic: payment.text('bic'), reference: payment.text('reference') },
    lines: rows(read, 'lines', row => ({
      id: row.text('id'), name: row.text('name'), description: row.text('description'), quantity: row.text('quantity'), unit_code: row.text('unit_code'), unit_price: row.text('unit_price'),
      rate: row.number('rate'), net: row.number('net'), allowances: rows(row, 'allowances', parseAllowance),
    })),
    allowances: rows(read, 'allowances', parseAllowance),
    taxes: rows(read, 'taxes', row => ({ category: row.text('category'), rate: row.number('rate'), basis: row.number('basis'), amount: row.number('amount'), reason: row.text('reason') })),
    totals: { net: totals.number('net'), vat: totals.number('vat'), gross: totals.number('gross'), prepaid: totals.number('prepaid'), payable: totals.number('payable') },
    attachments: texts(read, 'attachments'),
  }
}

function parseDetail(raw: unknown): IncomingInvoiceDetail {
  const read = wireReader(raw, WHAT)
  return {
    ...parseIncoming(raw), document: parseDocument(object(raw) ? raw.document : null), warnings: texts(read, 'warnings'),
    blocked: read.optional('blocked', read.text) ?? '', duplicates: read.optional('duplicates', read.number) ?? 0,
  }
}

export const incomingInvoicesApi = {
  list: (page: number, perPage: number) => fetchPage(INCOMING, { page, per_page: perPage }, 'E-Rechnungen', parseIncoming),
  get: (id: string) => wireRequest('get', `${INCOMING}/${id}`, parseDetail),
  upload: async (file: File) => {
    const body = new FormData()
    body.append('file', file)
    return parseDetail((await api.post<unknown>(INCOMING, body, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 60_000 })).data)
  },
  adopt: (id: string, input: AdoptInput) => wireRequest('post', `${INCOMING}/${id}/adopt`, parseDetail, input),
  file: (id: string) => fetchFile(`${INCOMING}/${id}/file`),
  remove: async (id: string) => { await api.delete(`${INCOMING}/${id}`) },
}

const TYPE_LABELS: Record<string, string> = { '326': 'Teilrechnung', '380': 'Rechnung', '381': 'Gutschrift', '384': 'Rechnungskorrektur', '386': 'Vorauszahlungsrechnung', '389': 'Gutschrift des Leistungsempfängers' }
export const incomingType = (code: string) => TYPE_LABELS[code] ?? `Belegart ${code}`

/** Fremde Währungen erscheinen mit ihrem Kürzel; ungültige Kürzel dürfen die Anzeige nicht stören. */
export const incomingMoney = (cents: number, currency: string) => currency === 'EUR' ? formatMoney(cents) : `${(cents / 100).toLocaleString('de-DE', { minimumFractionDigits: 2 })} ${currency}`

/** Zeigt einen Dezimaltext mit Komma und ohne überflüssige Nullen, ohne ihn zu runden. */
export const decimalText = (value: string) => (/^-?\d+\.\d+$/.test(value) ? value.replace(/0+$/, '').replace(/\.$/, '') : value).replace('.', ',')
