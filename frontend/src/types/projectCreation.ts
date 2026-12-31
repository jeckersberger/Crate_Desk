import type { ArticleRef } from './invoice'

export interface CustomerRef { id: string; name: string; email: string; phone: string }
export interface ProjectRef { id: string; name: string; start_date: string; end_date: string; start_at?: string | null; end_at?: string | null }

export interface CopyProjectInput {
  name: string
  /** Leer: Die Termine der Vorlage bleiben unverändert. */
  start_date: string
  include_material: boolean
  include_packlists: boolean
}

/** Position eines Angebots; ohne Gerät landet sie in den Projektnotizen. */
export interface QuotePosition { description: string; equipment_id?: string; article?: ArticleRef; quantity: number; unit: string }
export interface ProjectFromQuoteInput {
  quote_id: string
  quote_number: string
  customer_id?: string
  name: string
  start_date: string
  end_date: string
  start_at?: string
  end_at?: string
  contact_name: string
  contact_email: string
  venue_name: string
  venue_address: string
  positions: QuotePosition[]
}

export interface CreatedReservation { reservation_id: string; equipment_id: string; quantity: number }

export interface MaterialShortage {
  /** Offener Bedarf im neuen Projekt; null, wenn nichts angelegt werden konnte. */
  reservation_id: string | null
  equipment_id: string
  equipment_name: string
  quantity: number
  start_date: string
  end_date: string
  starts_at?: string | null
  ends_at?: string | null
  available: number | null
  missing: number | null
  reason: 'not_available' | 'not_found' | 'rejected'
  message: string
}

/** Ergebnis beim Anlegen eines Projekts aus einer Vorlage oder einem Angebot. */
export interface ProjectCreation {
  project: ProjectRef
  created: boolean
  reservations: CreatedReservation[]
  shortages: MaterialShortage[]
  packlists: { id: string; name: string; items: number; skipped: number }[]
  unmatched_positions: { description: string; quantity: number; unit: string }[]
}

export interface ProjectChecklistItem { text: string; done: boolean }
export interface ProjectChecklist { items: ProjectChecklistItem[]; revision: number }
