/** Vorlagen für Belege, wie services/invoice sie speichert (internal/domain/layout.go). */
export interface LayoutStyle {
  logo_position: string
  /** Millimeter */
  logo_width: number
  accent_color: string
  font: string
  font_size: number
  /** Adressfenster nach DIN 5008, Form A oder B */
  window: string
  table_header: string
  row_lines: boolean
  row_stripes: boolean
  /** Pflichtangabe → Platz */
  blocks: Record<string, string>
  footer: string[]
}
export interface LayoutColumn { key: string; label: string; width: number; visible: boolean }
export interface LayoutText { enabled: boolean; title: string; text: string; position: string }
export interface LayoutContact { mode: string; name: string; phone: string; email: string }
export interface LayoutContent {
  columns: LayoutColumn[]
  options: Record<string, boolean>
  intro: string
  closing: string
  payment_terms: string
  texts: LayoutText[]
  contact: LayoutContact
}
export interface LayoutDocument { style: LayoutStyle | null; content: LayoutContent }
export interface LayoutSettings {
  style: LayoutStyle
  documents: Record<string, LayoutDocument>
  /** Sprache → eigener deutscher Text → Übersetzung */
  translations?: Record<string, Record<string, string>>
}

export interface LayoutChoice { key: string; label: string; hint?: string; reason?: string }
export interface LayoutRules {
  documents: (LayoutChoice & { columns: LayoutChoice[]; options: LayoutChoice[]; always: LayoutChoice[] })[]
  blocks: (LayoutChoice & { slots: string[] })[]
  slots: LayoutChoice[]
  fonts: LayoutChoice[]
  placeholders: LayoutChoice[]
  positions: LayoutChoice[]
  /** Sprachen der Belege, Deutsch zuerst; `wording` übersetzt die Texte von CrateDesk. */
  languages: LayoutChoice[]
  wording: Record<string, Record<string, string>>
  max_texts: number
  max_text: number
  max_footer: number
}
export interface LayoutView { revision: number; updated_at: string | null; settings: LayoutSettings; defaults: LayoutSettings; rules: LayoutRules }

export const BUSINESS_DOCUMENT_LABELS = { order_confirmation: 'Auftragsbestätigung', delivery_note: 'Lieferschein', return_note: 'Rückgabeschein' } as const
export type BusinessDocumentKind = keyof typeof BUSINESS_DOCUMENT_LABELS
export interface BusinessDocument { id: string; kind: BusinessDocumentKind; number: string; document_date: string; customer_name: string; created_at: string; /** Zu Angeboten ist der Versand möglich. */ quote_id?: string; sent_at?: string; sent_to?: string }
export interface BusinessDocumentInput { kind: BusinessDocumentKind; quote_id?: string; project_id?: string; packlist_id?: string; language?: string; request_id: string }
