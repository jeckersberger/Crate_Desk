import { moneyInput, parseMoney, parsePercent, today } from '../../services/finance'
import type { ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { PAYMENT_METHOD_LABELS } from '../../types/invoice'
import { EXPENSE_TYPE_LABELS, type Expense, type ExpenseInput, type ReceiptReading, type ReviewField } from '../../types/expense'

export type ExpenseFormState = Omit<ExpenseInput, 'amount' | 'vat_rate' | 'tip_amount' | 'project_id'> & { amount: string; vat: string; tip: string; project: ProjectChoice | null }

export const blankExpense = (): ExpenseFormState => ({
  expense_type: 'invoice', category_id: '', description: '', amount: '', vat: '19', tip: '', project: null, expense_date: today(), due_date: '', payment_method: 'bank_transfer', paid_date: '',
  receipt_number: '', vendor: '', vendor_vat_id: '', vendor_iban: '', booking_account: '', entertainment_location: '', entertainment_reason: '', entertainment_guests: '', notes: '', review_fields: [],
})

export const expenseToForm = (expense: Expense): ExpenseFormState => ({
  expense_type: expense.expense_type, category_id: expense.category_id, description: expense.description, amount: moneyInput(expense.amount), vat: percentInput(expense.vat_rate),
  tip: expense.tip_amount ? moneyInput(expense.tip_amount) : '', project: expense.project_id ? { id: expense.project_id, name: 'Zugeordnetes Projekt' } : null, expense_date: expense.expense_date, due_date: expense.due_date,
  payment_method: expense.payment_method in PAYMENT_METHOD_LABELS ? expense.payment_method : 'other', paid_date: expense.paid_date, receipt_number: expense.receipt_number, vendor: expense.vendor, vendor_vat_id: expense.vendor_vat_id,
  vendor_iban: expense.vendor_iban, booking_account: expense.booking_account, entertainment_location: expense.entertainment_location, entertainment_reason: expense.entertainment_reason,
  entertainment_guests: expense.entertainment_guests, notes: expense.notes, review_fields: expense.review_fields,
})

export type FieldName = Exclude<keyof ExpenseFormState, 'project' | 'review_fields'>
const fieldOf = (field: ReviewField): FieldName => field === 'vat_rate' ? 'vat' : field
export const percentInput = (rate: number) => String(rate / 100).replace('.', ',')

/** Übernimmt eine Änderung von Hand; damit gilt das Feld als geprüft. */
export const changeField = (form: ExpenseFormState, name: FieldName, value: string): ExpenseFormState => ({ ...form, [name]: value, review_fields: form.review_fields.filter(field => fieldOf(field) !== name) })

/** Trägt die gelesenen Angaben ein. Was schon von Hand eingetragen wurde, bleibt stehen. */
export function applyReading(form: ExpenseFormState, reading: ReceiptReading, touched: ReadonlySet<FieldName>): ExpenseFormState {
  const { receipt_number, vendor } = reading
  const found: Partial<Record<FieldName, string>> = {
    expense_type: reading.expense_type, vendor, receipt_number, vendor_vat_id: reading.vendor_vat_id, vendor_iban: reading.vendor_iban, expense_date: reading.expense_date, due_date: reading.due_date, paid_date: reading.paid_date,
    category_id: reading.category_id, booking_account: reading.booking_account, amount: reading.amount ? moneyInput(reading.amount) : '', vat: reading.vat_rate === null ? '' : percentInput(reading.vat_rate),
    description: [`${EXPENSE_TYPE_LABELS[reading.expense_type]} ${receipt_number}`.trim(), vendor].filter(Boolean).join(' – '),
    payment_method: reading.payment_method in PAYMENT_METHOD_LABELS ? reading.payment_method : form.payment_method,
  }
  const open = Object.fromEntries(Object.entries(found).filter(([name]) => !touched.has(name as FieldName)))
  return { ...form, ...open, review_fields: reading.unsure.filter(field => !touched.has(fieldOf(field))) }
}

/** Prüft die Eingaben und liefert Cent und Hundertstel Prozent für den Dienst. */
export function readExpense(form: ExpenseFormState): ExpenseInput {
  const { amount: amountText, vat, tip, project, ...rest } = form
  const amount = parseMoney(amountText), vat_rate = parsePercent(vat)
  const meal = form.expense_type === 'entertainment', tip_amount = meal && tip.trim() ? parseMoney(tip) : 0
  if (!form.description.trim()) throw new Error('Bitte eine Beschreibung angeben.')
  if (amount === null || amount <= 0) throw new Error('Bitte einen gültigen Bruttobetrag eingeben, zum Beispiel 119,00.')
  if (!vat.trim()) throw new Error('Bitte den Steuersatz angeben. Ohne Umsatzsteuer 0 eintragen.')
  if (vat_rate === null || vat_rate > 3000) throw new Error('Der Steuersatz muss zwischen 0 und 30 % liegen.')
  if (tip_amount === null || tip_amount < 0 || tip_amount >= amount) throw new Error('Das Trinkgeld muss kleiner als der Gesamtbetrag sein.')
  if (!form.expense_date) throw new Error('Bitte das Belegdatum angeben.')
  if (form.paid_date > today()) throw new Error('Das Zahlungsdatum darf nicht in der Zukunft liegen.')
  if (meal && !(form.entertainment_location.trim() && form.entertainment_reason.trim() && form.entertainment_guests.trim())) throw new Error('Bei Bewirtung sind Ort, Anlass und Teilnehmer Pflichtangaben.')
  return { ...rest, amount, vat_rate, tip_amount, project_id: project?.id ?? '' }
}
