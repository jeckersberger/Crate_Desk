import type { Page } from '@playwright/test'
import { mockApi, signIn, tenantId, type Reply, type Role } from './platform.fixture'
import { rentalReply } from './rental-prices.fixture'
import { depositReply } from './deposits.fixture'

// Antworten wie services/invoice, services/expense und services/reporting sie liefern:
// Cent, Hundertstel Prozent, leere Zeiger fehlen bei Rechnungen, total=0 fehlt.
export type Row = Record<string, unknown>
export interface Write { method: string; path: string; body: Row; raw: string }

export const id = (digit: string) => `${digit.repeat(8)}-${digit.repeat(4)}-4${digit.repeat(3)}-8${digit.repeat(3)}-${digit.repeat(12)}`
export const ids = { invoice: id('a'), quote: id('b'), customer: id('c'), project: id('d'), device: id('e'), entry: id('f'), transaction: id('1'), expense: id('2'), category: id('3'), receipt: id('4'), created: id('5'), reversal: id('6'), incoming: '12345678-1234-4123-8123-123456789012' }
export const token = 'A'.repeat(43)
const now = '2026-03-10T09:00:00.123456Z'
export const day = (offset = 0) => { const date = new Date(); date.setDate(date.getDate() + offset); return date.toLocaleDateString('sv-SE') }

export const invoice = (values: Row = {}): Row => ({
  id: ids.invoice, tenant_id: tenantId, invoice_number: 'RE-2026-00001', invoice_type: 'invoice', status: 'sent', customer_name: 'Muster GmbH', customer_email: 'kunde@example.invalid', customer_address: 'Beispielweg 1\n12345 Musterstadt',
  invoice_date: day(-40), due_date: day(-10), performance_date: day(-41), vat_rate: 1900, kleinunternehmer: false, total_net: 10_000, total_vat: 1_900, total_gross: 11_900, amount_paid: 0, notes: '', hash: 'x', previous_hash: '',
  is_reverse_charge: false, discount_pct: 0, created_at: now, updated_at: now, finalized_at: now, ...values,
})
export const item = (values: Row = {}): Row => ({ id: id('7'), invoice_id: ids.invoice, description: 'Tonanlage', quantity: 2, unit: 'Tage', unit_price: 5_000, vat_rate: 1900, discount_pct: 0, position: 1, ...values })
export const quote = (values: Row = {}): Row => ({
  id: ids.quote, tenant_id: tenantId, quote_number: 'AN-2026-00001', status: 'sent', customer_name: 'Muster GmbH', customer_email: 'kunde@example.invalid', customer_address: '', subject: 'Stadtfest', intro_text: 'Gerne', outro_text: 'Danke',
  quote_date: day(-1), valid_until: day(20), vat_rate: 1900, kleinunternehmer: false, payment_terms_days: 14, discount_pct: 0, total_net: 10_000, total_vat: 1_900, total_gross: 11_900, notes: 'Nur intern', created_at: now, updated_at: now, ...values,
})
export const expense = (values: Row = {}): Row => ({
  id: ids.expense, project_id: null, category_id: null, expense_type: 'invoice', description: 'Mikrofonkabel', amount: 11_900, vat_rate: 1900, vat_amount: 1_900, net_amount: 10_000, tip_amount: 0, currency: 'EUR', expense_date: day(-2), due_date: '',
  payment_method: 'bank_transfer', receipt_number: '', vendor: 'Kabelhandel', vendor_vat_id: '', vendor_iban: '', booking_account: '', entertainment_location: '', entertainment_reason: '', entertainment_guests: '', status: 'pending', rejection_reason: '',
  paid_date: '', approved_by: null, approved_at: null, cancellation_reason: '', cancelled_at: null, notes: '', receipt_count: 0, review_fields: [], created_by: id('9'), created_at: now, updated_at: now, ...values,
})
/** Antwort der Belegerkennung: Der Betrag ist unsicher, alles andere eindeutig. */
export const reading = (values: Row = {}): Row => ({
  expense_type: 'invoice', vendor: 'Kabelhandel', vendor_vat_id: '', vendor_iban: '', receipt_number: 'R-4711', expense_date: day(-3), due_date: '', paid_date: '', payment_method: 'bank_transfer', amount: 11_900, vat_rate: 1900,
  vat_lines: [{ rate: 1900, gross: 11_900, vat: 1_900 }], unsure: ['amount'], hints: [], scanned: true, category_id: ids.category, booking_account: '3400', known_vendor: true, duplicate_id: null, e_invoice: false, ...values,
})
export const snapshot = (values: Row = {}): Row => ({
  id: id('8'), snapshot_date: day(), active_projects: 3, equipment_out_count: 4, total_equipment: 10, open_invoices_amount: 11_900, overdue_invoices_amount: 11_900, monthly_revenue: 10_000, customer_count: 7, utilization_pct: 40,
  equipment_status: { available: 6, checked_out: 4 }, project_status: { active: 3 }, created_at: now, updated_at: now, ...values,
})
const customer = { id: ids.customer, company_name: 'Muster GmbH', email: 'kunde@example.invalid', phone: '', billing_address_street: 'Beispielweg 1', billing_address_zip: '12345', billing_address_city: 'Musterstadt', billing_address_country: 'Deutschland', vat_id: 'DE123456789', tax_number: '', leitweg_id: '', electronic_address: '', electronic_address_scheme: '', discount_bp: 0 }
const party = (values: Row = {}): Row => ({ id: '', name: '', legal_id: '', legal_info: '', street: '', extra: '', zip: '', city: '', country: 'DE', vat_id: '', tax_number: '', contact_name: '', contact_phone: '', contact_email: '', electronic_address: '', electronic_address_scheme: '', ...values })
/** Empfangene E-Rechnung mit zwei Steuersätzen; die Texte enthalten absichtlich HTML und einen Link. */
export const incoming = (values: Row = {}): Row => ({
  id: ids.incoming, file_name: 'rechnung.xml', file_size: 4096, mime_type: 'application/xml', number: 'L-77', seller: 'Kabelhandel <b>Nord</b>', issue_date: day(-3), due_date: day(11), gross: 13_084, currency: 'EUR', type_code: '380', expense_ids: [], created_at: now,
  document: {
    syntax: 'CII', guideline: 'urn:cen.eu:en16931:2017#compliant#urn:xeinkauf.de:kosit:xrechnung_3.0', number: 'L-77', type_code: '380', issue_date: day(-3), due_date: day(11), delivery_date: '', currency: 'EUR', buyer_reference: 'Lager', order_reference: '',
    notes: ['<img src=x onerror="window.angriff = true"> javascript:alert(1)'], terms: '', seller: party({ name: 'Kabelhandel <b>Nord</b>', street: 'Hafen 1', zip: '20457', city: 'Hamburg', vat_id: 'DE987654321' }), buyer: party({ name: 'Musterfirma' }), preceding: null,
    payment: { code: '58', reference: '', iban: 'DE02120300000000202051', account_name: '', bic: '' },
    lines: [{ id: '1', name: 'Mikrofonkabel', description: 'schwarz', quantity: '2.5000', unit_code: 'MTR', unit_price: '40.000', category: 'S', rate: 1900, allowances: null, net: 10_000 }, { id: '2', name: 'Fachbuch', description: '', quantity: '1', unit_code: 'H87', unit_price: '11.069', category: 'S', rate: 700, allowances: null, net: 1_107 }],
    allowances: null, taxes: [{ category: 'S', rate: 1900, basis: 10_000, amount: 1_900, reason: '', reason_code: '' }, { category: 'S', rate: 700, basis: 1_107, amount: 77, reason: '', reason_code: '' }],
    totals: { lines: 11_107, charges: 0, allowances: 0, net: 11_107, vat: 1_977, gross: 13_084, prepaid: 0, rounding: 0, payable: 13_084 }, attachments: null,
  }, ...values,
})
export const datevSettings = (values: Row = {}): Row => ({ configured: true, consultant_number: 29098, client_number: 55003, fiscal_year_start_month: 1, account_length: 4, chart_of_accounts: 'skr03', collective_account: 10_000, next_account: 10_002, ...values })
const defaultDunning = { reminder_days: 7, dunning1_days: 14, dunning2_days: 28, reminder_fee: 0, dunning1_fee: 500, dunning2_fee: 1000, auto_send: false }
const entry = (values: Row = {}): Row => ({ id: ids.entry, invoice_id: ids.invoice, level: 'reminder', fee_cents: 0, status: 'pending', notes: '', created_at: now, invoice_number: 'RE-2026-00001', customer_name: 'Muster GmbH', customer_email: 'kunde@example.invalid', remaining: 11_900, ...values })
const transaction = (values: Row = {}): Row => ({ id: ids.transaction, booking_date: day(-1), value_date: day(-1), amount: 11_900, currency: 'EUR', reference: 'RE-2026-00001', counterparty_name: 'Muster GmbH', counterparty_iban: '', match_confidence: 'none', import_source: 'csv', ...values })

export const recurring = (values: Row = {}): Row => ({ id: id('8'), name: 'Lagermiete', category_id: ids.category, amount: 119_000, vat_rate: 1900, vendor: 'Vermieter GmbH', payment_method: 'bank_transfer', frequency: 'monthly', next_date: '2099-01-31', is_active: true, created_at: now, ...values })

export interface State { invoices: Row[]; items: Row[]; payments: Row[]; quotes: Row[]; expenses: Row[]; receipts: Row[]; entries: Row[]; transactions: Row[]; categories: Row[]; kpis: Row | null; datev: Row; debtors: Row[]; incoming: Row[]; missing: string[]; recurring: Row[]; budgets: Row[]; deposits: Row[]; /** Kundenrabatt in Hundertstel Prozent. */ discount: number; /** Sprache der Belege des Kunden. */ language: string }

const isAdvance = (row: Row) => ['partial', 'advance'].includes(String(row.invoice_type)) && !['draft', 'cancelled'].includes(String(row.status))
const deduction = (row: Row): Row => ({ invoice_id: row.id, invoice_type: row.invoice_type, number: row.invoice_number, date: row.invoice_date, groups: [{ rate: 1900, net: row.total_net, vat: row.total_vat }] })
const deducts = (final: Row, row: Row) => (final.deductions as Row[] | undefined)?.some(entry => entry.invoice_id === row.id) ?? false

const noId = '00000000-0000-0000-0000-000000000000'
/** Wie der Dienst: Die Null-Kennung löst eine Zuordnung und fehlt danach in der Antwort. */
const assign = (row: Row, body: Row) => { Object.assign(row, body); for (const key of ['customer_id', 'project_id']) if (!row[key] || row[key] === noId) delete row[key] }

/** Kleiner Nachbau der Dienste: Schreibende Aufrufe ändern den Stand, damit Neuladen ihn zeigt. */
export async function finance(page: Page, path: string, initial: Partial<State> = {}, role: Role = 'admin', override?: (method: string, path: string) => Reply | undefined) {
  const state: State = { invoices: [], items: [item()], payments: [], quotes: [], expenses: [], receipts: [], entries: [], transactions: [], categories: [{ id: ids.category, name: 'Material', code: '3400', description: '', is_active: true }], kpis: snapshot(), datev: datevSettings(), debtors: [], incoming: [], missing: [], recurring: [], budgets: [], deposits: [], discount: 0, language: '', ...initial }
  const dunningConfig = { ...defaultDunning }
  const writes: Write[] = [], reads: string[] = [], prices: Row[] = []
  await signIn(page, role)
  await mockApi(page, async (request, url, route) => {
    const method = request.method(), at = url.pathname.replace('/api/v1', ''), raw = request.postData() ?? ''
    let body: Row = {}
    try { body = JSON.parse(raw) as Row } catch { /* Datei */ }
    const forced = override?.(method, at)
    if (forced) return forced
    const list = (rows: Row[]) => ({ data: rows, meta: { page: Number(url.searchParams.get('page')), per_page: Number(url.searchParams.get('per_page')), ...(rows.length ? { total: rows.length } : {}) } as Reply['meta'] })
    const mine = /^\/(invoices|quotes|dunning|banking|expenses|expense-categories|reporting)/.test(at)
    if (mine && method === 'GET') reads.push(at + url.search)
    if (mine && method !== 'GET' && at !== '/expenses/read-receipt') writes.push({ method, path: at, body, raw })
    if (at === '/config/modules.enabled') return { data: ['finance', 'projects', 'warehouse'] }
    if (at === '/config/finance.payment_terms') return { data: { key: 'finance.payment_terms', value: { terms: [], days: 21 } } }
    if (at === '/config/finance.kleinunternehmer') return { data: { key: 'finance.kleinunternehmer', value: { enabled: false } } }
    if (at === '/customers') return { data: [{ ...customer, discount_bp: state.discount, document_language: state.language }] }
    if (at === `/customers/${ids.customer}`) return { data: { ...customer, discount_bp: state.discount, document_language: state.language } }
    if (at === '/price-rules/calculate') prices.push(body)
    const rental = rentalReply(at, url, body, state.discount)
    if (rental) return { data: rental }
    if (at === '/projects') return list([])
    if (at === `/projects/${ids.project}`) return { data: { id: ids.project, tenant_id: tenantId, name: 'Stadtfest', status: 'confirmed', budget: 100_000, customer_id: ids.customer, start_date: '2026-05-01', end_date: '2026-05-03' } }
    if (at === '/reservations') return { data: [{ id: id('7'), project_id: ids.project, equipment_id: ids.device, quantity: 2, start_date: '2026-05-01', end_date: '2026-05-03', status: 'confirmed', rental_revision: 1, rental_requirement_id: ids.device, reconciliation_required: false }] }
    if (at === `/equipment/${ids.device}`) return { data: { id: ids.device, tenant_id: tenantId, name: 'Lautsprecher', status: 'available', condition: 'good', rental_price_day: 4_550, created_at: now, updated_at: now } }
    if (at.endsWith('/pdf')) { await route.fulfill({ status: 200, body: '%PDF-1.4', headers: { 'content-type': 'application/pdf', 'content-disposition': 'attachment; filename="Beleg.pdf"' } }); return 'handled' }

    if (at === '/invoices/datev/settings') { if (method === 'PUT') Object.assign(state.datev, { configured: true, ...body }); return { data: state.datev } }
    if (at === '/invoices/datev/debtors') return { data: state.debtors }
    if (at.startsWith('/invoices/datev/debtors/')) {
      const row = state.debtors.find(debtor => at.endsWith(String(debtor.customer_id)))!
      if (state.debtors.some(debtor => debtor !== row && debtor.account_number === body.account_number)) return { status: 409, error: { code: 'CONFLICT', message: 'Das Konto 10001 gehört bereits zu „Muster GmbH“.' } }
      return { data: Object.assign(row, body) }
    }
    if (at === '/invoices/datev-export') { await route.fulfill({ status: 200, body: '"EXTF"', headers: { 'content-type': 'text/csv', 'content-disposition': 'attachment; filename="EXTF_Buchungsstapel.csv"', 'x-datev-review': '2' } }); return 'handled' }

    if (at.endsWith('/e-invoice')) { await route.fulfill({ status: 200, body: '<Rechnung/>', headers: { 'content-type': 'application/xml', 'content-disposition': 'attachment; filename="RE-2026-00007.xml"' } }); return 'handled' }

    if (at.endsWith('/receipt') && at.startsWith('/invoices/deposits/')) { await route.fulfill({ status: 200, body: '%PDF-1.4', headers: { 'content-type': 'application/pdf', 'content-disposition': 'attachment; filename="KQ-2026-00001.pdf"' } }); return 'handled' }
    const security = depositReply(state.deposits, state.invoices, method, at, url, body)
    if (security) return security
    if (at === '/invoices/stats') return { data: { from: '', to: '', invoiced_net: 10_000, invoiced_vat: 1_900, invoiced_gross: 11_900, received: 5_000, open_amount: 6_900, open_count: 1, overdue_amount: 6_900, overdue_count: 1, months: [{ month: day().slice(0, 7), net: 10_000, vat: 1_900, gross: 11_900, received: 5_000 }] } }
    if (at === '/invoices/payments') return { data: state.payments.filter(row => String(row.payment_date) >= url.searchParams.get('from')! && String(row.payment_date) <= url.searchParams.get('to')!) }
    if (at === '/invoices') {
      if (method === 'GET') return list(state.invoices)
      state.invoices.unshift(invoice({ ...body, id: ids.created, invoice_number: '', status: 'draft', finalized_at: undefined }))
      return { data: state.invoices[0], status: 201 }
    }
    const one = /^\/invoices\/([0-9a-f-]{36})(?:\/(.+))?$/.exec(at)
    if (one) {
      const row = state.invoices.find(entry => entry.id === one[1])
      if (!row) return { status: 404, error: { code: 'NOT_FOUND', message: 'Rechnung nicht gefunden' } }
      if (!one[2]) {
        if (method === 'DELETE') { state.invoices = state.invoices.filter(entry => entry !== row); await route.fulfill({ status: 204 }); return 'handled' }
        if (method === 'PUT') assign(row, body)
        return { data: row }
      }
      if (one[2] === 'items') return { data: state.items }
      if (one[2] === 'payments') {
        if (method === 'GET') return { data: state.payments }
        const payment = { ...body, id: id('9'), invoice_id: row.id, reversed: false, created_at: now }
        state.payments.push(payment)
        row.amount_paid = Number(row.amount_paid) + Number(body.amount); row.amount_discounted = Number(row.amount_discounted ?? 0) + Number(body.discount ?? 0); row.status = Number(row.amount_paid) + Number(row.amount_discounted) === row.total_gross ? 'paid' : 'partial_paid'
        return { data: payment, status: 201 }
      }
      if (/^payments\/.+\/reverse$/.test(one[2])) {
        const source = state.payments.find(entry => one[2].includes(String(entry.id)))!
        source.reversed = true
        state.payments.push({ ...source, id: id('8'), amount: -Number(source.amount), payment_date: body.refund_date || source.payment_date, reference: body.reason, reversed: false, reverses_payment_id: source.id })
        row.amount_paid = Number(row.amount_paid) - Number(source.amount)
        if (row.status !== 'cancelled') row.status = 'finalized'
        return { data: state.payments.at(-1), status: 201 }
      }
      if (one[2] === 'related') return { data: state.invoices.filter(entry => entry !== row && (entry.original_invoice_id === row.id || entry.id === row.original_invoice_id || deducts(row, entry) || deducts(entry, row))) }
      if (one[2] === 'advances') return { data: row.status === 'draft' && row.invoice_type === 'invoice' ? state.invoices.filter(entry => isAdvance(entry) && !state.invoices.some(final => deducts(final, entry))).map(entry => ({ ...deduction(entry), open: Number(entry.total_gross) - Number(entry.amount_paid), credited: entry.amount_credited ?? 0, own: entry.invoice_type === 'advance' || entry.original_invoice_id === row.id })) : [] }
      if (one[2] === 'final' || one[2] === 'credit-note') {
        const final = one[2] === 'final', left = (key: string) => final ? state.invoices.filter(isAdvance).reduce((sum, entry) => sum - Number(entry[key]), Number(row[key])) : Number(row[key])
        state.invoices.push(invoice({ ...row, id: ids.created, invoice_number: '', invoice_type: final ? 'final' : 'credit_note', status: 'draft', amount_paid: 0, finalized_at: undefined, original_invoice_id: row.id, due_date: day(14), invoice_date: day(),
          total_net: left('total_net'), total_vat: left('total_vat'), total_gross: left('total_gross'), ...(final ? { deductions: state.invoices.filter(isAdvance).map(deduction) } : {}) }))
        return { data: state.invoices.at(-1), status: 201 }
      }
      if (one[2] === 'e-invoice/check') return { data: { format: row.e_invoice_format ?? '', missing: state.missing } }
      if (one[2] === 'finalize' && state.missing.length) return { status: 400, error: { code: 'BAD_REQUEST', message: `Für die E-Rechnung fehlen Angaben: ${state.missing.join('; ')}.` } }
      if (one[2] === 'finalize') { Object.assign(row, { status: 'finalized', invoice_number: 'RE-2026-00007', finalized_at: now }); return { data: row } }
      if (one[2] === 'reversal') {
        Object.assign(row, { status: 'cancelled', reversal_invoice_id: ids.reversal })
        state.invoices.push(invoice({ id: ids.reversal, invoice_number: 'ST-2026-00001', invoice_type: 'reversal', status: 'finalized', total_net: -10_000, total_vat: -1_900, total_gross: -11_900, original_invoice_id: row.id, cancellation_reason: body.reason }))
        return { data: state.invoices.at(-1), status: 201 }
      }
      if (one[2] === 'send' || one[2] === 'mark-sent') { Object.assign(row, { status: 'sent', sent_at: now }); return { data: row } }
    }

    if (at === '/quotes') {
      if (method === 'GET') return list(state.quotes)
      state.quotes.unshift(quote({ ...body, id: ids.created, status: 'draft' }))
      return { data: state.quotes[0], status: 201 }
    }
    const offer = /^\/quotes\/([0-9a-f-]{36})(?:\/(.+))?$/.exec(at)
    if (offer) {
      const row = state.quotes.find(entry => entry.id === offer[1])
      if (!row) return { status: 404, error: { code: 'NOT_FOUND', message: 'Angebot nicht gefunden' } }
      if (offer[2] === 'items') return { data: state.items }
      if (offer[2] === 'status') row.status = body.status
      if (offer[2] === 'project') row.project_id = body.project_id
      if (offer[2] === 'share' && method === 'DELETE') { delete row.public_token; await route.fulfill({ status: 204 }); return 'handled' }
      if (offer[2] === 'share') { Object.assign(row, { public_token: token, status: 'sent' }); return { data: { token, path: `/portal/quote/${token}`, valid_until: row.valid_until, status: 'sent' } } }
      if (offer[2] === 'convert-to-invoice') { row.converted_invoice_id = ids.created; state.invoices.push(invoice({ id: ids.created, invoice_number: '', status: 'draft', quote_id: row.id })); return { data: state.invoices.at(-1), status: 201 } }
      if (!offer[2] && method === 'PUT') assign(row, body)
      return { data: row }
    }

    if (at === '/dunning/overdue') return { data: state.invoices.filter(row => row.status === 'sent').map(row => ({ invoice: row, days_overdue: 10, suggested_level: state.entries.length ? '' : 'reminder', suggested_fee: 0, has_pending: state.entries.some(e => e.status === 'pending') })) }
    if (at === '/dunning/pending') return { data: state.entries.filter(row => row.status === 'pending') }
    if (at === '/dunning/config') { if (method === 'PUT') Object.assign(dunningConfig, body); return { data: dunningConfig } }
    if (at === '/dunning/check') { state.entries.push(entry()); return { data: state.entries } }
    if (at === '/dunning/send-reminder') { state.entries.push(entry({ status: 'sent', sent_at: now, delivery: body.delivery, sent_to: 'kunde@example.invalid' })); return { data: state.entries.at(-1), status: 201 } }
    const reminder = /^\/dunning\/entries\/([0-9a-f-]{36})(?:\/(.+))?$/.exec(at)
    if (reminder) {
      if (!reminder[2]) return { data: state.entries }
      const row = state.entries.find(e => e.id === reminder[1])!
      Object.assign(row, reminder[2] === 'cancel' ? { status: 'cancelled' } : { status: 'sent', sent_at: now, delivery: body.delivery, sent_to: 'kunde@example.invalid' })
      return { data: row }
    }

    if (at === '/banking/transactions') return { data: state.transactions.filter(row => (row.match_confidence === 'confirmed') === (url.searchParams.get('matched') === 'true')) }
    if (at === '/banking/import') { if (!request.url().includes('force=true')) state.transactions.push(transaction()); return { data: { imported: 1, duplicates: 2, skipped: [{ line: 4, reason: 'Betrag fehlt' }, { line: 0, reason: 'Vorgemerkt' }], suspected: request.url().includes('force=true') ? [] : [{ ...transaction(), id: '55555555-5555-4555-8555-555555555555', counterparty_name: 'Doppelt?' }], transactions: state.transactions }, status: 201 } }
    if (at === '/banking/auto-match') { state.transactions.forEach(row => Object.assign(row, { matched_invoice_id: ids.invoice, match_confidence: 'high', matched_invoice_number: 'RE-2026-00001', matched_customer_name: 'Muster GmbH' })); return { data: { matched: state.transactions.length } } }
    if (at === '/banking/confirm-match') { state.transactions[0].match_confidence = 'confirmed'; return { data: { status: 'confirmed', payment_amount: 11_900, excess: 100, invoice_status: 'paid' } } }

    if (at === '/expense-categories/defaults') { state.categories.push({ id: id('9'), name: 'Miete', code: '4210', description: '', is_active: true }); return { data: state.categories } }
    if (at === '/expense-categories') { if (method === 'POST') state.categories.push({ ...body, id: id('9') }); return { data: method === 'POST' ? state.categories.at(-1) : state.categories } }
    if (at === '/expenses/read-receipt') return { status: 503, error: { code: 'READER_MISSING', message: 'Auf diesem Server fehlt die Texterkennung. Bitte die Angaben von Hand eintragen.' } }
    if (at === '/expenses/summary') return { data: { from: '', to: '', gross: 11_900, net: 10_000, vat: 1_900, count: 1, months: [{ month: day().slice(0, 7), gross: 11_900, net: 10_000, vat: 1_900, count: 1 }], categories: [{ category_id: null, name: '', gross: 11_900, net: 10_000, vat: 1_900, count: 1 }] } }
    if (at === '/expenses/tax-year') { const year = url.searchParams.get('year') ?? ''; return { data: { year: Number(year), paid: state.expenses.filter(row => row.status === 'approved' && String(row.paid_date).startsWith(year)), open: state.expenses.filter(row => row.status === 'pending' || row.status === 'approved' && !row.paid_date) } } }
    if (at === '/expenses') {
      if (method === 'GET') return list(state.expenses)
      state.expenses.unshift(expense({ ...body, project_id: body.project_id || null, category_id: body.category_id || null }))
      return { data: state.expenses[0], status: 201 }
    }
    if (at === '/expenses/e-invoices') {
      if (method === 'GET') return list(state.incoming.map(row => ({ ...row, document: undefined })))
      if (!raw.includes('CrossIndustryInvoice')) return { status: 422, error: { code: 'UNREADABLE_INVOICE', message: 'Die Datei kann nicht als E-Rechnung gelesen werden: Die PDF-Datei enthält keine E-Rechnung.' } }
      state.incoming.push(incoming())
      return { data: state.incoming[0], status: 201 }
    }
    if (at === '/expenses/recurring') {
      if (method === 'GET') return list(state.recurring)
      state.recurring.push(recurring({ ...body, category_id: body.category_id || null }))
      return { data: state.recurring.at(-1), status: 201 }
    }
    if (at === '/expenses/budgets') {
      if (method === 'GET') return list(state.budgets)
      state.budgets.push({ id: id('9'), spent_amount: 45_000, ...body })
      return { data: state.budgets.at(-1), status: 201 }
    }
    const plan = /^\/expenses\/(recurring|budgets)\/([0-9a-f-]{36})$/.exec(at)
    if (plan) {
      const rows = plan[1] === 'budgets' ? state.budgets : state.recurring, row = rows.find(entry => entry.id === plan[2])
      if (!row) return { status: 404, error: { code: 'NOT_FOUND', message: 'Nicht gefunden' } }
      if (method === 'DELETE') { rows.splice(rows.indexOf(row), 1); await route.fulfill({ status: 204 }); return 'handled' }
      return { data: Object.assign(row, body) }
    }
    const received = /^\/expenses\/e-invoices\/([0-9a-f-]{36})(?:\/(.+))?$/.exec(at)
    if (received) {
      const row = state.incoming.find(entry => entry.id === received[1])
      if (!row) return { status: 404, error: { code: 'NOT_FOUND', message: 'E-Rechnung nicht gefunden' } }
      if (received[2] === 'file') { await route.fulfill({ body: '<x/>', headers: { 'content-type': 'application/xml', 'content-disposition': 'attachment; filename="rechnung.xml"' } }); return 'handled' }
      if (received[2] === 'adopt') { row.expense_ids = [ids.expense, ids.created]; state.expenses.push(expense(), expense({ id: ids.created })); return { data: row, status: 201 } }
      if (method === 'DELETE') { state.incoming = state.incoming.filter(entry => entry !== row); await route.fulfill({ status: 204 }); return 'handled' }
      return { data: row }
    }
    const cost = /^\/expenses\/([0-9a-f-]{36})(?:\/(.+))?$/.exec(at)
    if (cost) {
      const row = state.expenses.find(entry => entry.id === cost[1])
      if (!row) return { status: 404, error: { code: 'NOT_FOUND', message: 'Ausgabe nicht gefunden' } }
      if (cost[2] === 'receipts') {
        if (method === 'GET') return { data: state.receipts }
        state.receipts.push({ id: ids.receipt, expense_id: row.id, file_name: 'beleg.pdf', file_size: 2048, mime_type: 'application/pdf', available: true, uploaded_by: id('9'), created_at: now })
        row.receipt_count = state.receipts.length
        return { data: state.receipts[0], status: 201 }
      }
      if (cost[2]?.startsWith('receipts/')) { await route.fulfill({ body: '%PDF-1.4', headers: { 'content-type': 'application/pdf', 'content-disposition': 'attachment; filename="beleg.pdf"' } }); return 'handled' }
      if (cost[2] === 'approve') Object.assign(row, { status: 'approved', approved_at: now })
      if (cost[2] === 'reject') Object.assign(row, { status: 'rejected', rejection_reason: body.reason })
      if (cost[2] === 'reopen') Object.assign(row, { status: 'pending', rejection_reason: '', approved_at: null })
      if (cost[2] === 'paid') Object.assign(row, { paid_date: body.paid_date })
      if (cost[2] === 'cancel') Object.assign(row, { status: 'cancelled', cancellation_reason: body.reason, cancelled_at: now })
      if (!cost[2] && method === 'PUT') Object.assign(row, { ...body, project_id: body.project_id || null, category_id: body.category_id || null, status: 'pending' })
      return { data: row }
    }

    if (at === '/reporting/kpis') return { data: state.kpis }
    if (at === '/reporting/kpis/refresh') { state.kpis = snapshot(); return { data: state.kpis } }
    if (at === '/reporting/kpis/history') return { data: state.kpis ? [snapshot({ id: id('9'), snapshot_date: day(-1), utilization_pct: 20 }), state.kpis] : [] }
    return undefined
  })
  await page.goto(path)
  return { writes, reads, prices, state }
}
