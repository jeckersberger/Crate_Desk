// Empfangene E-Rechnung. Beträge sind Cent, Prozentwerte Hundertstel Prozent; Mengen und
// Einzelpreise bleiben Dezimaltext, weil fremde Rechnungen mehr Nachkommastellen haben.

export interface IncomingInvoice {
  id: string
  file_name: string
  file_size: number
  number: string
  seller: string
  issue_date: string
  due_date: string
  gross: number
  currency: string
  type_code: string
  expense_ids: string[]
  created_at: string
}

export interface IncomingParty {
  name: string
  legal_info: string
  street: string
  extra: string
  zip: string
  city: string
  country: string
  vat_id: string
  tax_number: string
  contact_name: string
  contact_phone: string
  contact_email: string
}
export interface IncomingAllowance { charge: boolean; amount: number; reason: string }
export interface IncomingLine { id: string; name: string; description: string; quantity: string; unit_code: string; unit_price: string; rate: number; net: number; allowances: IncomingAllowance[] }
export interface IncomingTax { category: string; rate: number; basis: number; amount: number; reason: string }

export interface IncomingDocument {
  syntax: string
  guideline: string
  delivery_date: string
  buyer_reference: string
  order_reference: string
  notes: string[]
  terms: string
  seller: IncomingParty
  buyer: IncomingParty
  preceding: { number: string; date: string }[]
  payment: { iban: string; account_name: string; bic: string; reference: string }
  lines: IncomingLine[]
  allowances: IncomingAllowance[]
  taxes: IncomingTax[]
  totals: { net: number; vat: number; gross: number; prepaid: number; payable: number }
  attachments: string[]
}

export interface IncomingInvoiceDetail extends IncomingInvoice {
  document: IncomingDocument
  /** Unstimmigkeiten, die der Dienst beim Nachrechnen gefunden hat. */
  warnings: string[]
  /** Grund, warum keine Ausgabe daraus werden kann; sonst leer. */
  blocked: string
  /** Weitere empfangene Rechnungen mit gleicher Nummer und gleichem Rechnungssteller. */
  duplicates: number
}
export interface AdoptInput { category_id: string; project_id: string; booking_account: string }
