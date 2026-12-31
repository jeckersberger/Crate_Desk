export const PROJECT_STATUS_LABELS = {
  inquiry: 'Anfrage',
  offer_sent: 'Angebot versendet',
  confirmed: 'Bestätigt',
  in_preparation: 'In Vorbereitung',
  active: 'Aktiv',
  completed: 'Abgeschlossen',
  invoiced: 'Abgerechnet',
  archived: 'Archiviert',
  cancelled: 'Storniert',
} as const

export type ProjectStatus = keyof typeof PROJECT_STATUS_LABELS

export const PROJECT_STATUS_OPTIONS = (Object.keys(PROJECT_STATUS_LABELS) as ProjectStatus[])
  .map(value => ({ value, label: PROJECT_STATUS_LABELS[value] }))

/** Erlaubte Statuswechsel; der Projektdienst prüft dieselben Regeln. */
const PROJECT_STATUS_TRANSITIONS: Record<ProjectStatus, ProjectStatus[]> = {
  inquiry: ['offer_sent', 'cancelled'],
  offer_sent: ['confirmed', 'cancelled'],
  confirmed: ['in_preparation', 'cancelled'],
  in_preparation: ['active', 'cancelled'],
  active: ['completed', 'cancelled'],
  completed: ['invoiced', 'active', 'cancelled'],
  invoiced: ['archived', 'cancelled'],
  archived: [],
  cancelled: [],
}
export const nextProjectStatuses = (status: ProjectStatus) => PROJECT_STATUS_OPTIONS
  .filter(option => option.value === status || (PROJECT_STATUS_TRANSITIONS[status] ?? []).includes(option.value))

export interface Project {
  id: string
  name: string
  project_number?: string
  description?: string
  customer_id?: string | null
  contact_name?: string
  contact_email?: string
  contact_phone?: string
  venue_name?: string
  venue_address?: string
  /** Anzeigename und E-Mail des Auftraggebers; ergänzt die Projektseite aus Kunde und Ansprechpartner. */
  client_name?: string
  client_email?: string
  status: ProjectStatus
  start_date: string
  end_date: string
  setup_date?: string
  teardown_date?: string
  /** Uhrzeiten sind freiwillig; ohne sie gilt der ganze Tag. */
  start_at?: string | null
  end_at?: string | null
  setup_at?: string | null
  teardown_at?: string | null
  /** Belegung des Materials vom Aufbau bis zum Abbau, das Ende zählt nicht mit. */
  occupied_from?: string | null
  occupied_until?: string | null
  color?: string
  /** Euro; der Dienst speichert Cent. */
  budget?: number
  currency?: string
  notes?: string
  created_at: string
  updated_at: string
}

export interface ProjectPackItem {
  id: string
  project_id: string
  equipment_id: string
  equipment_name?: string
  quantity: number
  packed: boolean
  checked_out: boolean
  returned: boolean
}

export interface ProjectCrew {
  id: string
  project_id: string
  crew_member_id: string
  crew_member_name?: string
  role: string
  hours?: number
}

/** Schreibformat des Projektdienstes: Budget in Cent, Datumsfelder YYYY-MM-DD, leer löscht den Wert. */
export interface ProjectInput {
  name: string
  project_number: string
  description: string
  customer_id: string | null
  contact_name: string
  contact_email: string
  contact_phone: string
  venue_name: string
  venue_address: string
  start_date: string
  end_date: string
  setup_date: string
  teardown_date: string
  /** Zeitpunkt mit Uhrzeit, leer für den ganzen Tag. */
  start_at: string
  end_at: string
  setup_at: string
  teardown_at: string
  color: string
  budget: number
  notes?: string
  status?: ProjectStatus
}

export interface ProjectListResponse {
  data: Project[]
  total: number
  page: number
  limit: number
}
