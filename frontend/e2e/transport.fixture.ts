import { readFileSync } from 'node:fs'
import type { Page } from '@playwright/test'

export const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
export const project = '11111111-1111-4111-8111-111111111111', driver = '22222222-2222-4222-8222-222222222222'
export const equipment = '33333333-3333-4333-8333-333333333333', van = '44444444-4444-4444-8444-444444444444', truck = '55555555-5555-4555-8555-555555555555'
export const now = '2026-09-28T12:00:00Z'
export type Row = Record<string, unknown>
export interface Write { method: string; path: string; body: Row | null }

/** Erlaubte JSON-Felder direkt aus den Eingabestrukturen des Dienstes; er lehnt unbekannte Felder ab. */
function goFields(file: string, struct: string): string[] {
  const source = readFileSync(new URL(`../../services/transport/internal/application/${file}`, import.meta.url), 'utf8')
  const body = new RegExp(`type ${struct} struct \\{([\\s\\S]*?)\\n\\}`).exec(source)?.[1]
  if (!body) throw new Error(`${struct} fehlt in ${file}`)
  return [...body.matchAll(/json:"([a-z0-9_]+)/g)].map(match => match[1])
}
const allowed: [RegExp, string[]][] = [
  [/^(POST|PUT) \/api\/v1\/vehicles(\/[^/]+)?$/, goFields('vehicle_service.go', 'VehicleInput')],
  [/^PATCH \/api\/v1\/vehicles\/[^/]+\/status$/, ['status']],
  [/^PUT \/api\/v1\/transport-orders\/route-settings$/, ['key']],
  [/^POST \/api\/v1\/transport-orders\/route$/, ['from', 'to', 'truck']],
  [/^(POST|PUT) \/api\/v1\/transport-orders(\/[^/]+)?$/, [...goFields('order_service.go', 'OrderInput'), ...goFields('order_service.go', 'PricingInput')]],
  [/^PATCH \/api\/v1\/transport-orders\/[^/]+\/pricing$/, goFields('order_service.go', 'PricingInput')],
  [/^PATCH \/api\/v1\/transport-orders\/[^/]+\/status$/, goFields('order_service.go', 'StatusInput')],
  [/^PATCH \/api\/v1\/transport-orders\/[^/]+\/mileage$/, goFields('order_service.go', 'MileageInput')],
  [/^POST \/api\/v1\/transport-orders\/[^/]+\/items\/import$/, goFields('order_details.go', 'ImportInput')],
  [/^POST \/api\/v1\/transport-orders\/[^/]+\/delivery-proof$/, goFields('delivery.go', 'DeliveryInput')],
  [/^(POST|PUT) \/api\/v1\/transport-orders\/[^/]+\/items(\/[^/]+)?$/, goFields('order_details.go', 'ItemInput')],
  [/^POST \/api\/v1\/transport-orders\/[^/]+\/costs$/, goFields('order_details.go', 'CostInput')],
  [/^POST \/api\/v1\/transport-orders\/[^/]+\/events$/, goFields('order_details.go', 'NoteInput')],
]

export const vehicleRow = (id: string, name: string, extra: Row = {}): Row => ({
  id, tenant_id: tenant, name, license_plate: 'XX-CD 100', type: 'van', payload_kg: 1000, volume_m3: 10.5, loading_length_cm: 420, loading_width_cm: null,
  loading_height_cm: null, license_class: 'B', fuel_type: 'diesel', fuel_consumption: 0, odometer_km: 5000, current_odometer_km: 5200, km_rate_cents: null, hu_due_date: null, uvv_due_date: null,
  is_active: true, status: 'available', created_at: now, updated_at: now, ...extra,
})
export const tourRow = (id: string, extra: Row = {}): Row => ({
  id, tenant_id: tenant, project_id: null, vehicle_id: null, driver_id: null, type: 'delivery', status: 'planned', scheduled_at: '2026-10-01T06:00:00Z',
  arrival_at: '2026-10-01T10:00:00Z', km_start: null, km_end: null, completed_at: null, created_at: now, updated_at: now,
  item_count: 0, loaded_weight_kg: 0, loaded_volume_m3: 0, total_cost_cents: 0, has_delivery_proof: false, driver_user_id: null, distance_km: null, round_trip: true, route_minutes: null, km_rate_cents: null, billable: true, billed_km: null, charge_cents: null, ...extra,
})

/** Wie Pricing.DerivePrice im Dienst; was fehlt, wird gelöscht. */
const priced = (tour: Row, body: Row) => {
  const next: Row = { distance_km: null, round_trip: true, route_minutes: null, km_rate_cents: null, billable: true }
  for (const key of Object.keys(next)) if (body[key] !== undefined) next[key] = body[key]
  const tenths = Math.round(Number(next.distance_km) * 10) * (next.round_trip ? 2 : 1), charge = Math.floor((tenths * Number(next.km_rate_cents) + 5) / 10)
  const billed = next.billable && tour.status !== 'cancelled' && charge > 0
  return Object.assign(tour, next, { billed_km: billed ? tenths / 10 : null, charge_cents: billed ? charge : null })
}

export async function fixture(page: Page, options: { role?: string; vehicles?: Row[]; tours?: Row[]; fail?: string; crew?: Row[]; routes?: boolean } = {}) {
  const state = {
    routes: options.routes ?? false,
    vehicles: options.vehicles ?? [vehicleRow(van, 'Sprinter')], tours: options.tours ?? [],
    items: [] as Row[], costs: [] as Row[], events: [] as Row[], proof: null as Row | null, packlists: [] as { id: string; items: Row[] }[], equipment: [] as Row[], writes: [] as Write[], queries: [] as string[], fail: options.fail ?? '',
    /** Menge je Gerät auf anderen Touren desselben Projekts. */
    elsewhere: {} as Record<string, number>,
    crew: options.crew ?? [
      { id: actor, tenant_id: tenant, first_name: 'Alex', last_name: 'Technik', role: 'technician', is_active: true, user_id: null },
      { id: driver, tenant_id: tenant, first_name: 'Kim', last_name: 'Fahrt', role: 'driver', is_active: true, user_id: null },
    ],
  }
  let ids = 0
  const nextId = () => `99999999-9999-4999-8999-${String(++ids).padStart(12, '0')}`
  await page.addInitScript(({ tenant, actor, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${btoa(JSON.stringify({ role, sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true,
      user: { id: actor, email: 'fixture@example.invalid', name: 'Disposition' },
    } }))
  }, { tenant, actor, role: options.role ?? 'manager' })

  await page.route('**/api/v1/**', async route => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname, method = request.method()
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    const reject = (status: number, message: string) => route.fulfill({ status, json: { data: null, error: { code: 'X', message } } })
    // Wie im Dienst: total fehlt, wenn es 0 ist.
    const paged = (rows: Row[]) => {
      const current = Number(url.searchParams.get('page') ?? 1), size = Number(url.searchParams.get('per_page') ?? 20)
      return route.fulfill({ json: { data: rows.slice((current - 1) * size, current * size), meta: { page: current, per_page: size, ...(rows.length ? { total: rows.length } : {}) }, error: null } })
    }
    if (path === '/api/v1/setup/status') return reply({ is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(['team', 'projects', 'finance'])
    if (path === '/api/v1/auth/branding/company') return reply({ name: 'Musterfirma', slug: 'muster', street: 'Lagerweg 1', zip: '90402', city: 'Nürnberg' })
    if (path === `/api/v1/projects/${project}`) return reply({ id: project, tenant_id: tenant, name: 'Stadtfest', status: 'confirmed', start_date: '2026-10-01', end_date: '2026-10-02', venue_address: 'Festplatz 5, 91522 Ansbach' })
    if (path === '/api/v1/projects') return paged([{ id: project, tenant_id: tenant, name: 'Stadtfest', status: 'confirmed' }])
    if (path === '/api/v1/crew') return reply(state.crew)
    if (path === '/api/v1/packlists') return reply(state.packlists.map(({ id }) => ({ id, project_id: url.searchParams.get('project_id'), tenant_id: tenant, name: 'Packliste', status: 'packing' })))
    const packlist = state.packlists.find(({ id }) => path === `/api/v1/packlists/${id}/items`)
    if (packlist) return reply(packlist.items)
    if (path.startsWith('/api/v1/equipment/')) {
      const found = state.equipment.find(row => path.endsWith(`/${row.id}`))
      return found ? reply(found) : reject(404, 'Gerät nicht gefunden')
    }
    if (path === '/api/v1/equipment') return paged([{ id: equipment, tenant_id: tenant, name: 'Subwoofer', sku: 'SUB-1', status: 'available', condition: 'good', weight_grams: 60500, width_mm: 1000, height_mm: 500, depth_mm: 1000, updated_at: now }])

    const vehicleId = /^\/api\/v1\/vehicles(?:\/([^/]+))?/.exec(path), orderId = /^\/api\/v1\/transport-orders(?:\/([^/]+))?(?:\/([^/]+))?(?:\/([^/]+))?/.exec(path)
    if (!vehicleId && !orderId) return reply([])
    if (state.fail && path.startsWith(state.fail)) return reject(500, 'pq: connection refused')
    if (method === 'GET') state.queries.push(path + url.search)
    let body: Row = {}
    if (method !== 'GET' && !path.endsWith('/capacity-check')) {
      body = request.postData() ? request.postDataJSON() : {}
      state.writes.push({ method, path, body: request.postData() ? body : null })
      if (method !== 'DELETE') {
        const fields = allowed.find(([pattern]) => pattern.test(`${method} ${path}`))?.[1]
        if (!fields) return reject(404, `Unbekannter Pfad ${method} ${path}`)
        const unknown = Object.keys(body).filter(key => !fields.includes(key))
        if (unknown.length) return reject(400, `Unbekannte Felder: ${unknown.join(', ')}`)
      }
    }

    if (vehicleId) {
      const vehicle = state.vehicles.find(row => row.id === vehicleId[1])
      if (!vehicleId[1]) {
        if (method === 'GET') return reply(state.vehicles)
        const created = vehicleRow(nextId(), '', { license_class: undefined, loading_length_cm: null, odometer_km: null, current_odometer_km: null, ...body })
        state.vehicles.push(created)
        return reply(created, 201)
      }
      if (!vehicle) return reject(404, 'Fahrzeug nicht gefunden')
      if (method === 'DELETE') {
        if (state.tours.some(tour => tour.vehicle_id === vehicle.id)) return reject(409, 'Zu diesem Fahrzeug gibt es Touren. Bitte das Fahrzeug stilllegen statt löschen')
        state.vehicles = state.vehicles.filter(row => row !== vehicle)
        return route.fulfill({ status: 204 })
      }
      if (method === 'PATCH') Object.assign(vehicle, { status: body.status, is_active: body.status !== 'retired' })
      if (method === 'PUT') Object.assign(vehicle, { odometer_km: null, hu_due_date: null, uvv_due_date: null, notes: undefined, loading_length_cm: null }, body)
      return reply(vehicle)
    }

    const [, id, part, partId] = orderId!
    // Wie im Dienst: das Konto des Fahrers kommt aus der Crew, nie aus der Anfrage.
    const accountOf = (driverId: unknown) => state.crew.find(member => member.id === driverId)?.user_id ?? null
    if (options.role === 'user' && method !== 'GET' && part !== 'capacity-check') {
      const own = state.tours.find(row => row.id === id)?.driver_user_id === actor
      if (!own || !['status', 'mileage', 'events', 'delivery-proof'].includes(part) || ['cancelled', 'planned'].includes(String(body.status))) return reject(403, 'Diese Tour ist Ihrem Benutzerkonto nicht zugeordnet')
    }
    if (id === 'route-settings') { if (method !== 'GET') state.routes = method === 'PUT'; return reply({ configured: state.routes }) }
    if (id === 'route') {
      if (String(body.to).includes('Nirgendwo')) return reject(404, 'Die Zieladresse wurde nicht gefunden')
      return reply({ from: { label: 'Lagerweg 1, Nürnberg', exact: true }, to: { label: 'Ansbach', exact: false }, distance_km: body.truck ? 51.2 : 45.3, minutes: 43 })
    }
    if (id === 'summary') return reply({ open_orders: 3, completed_orders: 2, km_driven: 1240, cost_cents: 8450 })
    if (!id) {
      const conflict = (candidate: Row) => state.tours.some(tour => !!candidate.vehicle_id && tour.vehicle_id === candidate.vehicle_id &&
        String(tour.scheduled_at) < String(candidate.arrival_at) && String(tour.arrival_at) > String(candidate.scheduled_at))
      if (method === 'POST') {
        if (conflict(body)) return reject(409, 'Das Fahrzeug ist in diesem Zeitraum bereits für eine andere Tour eingeplant')
        const created = priced(tourRow(nextId(), { ...body, driver_user_id: accountOf(body.driver_id) }), body)
        state.tours.push(created)
        return reply(created, 201)
      }
      const wanted = url.searchParams.get('status')
      return paged(state.tours.filter(tour => (url.searchParams.get('driver') !== 'me' || tour.driver_user_id === actor) && (!url.searchParams.get('project_id') || tour.project_id === url.searchParams.get('project_id')) &&
        (!url.searchParams.get('vehicle_id') || tour.vehicle_id === url.searchParams.get('vehicle_id')) &&
        (!wanted || (wanted === 'open' ? !['completed', 'cancelled'].includes(String(tour.status)) : tour.status === wanted))))
    }
    const tour = state.tours.find(row => row.id === id)
    if (!tour) return reject(404, 'Tour nicht gefunden')
    const total = (key: string) => state.items.reduce((sum, item) => sum + Number(item[key] ?? 0) * Number(item.quantity), 0)
    const refresh = () => Object.assign(tour, {
      item_count: state.items.length, loaded_weight_kg: total('weight_kg'), loaded_volume_m3: total('volume_m3'),
      total_cost_cents: state.costs.reduce((sum, cost) => sum + Number(cost.amount_cents), 0),
    })
    if (!part) { if (method === 'PUT') Object.assign(tour, { project_id: null, vehicle_id: null, driver_id: null, notes: undefined }, body, priced(tour, body), { driver_user_id: accountOf(body.driver_id) }); return reply(tour) }
    if (part === 'pricing') return reply(priced(tour, body))
    if (part === 'status') {
      const vehicle = state.vehicles.find(row => row.id === tour.vehicle_id)
      if (body.status === 'in_transit' && total('weight_kg') > Number(vehicle?.payload_kg)) return reject(409, 'Die Ladung überschreitet die Nutzlast des Fahrzeugs')
      state.events.push({ id: nextId(), tenant_id: tenant, kind: 'status', from_status: tour.status, to_status: body.status, note: body.note, actor_id: actor, actor_email: 'fixture@example.invalid', created_at: now })
      Object.assign(tour, body, body.status === 'completed' ? { completed_at: now } : {})
      return reply(tour)
    }
    if (part === 'mileage') { Object.assign(tour, body); return reply(tour) }
    if (part === 'capacity-check') {
      const vehicle = state.vehicles.find(row => row.id === tour.vehicle_id)!
      return reply({
        vehicle_id: vehicle.id, vehicle_name: vehicle.name, payload_kg: vehicle.payload_kg, volume_m3: vehicle.volume_m3, used_kg: total('weight_kg'), used_m3: total('volume_m3'),
        fits_weight: total('weight_kg') <= Number(vehicle.payload_kg), fits_volume: total('volume_m3') <= Number(vehicle.volume_m3),
        items_without_weight: state.items.filter(item => item.weight_kg == null).length, items_without_volume: state.items.filter(item => item.volume_m3 == null).length,
      })
    }
    if (part === 'events') {
      if (method === 'POST') state.events.push({ id: nextId(), tenant_id: tenant, kind: 'note', note: body.note, actor_id: actor, actor_email: 'fixture@example.invalid', created_at: now })
      return reply(state.events, method === 'POST' ? 201 : 200)
    }
    if (part === 'delivery-proof') {
      if (method === 'GET') return state.proof ? reply(state.proof) : reject(404, 'Zu dieser Tour gibt es keinen Liefernachweis')
      if (state.proof) return reject(409, 'Der Liefernachweis ist bereits erfasst und kann nicht geändert werden')
      state.proof = { id: nextId(), tenant_id: tenant, order_id: id, recipient_name: body.recipient_name, delivered_at: body.delivered_at, notes: body.notes, signature_png: body.signature, signature_sha256: 'ab'.repeat(32), recorded_by: actor, recorded_by_email: 'fixture@example.invalid', created_at: now }
      Object.assign(tour, { has_delivery_proof: true, status: tour.status === 'in_transit' ? 'delivered' : tour.status }, body.km_end ? { km_end: body.km_end } : {})
      return reply(tour, 201)
    }
    if (part === 'items' && partId === 'import') {
      const wanted = body.items as Row[], fields = goFields('order_details.go', 'ItemInput')
      if (wanted.some(item => Object.keys(item).some(key => !fields.includes(key)))) return reject(400, 'Ungültiger Request-Body')
      const existing = state.items.filter(item => wanted.some(want => want.equipment_id === item.equipment_id))
      const loaded = (want: Row) => state.elsewhere[String(want.equipment_id)] ?? 0
      const remaining = (want: Row) => Math.max(Number(want.quantity) - loaded(want), 0)
      const elsewhere = wanted.filter(want => loaded(want) > 0).map(want => ({ equipment_id: want.equipment_id, equipment_name: want.equipment_name, wanted: want.quantity, loaded: loaded(want), remaining: remaining(want) }))
      const added = wanted.filter(want => remaining(want) > 0 && !existing.some(item => item.equipment_id === want.equipment_id))
        .map(want => ({ id: nextId(), tenant_id: tenant, order_id: id, weight_kg: null, volume_m3: null, ...want, quantity: remaining(want) }))
      state.items.push(...added)
      refresh()
      return reply({ added, existing, elsewhere })
    }
    const key = part === 'items' ? 'items' : 'costs'
    if (method === 'GET') return reply(state[key])
    if (method === 'DELETE') { state[key] = state[key].filter(row => row.id !== partId); refresh(); return route.fulfill({ status: 204 }) }
    const stored: Row = method === 'PUT' ? state[key].find(row => row.id === partId)! : { id: nextId(), tenant_id: tenant, order_id: id, created_at: now }
    if (method === 'POST') state[key].push(stored)
    Object.assign(stored, key === 'items' ? { weight_kg: null, volume_m3: null } : {}, body)
    refresh()
    return reply(stored, method === 'POST' ? 201 : 200)
  })
  return state
}
export const last = (state: { writes: Write[] }) => state.writes[state.writes.length - 1]
export const iso = (local: string) => new Date(local).toISOString()
export const tourId = '66666666-6666-4666-8666-666666666666'

export const packItem = (packlist: string, equipmentId: string, quantity: number, extra: Row = {}): Row => ({
  id: crypto.randomUUID(), packlist_id: packlist, equipment_id: equipmentId, allocation_id: project, packing_revision: 1, reconciliation_required: false,
  quantity_planned: quantity, quantity_packed: 0, quantity_checked_out: 0, quantity_returned: 0, quantity_damaged: 0, outstanding: 0, status: 'planned', ...extra,
})
