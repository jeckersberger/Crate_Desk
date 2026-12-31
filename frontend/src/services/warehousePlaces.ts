import { wireReader, wireRequest } from './moduleWire'

export type WarehouseKind = 'main' | 'external'
export const warehouseKindLabels: Record<WarehouseKind, string> = { main: 'Hauptlager', external: 'Außenlager' }

export interface WarehouseInput { name: string; kind: WarehouseKind; address: string; contact_name: string; contact_phone: string; contact_email: string; capacity_description: string }
export interface Warehouse extends WarehouseInput { id: string; code: string; is_active: boolean }
export interface Zone { id: string; warehouse_id: string; name: string; code: string }
export interface Rack { id: string; zone_id: string; name: string; code: string }
/** Der genaueste Eintrag bestimmt, wo ein Platz liegt; alles darüber folgt daraus. */
export interface Placement { warehouse_id: string | null; zone_id: string | null; rack_id: string | null }
export interface Place extends Placement { id: string; code: string; barcode: string; rack_name: string; zone_name: string; warehouse_name: string; warehouse_active: boolean; is_active: boolean }
export interface WarehouseTree { warehouses: Warehouse[]; zones: Zone[]; racks: Rack[]; places: Place[] }

function parseWarehouse(raw: unknown): Warehouse {
  const r = wireReader(raw, 'Lager')
  return {
    id: r.id('id'), name: r.text('name'), code: r.text('code'), kind: r.oneOf('kind', warehouseKindLabels), address: r.text('address'), contact_name: r.text('contact_name'),
    contact_phone: r.text('contact_phone'), contact_email: r.text('contact_email'), capacity_description: r.text('capacity_description'), is_active: r.flag('is_active'),
  }
}
function parseZone(raw: unknown): Zone {
  const r = wireReader(raw, 'Zone')
  return { id: r.id('id'), warehouse_id: r.id('warehouse_id'), name: r.text('name'), code: r.text('code') }
}
function parseRack(raw: unknown): Rack {
  const r = wireReader(raw, 'Regal')
  return { id: r.id('id'), zone_id: r.id('zone_id'), name: r.text('name'), code: r.text('code') }
}
function parsePlace(raw: unknown): Place {
  const r = wireReader(raw, 'Lagerplatz')
  return {
    id: r.id('location_id'), code: r.text('code'), barcode: r.text('barcode'), rack_id: r.optional('rack_id', r.id), rack_name: r.text('rack_name'), zone_id: r.optional('zone_id', r.id),
    zone_name: r.text('zone_name'), warehouse_id: r.optional('warehouse_id', r.id), warehouse_name: r.text('warehouse_name'), warehouse_active: r.flag('warehouse_active'), is_active: r.flag('is_active'),
  }
}
const rows = <T>(url: string, what: string, parse: (raw: unknown) => T) => wireRequest('get', url, raw => wireReader({ rows: raw }, what).list('rows', parse))
const done = () => undefined

export const warehousePlaces = {
  directory: () => rows('/api/v1/locations/directory', 'Lagerplätze', parsePlace),
  warehouses: () => rows('/api/v1/warehouses', 'Lager', parseWarehouse),
  async tree(): Promise<WarehouseTree> {
    const [warehouses, zones, racks, places] = await Promise.all([
      warehousePlaces.warehouses(), rows('/api/v1/zones', 'Zonen', parseZone), rows('/api/v1/racks', 'Regale', parseRack), warehousePlaces.directory(),
    ])
    return { warehouses, zones, racks, places }
  },
  saveWarehouse: (input: WarehouseInput, id?: string) => wireRequest(id ? 'put' : 'post', `/api/v1/warehouses${id ? `/${id}` : ''}`, parseWarehouse, input),
  setWarehouseActive: (id: string, active: boolean) => wireRequest('put', `/api/v1/warehouses/${id}`, parseWarehouse, { is_active: active }),
  createZone: (warehouseId: string, name: string) => wireRequest('post', '/api/v1/zones', parseZone, { warehouse_id: warehouseId, name }),
  renameZone: (id: string, name: string) => wireRequest('put', `/api/v1/zones/${id}`, parseZone, { name }),
  createRack: (zoneId: string, name: string) => wireRequest('post', '/api/v1/racks', parseRack, { zone_id: zoneId, name }),
  renameRack: (id: string, name: string) => wireRequest('put', `/api/v1/racks/${id}`, parseRack, { name }),
  createPlace: (code: string, barcode: string, placement: Placement) =>
    wireRequest('post', '/api/v1/locations', done, { code, ...(barcode ? { barcode } : {}), ...exact(placement) }),
  updatePlace: (id: string, code: string, barcode: string, placement: Placement) =>
    wireRequest('put', `/api/v1/locations/${id}`, done, { code, barcode, placement: { warehouse_id: null, zone_id: null, rack_id: null, ...exact(placement) } }),
  setPlaceActive: (id: string, active: boolean) => wireRequest('put', `/api/v1/locations/${id}`, done, { is_active: active }),
}

function exact(placement: Placement): Partial<Placement> {
  if (placement.rack_id) return { rack_id: placement.rack_id }
  if (placement.zone_id) return { zone_id: placement.zone_id }
  return placement.warehouse_id ? { warehouse_id: placement.warehouse_id } : {}
}
