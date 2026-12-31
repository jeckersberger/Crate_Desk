import axios from 'axios'
import { api } from './api'
import { captureAuthSession } from './authSession'
import { equipmentPageTransform } from './equipmentPagination'
import { canManageStock } from './equipmentStock'
import { decimalToInteger, object, parseEquipment, parseEquipmentPage } from './equipmentWire'
import { parsePackItem, parsePacklist, unwrapPacking } from './packingTypes'
import { readProjectPage } from './projectReads'
import type { Equipment } from '../types/equipment'
import type {
  CostType, DeliveryInput, DeliveryProof, Driver, EquipmentChoice, PackingImport, PackingPlan, ProjectChoice, SettableVehicleStatus, Tour, TourCapacity, TourCost, TourEvent, TourFilter,
  TourInput, TourItem, TourItemInput, TourPage, TourPricing, TourStatus, TourSummary, TourType, Vehicle, VehicleInput, VehicleStatus, VehicleType,
} from '../types/transport'

type Row = Record<string, unknown>
const VEHICLES = '/api/v1/vehicles'
const ORDERS = '/api/v1/transport-orders'

/** Schreibrechte wie im Dienst: Administratoren und Manager. */
export const canManageTransport = canManageStock

export function transportError(error: unknown): string {
  if (axios.isAxiosError(error)) {
    const body: unknown = error.response?.data
    if (!error.response) return 'Der Server ist nicht erreichbar. Bitte Verbindung prüfen und erneut versuchen.'
    if (error.response.status === 403) return 'Dafür fehlt die Berechtigung.'
    // Bei Serverfehlern enthält die Antwort nur technische Texte.
    const known = object(body) && object(body.error) && typeof body.error.message === 'string' ? body.error : null
    if (known && (error.response.status < 500 || ['CREW_UNAVAILABLE', 'AUTH_UNAVAILABLE', 'ROUTE_UNAVAILABLE'].includes(String(known.code)))) return String(known.message)
    return 'Der Server hat die Anfrage nicht verarbeitet. Bitte später erneut versuchen.'
  }
  return error instanceof Error ? error.message : 'Unbekannter Fehler'
}

// --- Antworten prüfen -------------------------------------------------------

function row(value: unknown, what: string): Row {
  if (!object(value) || typeof value.id !== 'string' || !value.id) throw new Error(`Ungültige Serverantwort: ${what}.`)
  const tenant = captureAuthSession().tenantId
  if (tenant && typeof value.tenant_id === 'string' && value.tenant_id !== tenant) throw new Error(`Serverantwort gehört zu einem anderen Mandanten: ${what}.`)
  return value
}
function list<T>(value: unknown, what: string, parse: (value: unknown) => T): T[] {
  if (!Array.isArray(value)) throw new Error(`Unvollständige Serverantwort: ${what}.`)
  return value.map(parse)
}
function number(value: unknown, field: string): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0) throw new Error(`Ungültiger Wert in der Serverantwort: ${field}.`)
  return value
}
const optional = (value: unknown, field: string) => value == null ? null : number(value, field)
const text = (value: unknown) => typeof value === 'string' ? value : ''
const nullableText = (value: unknown) => text(value) || null
function oneOf<T extends string>(value: unknown, allowed: readonly T[], field: string): T {
  if (!allowed.includes(value as T)) throw new Error(`Unbekannter Wert in der Serverantwort: ${field}.`)
  return value as T
}
const TOUR_STATUSES: readonly TourStatus[] = ['planned', 'loading', 'in_transit', 'delivered', 'completed', 'cancelled']
const VEHICLE_STATUSES: readonly VehicleStatus[] = ['available', 'in_use', 'maintenance', 'retired']
const VEHICLE_TYPES: readonly VehicleType[] = ['van', 'truck', 'car', 'trailer']
const TOUR_TYPES: readonly TourType[] = ['delivery', 'pickup', 'transfer']
const COST_TYPES: readonly CostType[] = ['fuel', 'toll', 'parking', 'rental', 'driver', 'other']

// --- Umrechnung zwischen Dienst und Anzeige: nur hier --------------------------

const metres = (cm: unknown, field: string) => { const value = optional(cm, field); return value === null ? null : value / 100 }
const centimetres = (m: number | null) => m === null ? undefined : Math.round(m * 100)

function parseVehicle(value: unknown): Vehicle {
  const v = row(value, 'Fahrzeug')
  return {
    km_rate_cents: optional(v.km_rate_cents, 'Preis je km'),
    id: v.id as string, name: text(v.name), license_plate: text(v.license_plate),
    // Frühere Versionen des Dienstes nahmen beliebige Typen an.
    type: VEHICLE_TYPES.includes(v.type as VehicleType) ? v.type as VehicleType : 'van',
    payload_kg: number(v.payload_kg, 'Nutzlast') || null, volume_m3: number(v.volume_m3, 'Volumen') || null,
    loading_length_m: metres(v.loading_length_cm, 'Ladelänge'), loading_width_m: metres(v.loading_width_cm, 'Ladebreite'),
    loading_height_m: metres(v.loading_height_cm, 'Ladehöhe'),
    license_class: text(v.license_class), fuel_type: text(v.fuel_type),
    odometer_km: optional(v.odometer_km, 'Kilometerstand'), current_odometer_km: optional(v.current_odometer_km, 'Kilometerstand'),
    hu_due_date: nullableText(v.hu_due_date), uvv_due_date: nullableText(v.uvv_due_date),
    status: oneOf(v.status, VEHICLE_STATUSES, 'Fahrzeugstatus'), notes: text(v.notes),
  }
}

/** Fehlende Angaben werden bei Nutzlast und Volumen als 0 gesendet, sonst weggelassen und damit gelöscht. */
function vehicleBody(input: VehicleInput) {
  return {
    name: input.name.trim(), license_plate: input.license_plate.trim(), type: input.type,
    payload_kg: input.payload_kg ?? 0, volume_m3: input.volume_m3 ?? 0,
    loading_length_cm: centimetres(input.loading_length_m), loading_width_cm: centimetres(input.loading_width_m),
    loading_height_cm: centimetres(input.loading_height_m),
    license_class: input.license_class || undefined, fuel_type: input.fuel_type || undefined,
    odometer_km: input.odometer_km ?? undefined, hu_due_date: input.hu_due_date || undefined,
    uvv_due_date: input.uvv_due_date || undefined, km_rate_cents: input.km_rate_cents ?? undefined, notes: input.notes.trim() || undefined,
  }
}

function parseTour(value: unknown): Tour {
  const t = row(value, 'Tour')
  return {
    id: t.id as string, type: oneOf(t.type, TOUR_TYPES, 'Tourart'), status: oneOf(t.status, TOUR_STATUSES, 'Tourstatus'),
    project_id: nullableText(t.project_id), vehicle_id: nullableText(t.vehicle_id), driver_id: nullableText(t.driver_id),
    departure_at: nullableText(t.scheduled_at), arrival_at: nullableText(t.arrival_at),
    pickup_address: text(t.pickup_address), delivery_address: text(t.delivery_address), notes: text(t.notes),
    km_start: optional(t.km_start, 'Startkilometer'), km_end: optional(t.km_end, 'Endkilometer'),
    completed_at: nullableText(t.completed_at), item_count: number(t.item_count, 'Positionen'),
    loaded_weight_kg: number(t.loaded_weight_kg, 'Ladungsgewicht'), loaded_volume_m3: number(t.loaded_volume_m3, 'Ladungsvolumen'),
    total_cost_cents: number(t.total_cost_cents, 'Kosten'), has_delivery_proof: t.has_delivery_proof === true,
    driver_user_id: nullableText(t.driver_user_id),
    distance_km: optional(t.distance_km, 'Strecke'), round_trip: t.round_trip !== false, route_minutes: optional(t.route_minutes, 'Fahrzeit'),
    km_rate_cents: optional(t.km_rate_cents, 'Preis je km'), billable: t.billable !== false,
    billed_km: optional(t.billed_km, 'Kilometer'), charge_cents: optional(t.charge_cents, 'Fahrtpreis'),
  }
}

const pricingBody = (input: TourPricing) => ({
  distance_km: input.distance_km ?? undefined, round_trip: input.round_trip, route_minutes: input.route_minutes ?? undefined,
  km_rate_cents: input.km_rate_cents ?? undefined, billable: input.billable,
})

function tourBody(input: TourInput) {
  if (!input.departure_at || !input.arrival_at) throw new Error('Abfahrt und Ankunft sind erforderlich.')
  return {
    type: input.type, project_id: input.project_id || undefined, vehicle_id: input.vehicle_id || undefined,
    driver_id: input.driver_id || undefined, scheduled_at: input.departure_at, arrival_at: input.arrival_at,
    pickup_address: input.pickup_address.trim() || undefined, delivery_address: input.delivery_address.trim() || undefined,
    notes: input.notes.trim() || undefined, ...pricingBody(input),
  }
}

function parseItem(value: unknown): TourItem {
  const i = row(value, 'Ladung')
  return {
    id: i.id as string, equipment_id: text(i.equipment_id), equipment_name: text(i.equipment_name),
    quantity: number(i.quantity, 'Menge'), weight_kg: optional(i.weight_kg, 'Gewicht'), volume_m3: optional(i.volume_m3, 'Volumen'), notes: text(i.notes),
  }
}
const itemBody = (input: TourItemInput) => ({
  quantity: input.quantity, weight_kg: input.weight_kg ?? undefined, volume_m3: input.volume_m3 ?? undefined,
})

function parseCost(value: unknown): TourCost {
  const c = row(value, 'Kosten')
  return {
    id: c.id as string, cost_type: COST_TYPES.includes(c.cost_type as CostType) ? c.cost_type as CostType : 'other',
    amount_cents: number(c.amount_cents, 'Betrag'), notes: text(c.notes), created_at: text(c.created_at),
  }
}

function parseEvent(value: unknown): TourEvent {
  const e = row(value, 'Fahrtprotokoll')
  return {
    id: e.id as string, kind: oneOf(e.kind, ['created', 'status', 'mileage', 'note', 'proof'] as const, 'Protokollart'),
    from_status: text(e.from_status), to_status: text(e.to_status), note: text(e.note),
    actor_email: text(e.actor_email), created_at: text(e.created_at),
  }
}

function parseCapacity(value: unknown): TourCapacity {
  if (!object(value) || typeof value.fits_weight !== 'boolean' || typeof value.fits_volume !== 'boolean') throw new Error('Ungültige Serverantwort: Kapazität.')
  return {
    payload_kg: number(value.payload_kg, 'Nutzlast'), volume_m3: number(value.volume_m3, 'Volumen'),
    used_kg: number(value.used_kg, 'Gewicht'), used_m3: number(value.used_m3, 'Volumen'),
    fits_weight: value.fits_weight, fits_volume: value.fits_volume,
    items_without_weight: number(value.items_without_weight, 'Positionen'), items_without_volume: number(value.items_without_volume, 'Positionen'),
  }
}

const PNG_URL = 'data:image/png;base64,'

function parseProof(value: unknown): DeliveryProof {
  const p = row(value, 'Liefernachweis')
  const signature = text(p.signature_png)
  if (!text(p.recipient_name) || !text(p.delivered_at) || !/^[A-Za-z0-9+/]+={0,2}$/.test(signature)) throw new Error('Ungültige Serverantwort: Liefernachweis.')
  return {
    recipient_name: text(p.recipient_name), delivered_at: text(p.delivered_at), notes: text(p.notes), signature: PNG_URL + signature,
    signature_sha256: text(p.signature_sha256), recorded_by_email: text(p.recorded_by_email), created_at: text(p.created_at),
  }
}
function deliveryBody({ signature, ...input }: DeliveryInput) {
  if (!signature.startsWith(PNG_URL)) throw new Error('Die Unterschrift fehlt.')
  return { ...input, recipient_name: input.recipient_name.trim(), notes: input.notes.trim() || undefined, signature: signature.slice(PNG_URL.length) }
}

function equipmentChoice(item: Equipment): EquipmentChoice {
  const { length, width, height } = item.dimensions ?? {}
  return {
    id: item.id, name: item.name, code: item.barcode || item.sku || item.serial_number || '',
    weight_kg: item.weight ?? null,
    // Maße in cm, Volumen in m³ auf Liter genau.
    volume_m3: length && width && height ? Math.round(length * width * height / 1000) / 1000 : null,
  }
}

/** Wert für <input type="datetime-local"> in der Zeitzone des Geräts. */
export function toLocalInput(iso: string | null): string {
  if (!iso) return ''
  const date = new Date(iso)
  const pad = (n: number) => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}
export function fromLocalInput(value: string): string | null {
  const date = new Date(value)
  return value && Number.isFinite(date.getTime()) ? date.toISOString() : null
}

/** Euro-Eingabe mit Komma oder Punkt ohne Gleitkommarechnung in Cent. */
export const euroToCents = (value: string) => decimalToInteger(value.trim().replace(',', '.'), 2, 'Betrag')

/** True, wenn die Tour das Fahrzeug im Zeitraum belegt. Verbindlich prüft der Dienst beim Speichern. */
export function overlaps(tour: Tour, from: string, to: string): boolean {
  if (!tour.departure_at) return false
  const end = tour.arrival_at ?? tour.departure_at
  return Date.parse(tour.departure_at) < Date.parse(to) && Date.parse(end) > Date.parse(from)
}

// --- Aufrufe ------------------------------------------------------------------

const jsonTransforms = axios.defaults.transformResponse
// Seitenangaben bleiben erhalten; der gemeinsame Client würde nur "data" liefern.
const keepMeta = [
  ...(Array.isArray(jsonTransforms) ? jsonTransforms : jsonTransforms ? [jsonTransforms] : []),
  (value: unknown) => object(value) && !value.error ? { data: value.data, meta: value.meta } : value,
]

async function tourPage(filter: TourFilter, page: number, perPage: number, signal?: AbortSignal): Promise<TourPage> {
  const params = {
    page, per_page: perPage, status: filter.status || undefined, project_id: filter.project_id, vehicle_id: filter.vehicle_id,
    driver: filter.mine ? 'me' : undefined,
    sort: filter.status === 'open' ? 'asc' : undefined,
  }
  const body: unknown = (await api.get(ORDERS, { params, signal, transformResponse: keepMeta })).data
  if (!object(body) || !object(body.meta)) throw new Error('Unvollständige Serverantwort: Touren.')
  // Der Dienst lässt total weg, wenn es 0 ist.
  return { items: list(body.data, 'Touren', parseTour), page, perPage, total: number(body.meta.total ?? 0, 'Anzahl') }
}

const order = (id: string, suffix = '') => `${ORDERS}/${encodeURIComponent(id)}${suffix}`
const vehicle = (id: string, suffix = '') => `${VEHICLES}/${encodeURIComponent(id)}${suffix}`

/** Liest die Packlisten nur; Stornierte, entfernte und zurückgegebene Positionen werden nicht transportiert. */
async function packingPlan(projectId: string): Promise<PackingPlan> {
  const packlists = list(unwrapPacking((await api.get('/api/v1/packlists', { params: { project_id: projectId } })).data), 'Packlisten', value => parsePacklist(value, projectId))
  const plan: PackingPlan = { packlists: packlists.length, unconfirmed: 0, quantities: new Map() }
  for (const { id } of packlists) {
    const items = list(unwrapPacking((await api.get(`/api/v1/packlists/${id}/items`)).data), 'Packpositionen', value => parsePackItem(value, id))
    for (const item of items) {
      if (!item.quantity_planned || ['cancelled', 'removed', 'returned'].includes(item.status)) continue
      if (item.reconciliation_required) plan.unconfirmed++
      plan.quantities.set(item.equipment_id, (plan.quantities.get(item.equipment_id) ?? 0) + item.quantity_planned)
    }
  }
  return plan
}

/** null, wenn es das Gerät nicht mehr gibt. Jeder andere Fehler bricht die Übernahme ab. */
async function readEquipment(id: string): Promise<EquipmentChoice | null> {
  try {
    return equipmentChoice(parseEquipment((await api.get(`/api/v1/equipment/${encodeURIComponent(id)}`)).data))
  } catch (error) {
    if (axios.isAxiosError(error) && error.response?.status === 404) return null
    throw error
  }
}

/** Übergibt den Bedarf der Packlisten. Dubletten und die Ladung anderer Touren des Projekts zieht der Dienst ab. */
async function importPacklist(tourId: string, projectId: string): Promise<PackingImport> {
  const [plan, loaded] = await Promise.all([packingPlan(projectId), transportApi.listItems(tourId)])
  const result: PackingImport = { packlists: plan.packlists, positions: plan.quantities.size, unconfirmed: plan.unconfirmed, added: [], existing: 0, differing: [], elsewhere: [], missing: [] }
  const present = new Set(loaded.map(item => item.equipment_id))
  const open = [...plan.quantities.keys()].filter(id => !present.has(id))
  const body: Row[] = loaded.filter(item => plan.quantities.has(item.equipment_id))
    .map(item => ({ equipment_id: item.equipment_id, equipment_name: item.equipment_name, ...itemBody({ ...item, quantity: plan.quantities.get(item.equipment_id)! }) }))
  // Höchstens acht Geräte gleichzeitig abfragen.
  for (let start = 0; start < open.length; start += 8) {
    const ids = open.slice(start, start + 8)
    const equipment = await Promise.all(ids.map(readEquipment))
    equipment.forEach((choice, index) => {
      if (!choice) { result.missing.push(ids[index]); return }
      body.push({ equipment_id: choice.id, equipment_name: choice.name, ...itemBody({ quantity: plan.quantities.get(ids[index])!, weight_kg: choice.weight_kg, volume_m3: choice.volume_m3 }) })
    })
  }
  // Der Dienst nimmt je Aufruf höchstens 500 Positionen an.
  for (let start = 0; start < body.length; start += 500) {
    const reply: unknown = (await api.post(order(tourId, '/items/import'), { items: body.slice(start, start + 500) })).data
    if (!object(reply)) throw new Error('Ungültige Serverantwort: Übernahme der Packliste.')
    result.added.push(...list(reply.added, 'Ladung', parseItem))
    const elsewhere = new Map(list(reply.elsewhere, 'Ladung anderer Touren', value => {
      if (!object(value)) throw new Error('Ungültige Serverantwort: Ladung anderer Touren.')
      const entry = { name: text(value.equipment_name) || 'Gerät ohne Namen', planned: number(value.wanted, 'Menge'), loaded: number(value.loaded, 'Menge'), remaining: number(value.remaining, 'Menge') }
      return [text(value.equipment_id), entry] as const
    }))
    result.elsewhere.push(...elsewhere.values())
    for (const item of list(reply.existing, 'Ladung', parseItem)) {
      result.existing++
      const planned = plan.quantities.get(item.equipment_id) ?? 0, other = elsewhere.get(item.equipment_id)
      if (item.quantity !== (other?.remaining ?? planned)) result.differing.push({ name: item.equipment_name || 'Gerät ohne Namen', planned, elsewhere: other?.loaded ?? 0, loaded: item.quantity })
    }
  }
  return result
}

export const transportApi = {
  listVehicles: async (signal?: AbortSignal) => list((await api.get(VEHICLES, { signal })).data, 'Fahrzeuge', parseVehicle),
  getVehicle: async (id: string) => parseVehicle((await api.get(vehicle(id))).data),
  createVehicle: async (input: VehicleInput) => parseVehicle((await api.post(VEHICLES, vehicleBody(input))).data),
  updateVehicle: async (id: string, input: VehicleInput) => parseVehicle((await api.put(vehicle(id), vehicleBody(input))).data),
  setVehicleStatus: async (id: string, status: SettableVehicleStatus) => parseVehicle((await api.patch(vehicle(id, '/status'), { status })).data),
  deleteVehicle: async (id: string) => { await api.delete(vehicle(id)) },

  listTours: tourPage,
  /** Alle offenen Touren, frühste Abfahrt zuerst. */
  listOpenTours: async (signal?: AbortSignal) => {
    const tours = new Map<string, Tour>()
    for (let page = 1; ; page++) {
      const result = await tourPage({ status: 'open' }, page, 100, signal)
      result.items.forEach(tour => tours.set(tour.id, tour))
      if (page * 100 >= result.total || !result.items.length) return [...tours.values()]
    }
  },
  getTour: async (id: string) => parseTour((await api.get(order(id))).data),
  createTour: async (input: TourInput) => parseTour((await api.post(ORDERS, tourBody(input))).data),
  updateTour: async (id: string, input: TourInput) => parseTour((await api.put(order(id), tourBody(input))).data),
  /** Strecke und Preis bleiben auch nach der Abfahrt änderbar. */
  setPricing: async (id: string, input: TourPricing) => parseTour((await api.patch(order(id, '/pricing'), pricingBody(input))).data),
  setTourStatus: async (id: string, status: TourStatus, details: { km_start?: number; km_end?: number; note?: string } = {}) =>
    parseTour((await api.patch(order(id, '/status'), { status, ...details })).data),
  correctMileage: async (id: string, km: { km_start?: number; km_end?: number }) => parseTour((await api.patch(order(id, '/mileage'), km)).data),
  summary: async (from: Date, to: Date): Promise<TourSummary> => {
    const value: unknown = (await api.get(`${ORDERS}/summary`, { params: { from: from.toISOString(), to: to.toISOString() } })).data
    if (!object(value)) throw new Error('Ungültige Serverantwort: Übersicht.')
    return {
      open_orders: number(value.open_orders, 'Touren'), completed_orders: number(value.completed_orders, 'Touren'),
      km_driven: number(value.km_driven, 'Kilometer'), cost_cents: number(value.cost_cents, 'Kosten'),
    }
  },

  capacity: async (id: string) => parseCapacity((await api.post(order(id, '/capacity-check'))).data),
  listItems: async (id: string) => list((await api.get(order(id, '/items'))).data, 'Ladung', parseItem),
  addItem: async (id: string, equipment: Pick<EquipmentChoice, 'id' | 'name'>, input: TourItemInput) =>
    parseItem((await api.post(order(id, '/items'), { equipment_id: equipment.id, equipment_name: equipment.name, ...itemBody(input) })).data),
  updateItem: async (id: string, item: TourItem, input: TourItemInput) =>
    parseItem((await api.put(order(id, `/items/${encodeURIComponent(item.id)}`), { ...itemBody(input), notes: item.notes || undefined })).data),
  removeItem: async (id: string, itemId: string) => { await api.delete(order(id, `/items/${encodeURIComponent(itemId)}`)) },

  listCosts: async (id: string) => list((await api.get(order(id, '/costs'))).data, 'Kosten', parseCost),
  addCost: async (id: string, input: { cost_type: CostType; amount_cents: number; notes: string }) =>
    parseCost((await api.post(order(id, '/costs'), { ...input, notes: input.notes.trim() || undefined })).data),
  removeCost: async (id: string, costId: string) => { await api.delete(order(id, `/costs/${encodeURIComponent(costId)}`)) },

  listEvents: async (id: string) => list((await api.get(order(id, '/events'))).data, 'Fahrtprotokoll', parseEvent),
  addNote: async (id: string, note: string) => list((await api.post(order(id, '/events'), { note: note.trim() })).data, 'Fahrtprotokoll', parseEvent),

  /** Fahrer sind Mitglieder des Crew-Dienstes; Personen mit der Rolle Fahrer stehen zuerst. */
  listDrivers: async (signal?: AbortSignal): Promise<Driver[]> =>
    list((await api.get('/api/v1/crew', { signal })).data, 'Crew', value => {
      const c = row(value, 'Crew-Mitglied')
      return { id: c.id as string, name: `${text(c.first_name)} ${text(c.last_name)}`.trim(), role: text(c.role), is_active: c.is_active !== false, user_id: c.is_active !== false ? nullableText(c.user_id) : null }
    }).sort((a, b) => Number(b.role === 'driver') - Number(a.role === 'driver') || a.name.localeCompare(b.name, 'de')),

  listProjects: async (signal?: AbortSignal): Promise<ProjectChoice[]> =>
    (await readProjectPage(api, 1, 1000, { signal })).items.map(({ id, name, status }) => ({ id, name, status })),

  searchEquipment: async (search: string, signal?: AbortSignal): Promise<EquipmentChoice[]> => {
    const page = parseEquipmentPage((await api.get('/api/v1/equipment', {
      params: { search: search.trim(), page: 1, per_page: 20 }, signal, transformResponse: equipmentPageTransform,
    })).data)
    return page.data.map(equipmentChoice)
  },

  importPacklist,
  getProof: async (id: string) => parseProof((await api.get(order(id, '/delivery-proof'))).data),
  recordDelivery: async (id: string, input: DeliveryInput) => parseTour((await api.post(order(id, '/delivery-proof'), deliveryBody(input))).data),
}
