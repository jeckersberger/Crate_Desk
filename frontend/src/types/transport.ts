export type VehicleType = 'van' | 'truck' | 'car' | 'trailer'
export type VehicleStatus = 'available' | 'in_use' | 'maintenance' | 'retired'
/** "in_use" ergibt sich aus laufenden Touren und kann nicht von Hand gesetzt werden. */
export type SettableVehicleStatus = Exclude<VehicleStatus, 'in_use'>
export type TourStatus = 'planned' | 'loading' | 'in_transit' | 'delivered' | 'completed' | 'cancelled'
export type TourType = 'delivery' | 'pickup' | 'transfer'
export type CostType = 'fuel' | 'toll' | 'parking' | 'rental' | 'driver' | 'other'

export const VEHICLE_TYPE_LABELS: Record<VehicleType, string> = {
  van: 'Transporter', truck: 'LKW', car: 'PKW', trailer: 'Anhänger',
}
export const TOUR_TYPE_LABELS: Record<TourType, string> = {
  delivery: 'Anlieferung', pickup: 'Abholung', transfer: 'Umlagerung',
}
export const COST_TYPE_LABELS: Record<CostType, string> = {
  fuel: 'Kraftstoff', toll: 'Maut', parking: 'Parken', rental: 'Mietfahrzeug', driver: 'Fahrer', other: 'Sonstiges',
}
export const FUEL_LABELS: Record<string, string> = {
  diesel: 'Diesel', petrol: 'Benzin', electric: 'Elektro', hybrid: 'Hybrid', gas: 'Gas', none: 'Kein Antrieb',
}
export const LICENSE_CLASSES = ['B', 'B96', 'BE', 'C1', 'C1E', 'C', 'CE']

/** Eingabedaten eines Fahrzeugs; null bedeutet "nicht hinterlegt". Lademaße in Metern. */
export interface VehicleInput {
  name: string
  license_plate: string
  type: VehicleType
  payload_kg: number | null
  volume_m3: number | null
  loading_length_m: number | null
  loading_width_m: number | null
  loading_height_m: number | null
  license_class: string
  fuel_type: string
  odometer_km: number | null
  hu_due_date: string | null
  uvv_due_date: string | null
  /** Preis je km für den Kunden, Vorschlag für neue Touren. */
  km_rate_cents: number | null
  notes: string
}

export interface Vehicle extends VehicleInput {
  id: string
  status: VehicleStatus
  /** Höchster bekannter Stand aus Fahrzeugdaten und Touren. */
  current_odometer_km: number | null
}

/** Strecke in einer Richtung und Preis für den Kunden. */
export interface TourPricing {
  distance_km: number | null
  round_trip: boolean
  route_minutes: number | null
  km_rate_cents: number | null
  billable: boolean
}

export interface TourInput extends TourPricing {
  type: TourType
  project_id: string | null
  vehicle_id: string | null
  driver_id: string | null
  departure_at: string | null
  arrival_at: string | null
  pickup_address: string
  delivery_address: string
  notes: string
}

export interface Tour extends TourInput {
  id: string
  status: TourStatus
  km_start: number | null
  km_end: number | null
  completed_at: string | null
  item_count: number
  loaded_weight_kg: number
  loaded_volume_m3: number
  /** Eigene Kosten, nur intern. */
  total_cost_cents: number
  /** Vom Dienst berechnet; null, wenn nichts zu berechnen ist. */
  billed_km: number | null
  charge_cents: number | null
  has_delivery_proof: boolean
  /** Benutzerkonto des Fahrers beim letzten Speichern der Tour. */
  driver_user_id: string | null
}

export interface TourPage { items: Tour[]; page: number; perPage: number; total: number }

export interface TourFilter {
  status?: TourStatus | 'open' | ''
  project_id?: string
  vehicle_id?: string
  /** Nur Touren, deren Fahrer das angemeldete Konto ist. */
  mine?: boolean
}

/** Gewicht und Volumen je Stück; null bedeutet "nicht bekannt". */
export interface TourItemInput { quantity: number; weight_kg: number | null; volume_m3: number | null }
export interface TourItem extends TourItemInput {
  id: string
  equipment_id: string
  equipment_name: string
  notes: string
}

/** Bedarf aus den Packlisten eines Projekts, je Gerät zusammengefasst. */
export interface PackingPlan {
  packlists: number
  /** Positionen aus dem Altbestand, deren Mengen im Lager noch nicht abgeglichen sind. */
  unconfirmed: number
  quantities: Map<string, number>
}

export interface PackingImport {
  packlists: number
  positions: number
  unconfirmed: number
  added: TourItem[]
  /** Anzahl der Positionen, die schon vorher auf dieser Tour standen. */
  existing: number
  /** Bereits geladene Geräte, deren Menge vom noch offenen Bedarf abweicht. */
  differing: { name: string; planned: number; elsewhere: number; loaded: number }[]
  /** Mengen, die andere Touren desselben Projekts und derselben Richtung schon tragen. */
  elsewhere: { name: string; planned: number; loaded: number; remaining: number }[]
  /** Kennungen von Geräten der Packliste, die es im Bestand nicht mehr gibt. */
  missing: string[]
}

export interface DeliveryInput {
  recipient_name: string
  delivered_at: string
  notes: string
  /** PNG als Daten-URL aus dem Zeichenfeld. */
  signature: string
  km_start?: number
  km_end?: number
}

export interface DeliveryProof {
  recipient_name: string
  delivered_at: string
  notes: string
  signature: string
  signature_sha256: string
  recorded_by_email: string
  created_at: string
}

export interface TourCost { id: string; cost_type: CostType; amount_cents: number; notes: string; created_at: string }

export interface TourEvent {
  id: string
  kind: 'created' | 'status' | 'mileage' | 'note' | 'proof'
  from_status: string
  to_status: string
  note: string
  actor_email: string
  created_at: string
}

export interface TourCapacity {
  payload_kg: number
  volume_m3: number
  used_kg: number
  used_m3: number
  fits_weight: boolean
  fits_volume: boolean
  items_without_weight: number
  items_without_volume: number
}

export interface TourSummary { open_orders: number; completed_orders: number; km_driven: number; cost_cents: number }

export interface Driver { id: string; name: string; role: string; is_active: boolean; user_id: string | null }

export interface ProjectChoice { id: string; name: string; status: string }

export interface EquipmentChoice {
  id: string
  name: string
  code: string
  weight_kg: number | null
  volume_m3: number | null
}
