// Beträge sind Cent brutto einschließlich Trinkgeld, Steuersätze Hundertstel Prozent, Tage JJJJ-MM-TT.

export const EXPENSE_STATUS_LABELS = { pending: 'Zu prüfen', approved: 'Freigegeben', rejected: 'Abgelehnt', cancelled: 'Storniert' } as const
export type ExpenseStatus = keyof typeof EXPENSE_STATUS_LABELS
export const EXPENSE_TYPE_LABELS = { invoice: 'Rechnung', receipt: 'Kassenbeleg', entertainment: 'Bewirtungsbeleg' } as const
export type ExpenseType = keyof typeof EXPENSE_TYPE_LABELS

export interface ExpenseInput {
  project_id: string
  category_id: string
  expense_type: ExpenseType
  description: string
  amount: number
  vat_rate: number
  tip_amount: number
  expense_date: string
  due_date: string
  payment_method: string
  /** Tag der Zahlung; leer, solange nicht bezahlt wurde. */
  paid_date: string
  receipt_number: string
  vendor: string
  vendor_vat_id: string
  vendor_iban: string
  booking_account: string
  entertainment_location: string
  entertainment_reason: string
  entertainment_guests: string
  notes: string
  /** Unsicher aus dem Beleg gelesene Angaben, die noch niemand bestätigt hat. */
  review_fields: ReviewField[]
}
export const REVIEW_FIELD_LABELS = {
  vendor: 'Lieferant', amount: 'Betrag', vat_rate: 'Umsatzsteuer', expense_date: 'Belegdatum', due_date: 'Zahlbar bis', payment_method: 'Zahlungsart', receipt_number: 'Belegnummer', vendor_vat_id: 'USt-IdNr.', vendor_iban: 'IBAN',
} as const
export type ReviewField = keyof typeof REVIEW_FIELD_LABELS

/** Vorschlag aus einem Beleg; leere Texte und 0 wurden nicht gefunden. */
export interface ReceiptReading extends Pick<ExpenseInput, 'expense_type' | 'vendor' | 'vendor_vat_id' | 'vendor_iban' | 'receipt_number' | 'expense_date' | 'due_date' | 'paid_date' | 'payment_method' | 'amount' | 'category_id' | 'booking_account'> {
  /** null: kein eindeutiger Satz. */
  vat_rate: number | null
  vat_lines: { rate: number; gross: number; vat: number }[]
  unsure: ReviewField[]
  hints: string[]
  scanned: boolean
  /** Ausgabe, die vermutlich schon zu diesem Beleg gehört. */
  duplicate_id: string
  /** Die Datei enthält eine vollständige E-Rechnung. */
  e_invoice: boolean
}

export interface Expense extends ExpenseInput {
  id: string
  vat_amount: number
  net_amount: number
  status: ExpenseStatus
  rejection_reason: string
  approved_at: string | null
  cancellation_reason: string
  cancelled_at: string | null
  receipt_count: number
  /** Vorlage, aus der die Ausgabe automatisch entstand; sonst leer. */
  recurring_id: string
  created_at: string
}

export const FREQUENCY_LABELS = { weekly: 'Wöchentlich', monthly: 'Monatlich', quarterly: 'Vierteljährlich', half_yearly: 'Halbjährlich', yearly: 'Jährlich' } as const
export type Frequency = keyof typeof FREQUENCY_LABELS
export interface RecurringInput { name: string; vendor: string; amount: number; vat_rate: number; frequency: Frequency; next_date: string; category_id: string; payment_method: string }
export interface RecurringExpense extends RecurringInput { id: string; is_active: boolean }

export const BUDGET_PERIOD_LABELS = { monthly: 'Monatlich', quarterly: 'Vierteljährlich', yearly: 'Jährlich' } as const
export type BudgetPeriod = keyof typeof BUDGET_PERIOD_LABELS
/** Budget einer Kategorie; spent ist der Verbrauch im laufenden Zeitraum. */
export interface Budget { id: string; category_id: string; period: BudgetPeriod; amount: number; spent: number; threshold: number; is_active: boolean }
export interface BudgetInput { name: string; scope_type: 'category'; scope_id: string; period_type: BudgetPeriod; amount: number; alert_threshold_pct: number; is_active: boolean }

/** Ausgaben eines Jahres nach Zahltag; offen sind Belege ohne Freigabe oder Zahltag. */
export interface ExpenseTaxYear { paid: Expense[]; open: Expense[] }

export interface ExpenseReceipt { id: string; file_name: string; file_size: number; mime_type: string; available: boolean; created_at: string }
export interface ExpenseCategory { id: string; name: string; code: string; description: string; is_active: boolean }
export type ExpenseCategoryInput = Omit<ExpenseCategory, 'id'>

export interface ExpenseFilter { project_id?: string; category_id?: string; status?: string; q?: string; from?: string; to?: string; review?: string }
export interface ExpenseTotals { gross: number; net: number; vat: number; count: number }
export interface ExpenseSummary extends ExpenseTotals {
  months: (ExpenseTotals & { month: string })[]
  categories: (ExpenseTotals & { category_id: string | null; name: string })[]
}
