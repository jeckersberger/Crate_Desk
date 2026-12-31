// Beträge sind Cent, Prozentwerte Hundertstel Prozent (1900 = 19 %), Tage JJJJ-MM-TT.

export const INVOICE_STATUS_LABELS = {
  draft: 'Entwurf', finalized: 'Offen', sent: 'Versendet', partial_paid: 'Teilweise bezahlt', paid: 'Bezahlt', overdue: 'Überfällig', cancelled: 'Storniert',
} as const
export type InvoiceStatus = keyof typeof INVOICE_STATUS_LABELS

export const INVOICE_TYPE_LABELS = {
  invoice: 'Rechnung', partial: 'Teilrechnung', advance: 'Abschlagsrechnung', final: 'Schlussrechnung', credit_note: 'Gutschrift', reversal: 'Stornorechnung', proforma: 'Proformarechnung',
} as const
export type InvoiceType = keyof typeof INVOICE_TYPE_LABELS

export const PAYMENT_METHOD_LABELS = {
  bank_transfer: 'Überweisung', cash: 'Bar', card: 'Karte', paypal: 'PayPal', direct_debit: 'Lastschrift', other: 'Sonstige',
} as const
export type PaymentMethod = keyof typeof PAYMENT_METHOD_LABELS
/** Auf Rechnungen auch Zahlungen aus einer Kaution; sie entstehen und enden nur dort. */
export type InvoicePaymentMethod = PaymentMethod | 'deposit'
export const INVOICE_PAYMENT_LABELS: Record<InvoicePaymentMethod, string> = { ...PAYMENT_METHOD_LABELS, deposit: 'Kaution' }

export const E_INVOICE_FORMAT_LABELS = { '': 'Nur PDF, keine E-Rechnung', zugferd: 'ZUGFeRD (PDF mit XML)', xrechnung: 'XRechnung (XML-Datei)' } as const
export type EInvoiceFormat = keyof typeof E_INVOICE_FORMAT_LABELS

/** Angaben, die erst die E-Rechnung braucht; Land als ISO-Code, Kennungen nach EN 16931. */
export interface EInvoiceData {
  e_invoice_format: EInvoiceFormat
  customer_street: string
  customer_address_extra: string
  customer_zip: string
  customer_city: string
  customer_country: string
  customer_electronic_address: string
  customer_electronic_address_scheme: string
  leitweg_id: string
  customer_reference: string
  purchase_order_number: string
  payment_means_code: string
  tax_exemption_category: string
  tax_exemption_reason: string
}
export interface EInvoiceCheck { format: EInvoiceFormat; missing: string[] }

/** Beleg, der in einer Schlussrechnung abgezogen ist; „rounding“ gleicht nur Cent der Steuer aus. */
export interface Deduction {
  invoice_id: string | null
  invoice_type: InvoiceType | 'rounding'
  number: string
  date: string
  groups: { rate: number; net: number; vat: number }[]
}
/** Abschlag, der noch in keiner Schlussrechnung steht. own: gehört zu diesem Auftrag. */
export interface Advance extends Deduction { open: number; credited: number; own: boolean }

/** Vereinbartes Skonto: Satz in Hundertstel Prozent und Frist ab Rechnungsdatum; 0 heißt keines. */
export interface CashDiscountTerms { cash_discount_pct: number; cash_discount_days: number }

export interface Invoice extends EInvoiceData, CashDiscountTerms {
  id: string
  invoice_number: string
  /** Sprache des Belegs, nicht der Oberfläche. */
  language: string
  invoice_type: InvoiceType
  status: InvoiceStatus
  customer_name: string
  customer_email: string
  customer_address: string
  customer_vat_id: string
  customer_id: string | null
  project_id: string | null
  quote_id: string | null
  invoice_date: string
  due_date: string
  performance_date: string
  vat_rate: number
  kleinunternehmer: boolean
  is_reverse_charge: boolean
  discount_pct: number
  total_net: number
  total_vat: number
  total_gross: number
  amount_paid: number
  /** Abgeschlossene Gutschriften zu dieser Rechnung. */
  amount_credited: number
  /** Gewährtes Skonto, brutto. */
  amount_discounted: number
  deductions: Deduction[]
  notes: string
  original_invoice_id: string | null
  reversal_invoice_id: string | null
  cancellation_reason: string
  /** Steuerhinweis, beim Abschluss festgeschrieben. */
  tax_note: string
  partial_percentage: number | null
  finalized_at: string | null
  sent_at: string | null
  created_at: string
}

export const ARTICLE_KINDS = { device: 'Gerät', type: 'Gerätetyp', set: 'Set' } as const
export interface ArticleRef { kind: keyof typeof ARTICLE_KINDS; id: string }

/** Abschnitte eines Belegs in gedruckter Reihenfolge; ohne Angabe zählt „Weitere Leistung“. */
export const LINE_SECTIONS = { rental: 'Mietgerät', consumable: 'Verbrauchsmaterial', staff: 'Personal', transport: 'Transport', other: 'Weitere Leistung' } as const
export type LineSection = keyof typeof LINE_SECTIONS

/** Womit eine Position gegliedert und ihre Dauer ausgewiesen wird. */
export interface LineUsage {
  section: LineSection
  /** Bereich der Mietgeräte, etwa Tontechnik. */
  category: string
  /** Inhalt eines Sets je Einheit, eine Zeile je Teil. */
  contents: string
  duration: number
  duration_unit: string
  /** Preis je Tag oder Stunde; 0, wenn der Einzelpreis sich nicht daraus ergibt. */
  duration_rate: number
}
export interface DocumentItem extends LineUsage {
  id: string
  description: string
  quantity: number
  unit: string
  unit_price: number
  vat_rate: number
  discount_pct: number
  position: number
  /** Gerät für die Auswertung je Gerät; steht nicht auf dem Beleg. */
  equipment_id: string | null
  /** Nur Angebote: Gerät, Gerätetyp oder Set, aus dem beim Anlegen des Projekts freie Geräte werden. */
  article?: ArticleRef
}
export type DocumentItemInput = Omit<DocumentItem, 'id'>

/** Gemeinsame Kopfdaten von Angebot und Rechnung beim Speichern. */
interface DocumentInput extends CashDiscountTerms {
  customer_name: string
  customer_email: string
  customer_address: string
  customer_id: string | null
  project_id: string | null
  vat_rate: number
  kleinunternehmer: boolean
  discount_pct: number
  notes: string
  items: DocumentItemInput[]
}
export interface InvoiceInput extends DocumentInput, EInvoiceData {
  customer_vat_id: string
  invoice_type: InvoiceType
  invoice_date: string
  due_date: string
  performance_date: string
  is_reverse_charge: boolean
}

export interface InvoicePayment { id: string; amount: number; /** Mit dieser Zahlung gewährtes Skonto. */ discount: number; payment_date: string; payment_method: InvoicePaymentMethod; reference: string; reversed: boolean; reverses_payment_id: string | null }
/** Zahlung mit den Angaben der Rechnung für die Jahresübersicht. */
export interface InvoicePaymentEntry extends InvoicePayment { invoice_id: string; invoice_number: string; customer_name: string }
export type PaymentInput = Omit<InvoicePayment, 'id' | 'discount' | 'reversed' | 'reverses_payment_id'> & { discount?: number }

export interface InvoiceFilter { status?: string; q?: string; project_id?: string; customer_id?: string; from?: string; to?: string }
export interface InvoiceMonth { month: string; net: number; vat: number; gross: number; received: number }
export interface InvoiceStats {
  /** Im Zeitraum gewährtes Skonto. */
  discount_net: number
  discount_vat: number
  invoiced_net: number
  invoiced_vat: number
  invoiced_gross: number
  received: number
  open_amount: number
  open_count: number
  overdue_amount: number
  overdue_count: number
  months: InvoiceMonth[]
}

export const QUOTE_STATUS_LABELS = {
  draft: 'Entwurf', sent: 'Versendet', accepted: 'Angenommen', declined: 'Abgelehnt', expired: 'Abgelaufen', cancelled: 'Storniert',
} as const
export type QuoteStatus = keyof typeof QUOTE_STATUS_LABELS

export interface Quote extends CashDiscountTerms {
  id: string
  /** Sprache des Belegs, nicht der Oberfläche. */
  language: string
  quote_number: string
  status: QuoteStatus
  customer_name: string
  customer_email: string
  customer_address: string
  customer_id: string | null
  project_id: string | null
  subject: string
  intro_text: string
  outro_text: string
  quote_date: string
  valid_until: string
  vat_rate: number
  kleinunternehmer: boolean
  payment_terms_days: number
  /** Vereinbarte Kaution in Cent; sie gehört nicht zur Angebotssumme. */
  deposit: number
  discount_pct: number
  total_net: number
  total_vat: number
  total_gross: number
  notes: string
  converted_invoice_id: string | null
  public_token: string
  customer_response: string
  customer_response_message: string
  customer_response_at: string | null
  created_at: string
}
export interface QuoteInput extends DocumentInput {
  subject: string
  intro_text: string
  outro_text: string
  quote_date: string
  valid_until: string
  payment_terms_days: number
  deposit: number
}

export interface PublicQuote extends CashDiscountTerms {
  language: string
  quote_number: string
  status: QuoteStatus
  customer_name: string
  subject: string
  intro_text: string
  outro_text: string
  quote_date: string
  valid_until: string
  kleinunternehmer: boolean
  payment_terms_days: number
  deposit: number
  discount_pct: number
  total_net: number
  total_vat: number
  total_gross: number
  vat_groups: { rate: number; net: number; vat: number }[]
  customer_response: string
  responded_at: string | null
  can_respond: boolean
  items: (Omit<DocumentItemInput, 'equipment_id'> & { total_net: number })[]
  company: { name: string; street: string; zip: string; city: string; phone: string; email: string }
}

export const DUNNING_LEVEL_LABELS = { reminder: 'Zahlungserinnerung', dunning_1: '1. Mahnung', dunning_2: '2. Mahnung', dunning_3: '3. Mahnung' } as const
export type DunningLevel = keyof typeof DUNNING_LEVEL_LABELS
export const DUNNING_STATUS_LABELS = { pending: 'Vorgemerkt', sent: 'Versendet', cancelled: 'Verworfen' } as const
export type DunningDelivery = 'email' | 'manual'

export interface DunningEntry {
  id: string
  invoice_id: string
  level: DunningLevel
  fee_cents: number
  sent_at: string | null
  status: keyof typeof DUNNING_STATUS_LABELS
  notes: string
  delivery: string
  sent_to: string
  created_at: string
  invoice_number: string
  customer_name: string
  customer_email: string
  remaining: number
}
export interface OverdueInvoice {
  invoice: Invoice
  days_overdue: number
  suggested_level: DunningLevel | null
  suggested_fee: number
  last_level: DunningLevel | null
  has_pending: boolean
}
export interface DunningConfig {
  reminder_days: number
  dunning1_days: number
  dunning2_days: number
  reminder_fee: number
  dunning1_fee: number
  dunning2_fee: number
  auto_send: boolean
}

export const MATCH_LABELS = { none: 'Kein Vorschlag', low: 'Unsicher', medium: 'Möglich', high: 'Wahrscheinlich', confirmed: 'Verbucht' } as const
export interface BankTransaction {
  id: string
  booking_date: string
  amount: number
  currency: string
  reference: string
  counterparty_name: string
  counterparty_iban: string
  matched_invoice_id: string | null
  match_confidence: keyof typeof MATCH_LABELS
  matched_invoice_number: string
  matched_customer_name: string
}
export interface BankImport { imported: number; duplicates: number; skipped: { line: number; reason: string }[]; suspected: BankTransaction[] }
export interface MatchResult { payment_amount: number; excess: number; discount: number; invoice_status: InvoiceStatus }
