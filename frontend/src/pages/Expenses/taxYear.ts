import { depositsApi } from '../../services/deposits'
import { expenseApi } from '../../services/expense'
import { moneyInput } from '../../services/finance'
import { invoicesApi } from '../../services/invoices'
import type { RetainedDeposit } from '../../types/deposit'
import type { Expense, ExpenseCategory, ExpenseTaxYear } from '../../types/expense'
import type { InvoicePaymentEntry } from '../../types/invoice'
import { generateCSV } from '../../utils/csvExport'

/** Bis zu diesem Nettobetrag (Cent) darf ein Gerät sofort abgezogen werden (§ 6 Abs. 2 EStG). */
export const LOW_VALUE_LIMIT = 80_000

/** Eine Buchung der Jahresübersicht. Einnahmen und Ausgaben sind Cent brutto; Rückzahlungen sind negative Einnahmen. */
export interface TaxRow { date: string; number: string; partner: string; text: string; category: string; account: string; income: number; spent: number; hint: string }
export interface TaxCheck { expense: Expense; reason: string }
export interface TaxOverview {
  rows: TaxRow[]
  months: { month: string; income: number; spent: number }[]
  categories: { name: string; count: number; net: number; vat: number; gross: number }[]
  checks: TaxCheck[]
  income: number
  spent: number
}

const NO_CATEGORY = 'Ohne Kategorie'

/** Was vor der Steuererklärung noch zu klären ist; ohne Hinweis leer. */
function reasons(expense: Expense): string[] {
  return [
    expense.category_id ? '' : 'Kategorie fehlt',
    expense.receipt_count > 0 ? '' : 'Beleg fehlt',
    expense.net_amount > LOW_VALUE_LIMIT ? 'Über 800 € netto: Geräte müssen eventuell über mehrere Jahre abgeschrieben werden' : '',
    expense.expense_type === 'entertainment' ? 'Bewirtung ist nur teilweise abziehbar' : '',
  ].filter(Boolean)
}

function missing(expense: Expense): string {
  return ['Zählt noch nicht:', [expense.status === 'pending' ? 'Freigabe fehlt' : '', expense.paid_date ? '' : 'Zahltag fehlt'].filter(Boolean).join(', ')].join(' ')
}

function paymentText(payment: InvoicePaymentEntry): string {
  const what = payment.amount >= 0 ? 'Zahlung' : 'Gegenbuchung oder Rückzahlung'
  return payment.reference ? `${what}: ${payment.reference}` : what
}

export function taxOverview(year: string, payments: InvoicePaymentEntry[], expenses: ExpenseTaxYear, categories: ExpenseCategory[], retained: RetainedDeposit[]): TaxOverview {
  const known = new Map(categories.map(category => [category.id, category]))
  const rows: TaxRow[] = [
    ...payments.map(payment => ({ date: payment.payment_date, number: payment.invoice_number, partner: payment.customer_name, text: paymentText(payment), category: 'Einnahme', account: '', income: payment.amount, spent: 0, hint: '' })),
    // Verwahrte Kautionen sind fremdes Geld; erst der Einbehalt ist eine Einnahme.
    ...retained.map(row => ({ date: row.date, number: '', partner: row.customer_name, text: `Einbehaltene Kaution, ${row.project_name}: ${row.reason}`, category: 'Einnahme', account: '', income: row.amount, spent: 0, hint: 'Umsatzsteuer eines Einbehalts mit der Steuerberatung klären' })),
    ...expenses.paid.map(expense => {
      const category = known.get(expense.category_id)
      return { date: expense.paid_date, number: expense.receipt_number, partner: expense.vendor, text: expense.description, category: category?.name ?? NO_CATEGORY, account: expense.booking_account || category?.code || '', income: 0, spent: expense.amount, hint: reasons(expense).join('; ') }
    }),
  ].sort((a, b) => a.date.localeCompare(b.date))

  const months = Array.from({ length: 12 }, (_, index) => ({ month: `${year}-${String(index + 1).padStart(2, '0')}`, income: 0, spent: 0 }))
  for (const row of rows) {
    const month = months[Number(row.date.slice(5, 7)) - 1]
    month.income += row.income
    month.spent += row.spent
  }
  const groups = new Map<string, TaxOverview['categories'][number]>()
  for (const expense of expenses.paid) {
    const name = known.get(expense.category_id)?.name ?? NO_CATEGORY, group = groups.get(name) ?? { name, count: 0, net: 0, vat: 0, gross: 0 }
    groups.set(name, { name, count: group.count + 1, net: group.net + expense.net_amount, vat: group.vat + expense.vat_amount, gross: group.gross + expense.amount })
  }
  return {
    rows, months, categories: [...groups.values()].sort((a, b) => b.gross - a.gross),
    checks: [
      ...expenses.open.map(expense => ({ expense, reason: missing(expense) })),
      ...expenses.paid.flatMap(expense => reasons(expense).length ? [{ expense, reason: reasons(expense).join('; ') }] : []),
    ],
    income: rows.reduce((sum, row) => sum + row.income, 0), spent: rows.reduce((sum, row) => sum + row.spent, 0),
  }
}

export async function loadTaxYear(year: string, categories: () => Promise<ExpenseCategory[]>): Promise<TaxOverview> {
  const [payments, expenses, list, retained] = await Promise.all([invoicesApi.paymentsOfYear(year), expenseApi.taxYear(year), categories(), depositsApi.retainedInYear(year)])
  return taxOverview(year, payments, expenses, list, retained)
}

const germanDay = (day: string) => day.split('-').reverse().join('.')

export const taxRowsCSV = (rows: TaxRow[]) => generateCSV(
  [
    { key: 'date', label: 'Zahltag' }, { key: 'kind', label: 'Art' }, { key: 'number', label: 'Rechnungs-/Belegnummer' }, { key: 'partner', label: 'Kunde/Lieferant' }, { key: 'text', label: 'Beschreibung' },
    { key: 'category', label: 'Kategorie' }, { key: 'account', label: 'Konto' }, { key: 'income', label: 'Einnahme' }, { key: 'spent', label: 'Ausgabe' }, { key: 'hint', label: 'Hinweis' },
  ],
  rows.map(row => ({ ...row, date: germanDay(row.date), kind: row.spent ? 'Ausgabe' : 'Einnahme', income: row.spent ? '' : moneyInput(row.income), spent: row.spent ? moneyInput(row.spent) : '' })),
)
