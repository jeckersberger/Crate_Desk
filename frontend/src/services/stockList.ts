import type { ArticleKind } from '../types/equipment'
import { wirePage, wireReader, wireRequest } from './moduleWire'

export type { ArticleKind }
export type StockStatus = 'empty' | 'low' | 'out' | 'ok'
export type StockSort = 'name' | 'sku' | 'category' | 'in_stock' | 'issued' | 'blocked' | 'minimum' | 'status'

export const kindLabels: Record<ArticleKind, string> = { device: 'Gerät', consumable: 'Verbrauchsmaterial' }
export const stockStatusLabels: Record<StockStatus, string> = { empty: 'Leer', low: 'Unter Mindestbestand', out: 'Alles unterwegs', ok: 'In Ordnung' }
export const stockSortLabels: Record<StockSort, string> = {
  name: 'Artikel', sku: 'Artikelnummer', category: 'Kategorie', in_stock: 'Im Lager', issued: 'Ausgegeben', blocked: 'Gesperrt', minimum: 'Mindestbestand', status: 'Status',
}
const actionLabels: Record<string, string> = {
  checkout: 'Ausgabe', checkin: 'Rückgabe', move_stock: 'Umlagerung', receive_stock: 'Wareneingang', block_stock: 'Sperre',
  reconcile_stock: 'Bestandsabgleich', release_repaired: 'Reparatur abgeschlossen', count_completed: 'Inventur',
  transfer_dispatched: 'Transfer versendet', transfer_received: 'Transfer angekommen', transfer_returned: 'Transfer zurück', transfer_loss: 'Transferverlust',
}

export interface StockListPlace { location_id: string; code: string; warehouse_id: string | null; warehouse_name: string; in_stock: number; blocked: number }
export interface WarehouseMinimum { warehouse_id: string; warehouse_name: string; minimum_stock: number; in_stock: number }
export interface StockListItem {
  id: string; name: string; sku: string; barcode: string; loan_partner: string; kind: ArticleKind; unit: string; category_name: string
  in_stock: number; issued: number; blocked: number; in_transit: number; minimum_stock: number; status: StockStatus
  in_selection: number | null; unassigned: number; places: StockListPlace[]; minimums: WarehouseMinimum[]
}
export interface StockMovement {
  id: string; label: string; action: string; at: string; actor_id: string | null; quantity: number | null; project_id: string | null
  from_place: string; to_place: string; reason: string; reference: string
  available_before: number | null; available_after: number | null; total_before: number | null; total_after: number | null
}
export interface StockListQuery {
  search?: string; category_id?: string; warehouse_id?: string; location_id?: string; kind?: ArticleKind; low?: boolean
  sort?: StockSort; dir?: 'desc'; page: number; per_page: number
}

function parsePlace(raw: unknown): StockListPlace {
  const r = wireReader(raw, 'Lagerplatz')
  return { location_id: r.id('location_id'), code: r.text('code'), warehouse_id: r.optional('warehouse_id', r.id), warehouse_name: r.text('warehouse_name'), in_stock: r.number('in_stock'), blocked: r.number('blocked') }
}
function parseMinimum(raw: unknown): WarehouseMinimum {
  const r = wireReader(raw, 'Mindestbestand')
  return { warehouse_id: r.id('warehouse_id'), warehouse_name: r.text('warehouse_name'), minimum_stock: r.number('minimum_stock'), in_stock: r.number('in_stock') }
}
function parseItem(raw: unknown): StockListItem {
  const r = wireReader(raw, 'Bestandsliste')
  return {
    id: r.id('equipment_id'), name: r.text('name'), sku: r.text('sku'), barcode: r.text('barcode'), loan_partner: r.optional('loan_partner', r.text) ?? '', kind: r.oneOf('kind', kindLabels), unit: r.text('unit'),
    category_name: r.text('category_name'), in_stock: r.number('in_stock'), issued: r.number('issued'), blocked: r.number('blocked'), in_transit: r.number('in_transit'),
    minimum_stock: r.number('minimum_stock'), status: r.oneOf('status', stockStatusLabels), in_selection: r.optional('in_selection', r.number),
    unassigned: r.number('unassigned'), places: r.list('places', parsePlace), minimums: r.list('warehouse_minimums', parseMinimum),
  }
}
function parseMovement(raw: unknown): StockMovement {
  const r = wireReader(raw, 'Bewegungen')
  const action = r.text('action')
  return {
    id: r.id('id'), action, label: actionLabels[action] ?? 'Buchung', at: r.time('at'), actor_id: r.optional('actor_id', r.id), quantity: r.optional('quantity', r.number),
    project_id: r.optional('project_id', r.id), from_place: r.text('from_place'), to_place: r.text('to_place'), reason: r.text('reason'), reference: r.text('reference'),
    available_before: r.optional('available_before', r.number), available_after: r.optional('available_after', r.number),
    total_before: r.optional('total_before', r.number), total_after: r.optional('total_after', r.number),
  }
}

function parseUserName(raw: unknown): { id: string; name: string } {
  const r = wireReader(raw, 'Benutzer')
  return { id: r.id('id'), name: r.text('name') }
}

export const stockListService = {
  list: (query: StockListQuery) => wirePage('/api/v1/equipment/stock-list', 'Bestandsliste', parseItem, { ...query, low: query.low || undefined }),
  movements: (id: string, page: number) => wirePage(`/api/v1/equipment/${id}/movements`, 'Bewegungen', parseMovement, { page, per_page: 10 }),
  /** Anzeigenamen aller aktiven Benutzer; dürfen alle Rollen lesen. */
  userNames: () => wireRequest('get', '/api/v1/users/names', raw => wireReader({ rows: raw }, 'Benutzer').list('rows', parseUserName)),
  /** 0 entfernt den Mindestbestand für dieses Lager. */
  setWarehouseMinimum: (id: string, warehouseId: string, minimum: number) =>
    wireRequest('put', `/api/v1/equipment/${id}/warehouse-minimums/${warehouseId}`, () => undefined, { minimum_stock: minimum }),
}

/** "Hauptlager A-01"; Altbestand ohne Lagerzuordnung zeigt nur den Platz. */
export const placeName = (place: { code: string; warehouse_name: string }) => place.warehouse_name ? `${place.warehouse_name} ${place.code}` : place.code

/** Liest eine Mindestmenge; leer bedeutet "kein Mindestbestand". */
export function minimumFromInput(value: string): number {
  const text = value.trim()
  if (!text) return 0
  const minimum = Number(text)
  if (!/^\d+$/.test(text) || minimum > 2147483647) throw new Error('Mindestbestand: Bitte eine ganze Zahl ab 0 eingeben.')
  return minimum
}
