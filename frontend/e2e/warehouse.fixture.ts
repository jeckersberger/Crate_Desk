import type { Page } from '@playwright/test'
import { actor, equipment, now, serve, tenant, type Handler, type Row } from './core.fixture'

export const main = 'c1111111-1111-4111-8111-111111111111', north = 'c2222222-2222-4222-8222-222222222222'
export const a1 = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', n1 = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', n2 = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd'
export const zone = 'e1111111-1111-4111-8111-111111111111', rack = 'f1111111-1111-4111-8111-111111111111'
export const tape = '91111111-1111-4111-8111-111111111111', cable = '92222222-2222-4222-8222-222222222222', category = '93333333-3333-4333-8333-333333333333'

export const warehouses = (): Row[] => [
  { id: main, name: 'Hauptlager', code: 'H', kind: 'main', address: 'Musterweg 1\n12345 Musterstadt', contact_name: '', contact_phone: '', contact_email: '', capacity_description: '', is_active: true },
  { id: north, name: 'Außenlager Nord', code: 'N', kind: 'external', address: 'Beispielstraße 5', contact_name: 'Kim Beispiel', contact_phone: '000 111', contact_email: 'nord@example.test', capacity_description: 'Schlüssel im Büro', is_active: true },
]
export const zones = (): Row[] => [{ id: zone, warehouse_id: main, name: 'Lichttechnik', code: '' }]
export const racks = (): Row[] => [{ id: rack, zone_id: zone, name: 'Regal A', code: '' }]
const place = (id: string, code: string, over: Row = {}): Row => ({
  location_id: id, code, barcode: '', rack_id: null, rack_name: '', zone_id: null, zone_name: '', warehouse_id: north, warehouse_name: 'Außenlager Nord', warehouse_active: true, is_active: true, ...over,
})
export const places = (): Row[] => [
  place(a1, 'A-01', { rack_id: rack, rack_name: 'Regal A', zone_id: zone, zone_name: 'Lichttechnik', warehouse_id: main, warehouse_name: 'Hauptlager' }),
  place(n1, 'N-01'), place(n2, 'N-02', { is_active: false }),
]

const stocked = (id: string, code: string, warehouse: string, name: string, in_stock: number, blocked = 0): Row => ({ location_id: id, code, warehouse_id: warehouse, warehouse_name: name, in_stock, blocked })
export const stockRows = (): Row[] => [
  { equipment_id: equipment, name: 'LED Scheinwerfer', sku: 'LED-01', barcode: 'B-1', kind: 'device', unit: 'Stück', category_id: category, category_name: 'Licht', in_stock: 8, issued: 3, blocked: 1, in_transit: 0,
    minimum_stock: 0, status: 'ok', in_selection: null, unassigned: 0, places: [stocked(a1, 'A-01', main, 'Hauptlager', 5, 1), stocked(n1, 'N-01', north, 'Außenlager Nord', 3)], warehouse_minimums: [] },
  { equipment_id: tape, name: 'Gaffa schwarz', sku: 'GAF-50', barcode: '', kind: 'consumable', unit: 'Rolle', category_id: null, category_name: '', in_stock: 4, issued: 0, blocked: 0, in_transit: 2,
    minimum_stock: 10, status: 'low', in_selection: null, unassigned: 1, places: [stocked(a1, 'A-01', main, 'Hauptlager', 3)], warehouse_minimums: [{ warehouse_id: north, warehouse_name: 'Außenlager Nord', minimum_stock: 2, in_stock: 0 }] },
  { equipment_id: cable, name: 'Kabelbinder', sku: '', barcode: '', kind: 'consumable', unit: 'Stück', category_id: null, category_name: '', in_stock: 0, issued: 0, blocked: 0, in_transit: 0,
    minimum_stock: 100, status: 'empty', in_selection: null, unassigned: 0, places: [], warehouse_minimums: [] },
]

const movement = (id: number, action: string, over: Row = {}): Row => ({
  id: `a0000000-0000-4000-8000-${String(id).padStart(12, '0')}`, action, at: now, actor_id: actor, quantity: 2, project_id: null, from_location_id: null, from_place: '', to_location_id: null, to_place: '',
  reason: '', reference: '', disposition: '', available_before: null, available_after: null, total_before: null, total_after: null, ...over,
})
export const movements = (): Row[] => [
  movement(1, 'checkout', { from_location_id: a1, from_place: 'Hauptlager A-01', project_id: '79a11691-c9bb-412f-8b7e-ad300ce68f42', available_before: 10, available_after: 8 }),
  movement(2, 'move_stock', { from_place: 'Hauptlager A-01', to_place: 'Außenlager Nord N-01', reason: 'Nachschub' }),
  movement(3, 'receive_stock', { quantity: 10, to_place: 'Hauptlager A-01', reference: 'LS-4711', available_before: 0, available_after: 10 }),
]

export interface World { rows: Row[]; warehouses: Row[]; zones: Row[]; racks: Row[]; places: Row[]; stock: Row; lists: URLSearchParams[] }

/** Kleines Lager mit Haupt- und Außenlager. Ein eigener Handler hat Vorrang. */
export async function serveWarehouse(page: Page, { handler, role = 'manager' }: { handler?: (world: World) => Handler; role?: string } = {}) {
  const world: World = {
    rows: stockRows(), warehouses: warehouses(), zones: zones(), racks: racks(), places: places(), lists: [],
    stock: { equipment_id: equipment, stock_revision: 3, quantity_total: 12, quantity_available: 8, quantity_blocked: 1, quantity_outstanding: 3, prepared_remaining: 0, condition: 'good', status: 'available', is_active: true,
      reconciliation_required: false, conflicts: [], locations: [{ location_id: a1, quantity_available: 5, quantity_blocked: 1 }, { location_id: n1, quantity_available: 3, quantity_blocked: 0 }], unassigned_available: 0, unassigned_blocked: 0 },
  }
  const own = handler?.(world)
  const writes = await serve(page, (request, reply) => {
    const handled = own?.(request, reply)
    if (handled) return handled
    const { method, path, query } = request
    if (method !== 'GET') return undefined
    if (path === '/api/v1/equipment/stock-list') {
      world.lists.push(query)
      const search = (query.get('search') ?? '').toLowerCase()
      return reply.page(world.rows.filter(row => String(row.name).toLowerCase().includes(search) && (query.get('low') !== 'true' || row.status === 'low' || row.status === 'empty') && (!query.get('kind') || row.kind === query.get('kind'))))
    }
    if (path.endsWith('/movements')) return reply.page(movements())
    if (path === '/api/v1/users/names') return reply.ok([{ id: actor, name: 'Alex Beispiel' }])
    if (path === '/api/v1/categories') return reply.ok([{ id: category, tenant_id: tenant, name: 'Licht', icon: '', color: '', sort_order: 0, created_at: now }])
    if (path === '/api/v1/warehouses') return reply.ok(world.warehouses)
    if (path === '/api/v1/zones') return reply.ok(world.zones)
    if (path === '/api/v1/racks') return reply.ok(world.racks)
    if (path === '/api/v1/locations/directory') return reply.ok(world.places)
    if (path === '/api/v1/locations') return reply.page(world.places.map(row => ({ id: row.location_id, code: row.code, tenant_id: tenant, is_active: row.is_active })))
    if (path === `/api/v1/equipment/${equipment}/stock`) return reply.ok(world.stock)
    if (path.endsWith('/location-history')) return reply.ok([])
    return undefined
  }, role)
  return { world, writes }
}
