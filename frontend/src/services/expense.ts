import { api } from './api'
import { fetchFile, fetchPage, listOf } from './finance'
import { wireList, wireReader, wireRequest } from './moduleWire'
import {
  BUDGET_PERIOD_LABELS, EXPENSE_STATUS_LABELS, EXPENSE_TYPE_LABELS, FREQUENCY_LABELS, REVIEW_FIELD_LABELS,
  type Budget, type BudgetInput, type RecurringExpense, type RecurringInput,
  type Expense, type ExpenseCategory, type ExpenseCategoryInput, type ExpenseFilter, type ExpenseInput, type ExpenseReceipt, type ExpenseSummary, type ExpenseTaxYear,
  type ReceiptReading, type ReviewField,
} from '../types/expense'

const EXPENSES = '/api/v1/expenses'
const CATEGORIES = '/api/v1/expense-categories'

const isReviewField = (value: unknown): value is ReviewField => typeof value === 'string' && value in REVIEW_FIELD_LABELS

function parseExpense(raw: unknown): Expense {
  const read = wireReader(raw, 'Ausgabe')
  return {
    id: read.id('id'), project_id: read.optional('project_id', read.id) ?? '', category_id: read.optional('category_id', read.id) ?? '', expense_type: read.oneOf('expense_type', EXPENSE_TYPE_LABELS),
    description: read.text('description'), amount: read.number('amount'), vat_rate: read.number('vat_rate'), vat_amount: read.number('vat_amount'), net_amount: read.number('net_amount'), tip_amount: read.number('tip_amount'),
    expense_date: read.day('expense_date'), due_date: read.day('due_date'), payment_method: read.text('payment_method'), paid_date: read.day('paid_date'), receipt_number: read.text('receipt_number'),
    vendor: read.text('vendor'), vendor_vat_id: read.text('vendor_vat_id'), vendor_iban: read.text('vendor_iban'), booking_account: read.text('booking_account'),
    entertainment_location: read.text('entertainment_location'), entertainment_reason: read.text('entertainment_reason'), entertainment_guests: read.text('entertainment_guests'), notes: read.text('notes'),
    status: read.oneOf('status', EXPENSE_STATUS_LABELS), rejection_reason: read.text('rejection_reason'), approved_at: read.optional('approved_at', read.time), cancellation_reason: read.text('cancellation_reason'), cancelled_at: read.optional('cancelled_at', read.time), receipt_count: read.number('receipt_count'), recurring_id: read.optional('recurring_id', read.id) ?? '', created_at: read.time('created_at'),
    review_fields: read.list('review_fields', field => field).filter(isReviewField),
  }
}

function parseReading(raw: unknown): ReceiptReading {
  const read = wireReader(raw, 'Beleg')
  return {
    expense_type: read.oneOf('expense_type', EXPENSE_TYPE_LABELS), vendor: read.text('vendor'), vendor_vat_id: read.text('vendor_vat_id'), vendor_iban: read.text('vendor_iban'), receipt_number: read.text('receipt_number'),
    expense_date: read.day('expense_date'), due_date: read.day('due_date'), paid_date: read.day('paid_date'), payment_method: read.text('payment_method'), amount: read.number('amount'),
    category_id: read.optional('category_id', read.id) ?? '', booking_account: read.text('booking_account'), vat_rate: read.optional('vat_rate', read.number),
    vat_lines: read.list('vat_lines', row => { const line = wireReader(row, 'Beleg'); return { rate: line.number('rate'), gross: line.number('gross'), vat: line.number('vat') } }),
    unsure: read.list('unsure', field => field).filter(isReviewField), hints: read.list('hints', String), scanned: read.flag('scanned'),
    duplicate_id: read.optional('duplicate_id', read.id) ?? '', e_invoice: read.flag('e_invoice'),
  }
}

function parseReceipt(raw: unknown): ExpenseReceipt {
  const read = wireReader(raw, 'Beleg')
  return { id: read.id('id'), file_name: read.text('file_name'), file_size: read.number('file_size'), mime_type: read.text('mime_type'), available: read.flag('available'), created_at: read.time('created_at') }
}

function parseCategory(raw: unknown): ExpenseCategory {
  const read = wireReader(raw, 'Kategorie')
  return { id: read.id('id'), name: read.text('name'), code: read.text('code'), description: read.text('description'), is_active: read.flag('is_active') }
}

function parseRecurring(raw: unknown): RecurringExpense {
  const read = wireReader(raw, 'Wiederkehrende Ausgabe')
  return {
    id: read.id('id'), name: read.text('name'), vendor: read.text('vendor'), amount: read.number('amount'), vat_rate: read.number('vat_rate'), frequency: read.oneOf('frequency', FREQUENCY_LABELS),
    next_date: read.day('next_date'), category_id: read.optional('category_id', read.id) ?? '', payment_method: read.text('payment_method'), is_active: read.flag('is_active'),
  }
}

/** Budgets ohne Kategorie bleiben außen vor; für sie gibt es keine Ansicht. */
function parseBudget(raw: unknown): Budget {
  const read = wireReader(raw, 'Budget')
  return {
    id: read.id('id'), category_id: read.text('scope_type') === 'category' ? read.text('scope_id') : '', period: read.oneOf('period_type', BUDGET_PERIOD_LABELS),
    amount: read.number('amount'), spent: read.number('spent_amount'), threshold: read.number('alert_threshold_pct'), is_active: read.flag('is_active'),
  }
}

function parseSummary(raw: unknown): ExpenseSummary {
  const totals = (value: unknown) => {
    const read = wireReader(value, 'Ausgabenauswertung')
    return { read, gross: read.number('gross'), net: read.number('net'), vat: read.number('vat'), count: read.number('count') }
  }
  const { read, ...all } = totals(raw)
  return {
    ...all,
    months: read.list('months', row => { const { read: month, ...sums } = totals(row); return { ...sums, month: month.text('month') } }),
    categories: read.list('categories', row => { const { read: category, ...sums } = totals(row); return { ...sums, category_id: category.optional('category_id', category.id), name: category.text('name') } }),
  }
}

function parseTaxYear(raw: unknown): ExpenseTaxYear {
  const read = wireReader(raw, 'Jahresübersicht')
  return { paid: read.list('paid', parseExpense), open: read.list('open', parseExpense) }
}

export const expenseApi = {
  list: (filter: ExpenseFilter, page: number, perPage: number) => fetchPage(EXPENSES, { ...filter, page, per_page: perPage }, 'Ausgaben', parseExpense),
  summary: (filter: ExpenseFilter) => api.get<unknown>(`${EXPENSES}/summary`, { params: filter }).then(response => parseSummary(response.data)),
  taxYear: (year: string) => api.get<unknown>(`${EXPENSES}/tax-year`, { params: { year } }).then(response => parseTaxYear(response.data)),
  get: (id: string) => wireRequest('get', `${EXPENSES}/${id}`, parseExpense),
  create: (input: ExpenseInput) => wireRequest('post', EXPENSES, parseExpense, input),
  update: (id: string, input: ExpenseInput) => wireRequest('put', `${EXPENSES}/${id}`, parseExpense, input),
  /** Bestätigt alle unsicher gelesenen Angaben. */
  confirmReading: (id: string) => wireRequest('put', `${EXPENSES}/${id}`, parseExpense, { review_fields: [] }),
  /** Liest einen Beleg auf dem eigenen Server aus; gespeichert wird dabei nichts. */
  readReceipt: async (file: File, signal: AbortSignal) => {
    const body = new FormData()
    body.append('file', file)
    return parseReading((await api.post<unknown>(`${EXPENSES}/read-receipt`, body, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 120_000, signal })).data)
  },
  remove: async (id: string) => { await api.delete(`${EXPENSES}/${id}`) },
  approve: (id: string) => wireRequest('patch', `${EXPENSES}/${id}/approve`, parseExpense, {}),
  reject: (id: string, reason: string) => wireRequest('patch', `${EXPENSES}/${id}/reject`, parseExpense, { reason }),
  reopen: (id: string) => wireRequest('patch', `${EXPENSES}/${id}/reopen`, parseExpense, {}),
  cancel: (id: string, reason: string) => wireRequest('patch', `${EXPENSES}/${id}/cancel`, parseExpense, { reason }),
  markPaid: (id: string, paid_date: string) => wireRequest('patch', `${EXPENSES}/${id}/paid`, parseExpense, { paid_date }),
  receipts: (id: string) => wireRequest('get', `${EXPENSES}/${id}/receipts`, listOf(parseReceipt, 'Belege')),
  addReceipt: async (id: string, file: File) => {
    const body = new FormData()
    body.append('file', file)
    return parseReceipt((await api.post<unknown>(`${EXPENSES}/${id}/receipts`, body, { headers: { 'Content-Type': 'multipart/form-data' }, timeout: 60_000 })).data)
  },
  downloadReceipt: (id: string, receiptId: string) => fetchFile(`${EXPENSES}/${id}/receipts/${receiptId}`),
  removeReceipt: async (id: string, receiptId: string) => { await api.delete(`${EXPENSES}/${id}/receipts/${receiptId}`) },
}

export const expenseCategoryApi = {
  list: () => wireRequest('get', CATEGORIES, listOf(parseCategory, 'Kategorien')),
  addDefaults: () => wireRequest('post', `${CATEGORIES}/defaults`, listOf(parseCategory, 'Kategorien'), {}),
  save: (id: string | null, input: ExpenseCategoryInput) => id ? wireRequest('put', `${CATEGORIES}/${id}`, parseCategory, input) : wireRequest('post', CATEGORIES, parseCategory, input),
}

export const recurringApi = {
  list: () => wireList(`${EXPENSES}/recurring`, 'Wiederkehrende Ausgaben', parseRecurring),
  save: (id: string | null, input: RecurringInput) => id ? wireRequest('put', `${EXPENSES}/recurring/${id}`, parseRecurring, input) : wireRequest('post', `${EXPENSES}/recurring`, parseRecurring, input),
  setActive: (id: string, is_active: boolean) => wireRequest('put', `${EXPENSES}/recurring/${id}`, parseRecurring, { is_active }),
  remove: async (id: string) => { await api.delete(`${EXPENSES}/recurring/${id}`) },
}

export const budgetApi = {
  list: () => wireList(`${EXPENSES}/budgets`, 'Budgets', parseBudget),
  save: (id: string | null, input: BudgetInput) => id ? wireRequest('put', `${EXPENSES}/budgets/${id}`, parseBudget, input) : wireRequest('post', `${EXPENSES}/budgets`, parseBudget, input),
}
