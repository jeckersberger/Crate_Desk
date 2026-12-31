export const partnerStatusLabels = { active: 'Aktiv', inactive: 'Inaktiv', blocked: 'Gesperrt' }
export type PartnerStatus = keyof typeof partnerStatusLabels

export interface PartnerInput {
  partner_name: string
  contact_name: string
  email: string
  phone: string
  address: string
  partner_url: string
  status: PartnerStatus
  notes: string
}

/** Partnerfirma als Kontaktdatensatz; eine Verbindung zu deren System steht in federationConnection.ts. */
export interface Partner extends PartnerInput {
  id: string
}

export const subRentalStatusLabels = {
  pending: 'Offen',
  approved: 'Bestätigt',
  received: 'Erhalten',
  returned: 'Zurückgegeben',
  rejected: 'Abgesagt',
  canceled: 'Storniert',
}
export type SubRentalStatus = keyof typeof subRentalStatusLabels

export interface SubRentalInput {
  partner_id: string
  item_description: string
  quantity: number
  /** Eigenes Gerät, das die Zumietung ergänzt; null bei freiem Material. */
  equipment_id: string | null
  project_id: string | null
  /** Kalendertage JJJJ-MM-TT. */
  start_date: string
  end_date: string
  /** Gesamtpreis in Cent, null = Preis offen. */
  total_cost: number | null
  notes: string
}

export interface SubRentalEvent {
  id: string
  from_status: SubRentalStatus | ''
  to_status: SubRentalStatus
  note: string
  actor_name: string
  created_at: string
}

export interface SubRental extends Omit<SubRentalInput, 'partner_id'> {
  id: string
  partner_id: string | null
  partner_name: string
  project_name: string
  status: SubRentalStatus
  revision: number
  /** Nur in der Einzelansicht gefüllt. */
  events: SubRentalEvent[]
}
