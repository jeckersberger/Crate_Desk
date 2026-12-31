/** Kunde (Firma oder Privatperson) aus dem Kundendienst. */
export interface CustomerTexts {
  company_name: string
  customer_number: string
  email: string
  phone: string
  mobile: string
  website: string
  billing_address_street: string
  billing_address_zip: string
  billing_address_city: string
  billing_address_country: string
  shipping_address_street: string
  shipping_address_zip: string
  shipping_address_city: string
  shipping_address_country: string
  vat_id: string
  tax_number: string
  /** Empfängerkennung von Behörden für XRechnungen. */
  leitweg_id: string
  electronic_address: string
  /** Art der elektronischen Adresse nach EAS-Codeliste, zum Beispiel EM für E-Mail. */
  electronic_address_scheme: string
  notes: string
}

export interface CustomerInput extends CustomerTexts {
  /** Fester Rabatt in Hundertstel Prozent; ändern dürfen ihn Administratoren und Manager. */
  discount_bp: number
  /** Sprache neuer Belege; leer bedeutet Deutsch. */
  document_language: string
}

export interface Customer extends CustomerInput {
  id: string
  is_active: boolean
  /** Personendaten endgültig entfernt; der Eintrag bleibt nur für alte Belege. */
  anonymized_at: string | null
  created_at: string
  updated_at: string
}

export interface ContactPersonInput {
  first_name: string
  last_name: string
  position: string
  email: string
  phone: string
  mobile: string
  notes: string
  is_primary: boolean
}

export interface ContactPerson extends ContactPersonInput { id: string; customer_id: string }

export interface ContactNote { id: string; content: string; created_by: string | null; created_at: string }
