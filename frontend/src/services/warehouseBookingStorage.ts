import { assertCountSelection, type CountEquipmentChoice, type CountSelectionOwner } from './countEquipment'
import { browserStorage, durableBrowserStorage } from './localBrowserStorage'
import { parseLocatedStock, uuid, type LocatedStock, type StockLocation } from './locationStock'
import { record } from '../types/equipmentStock'
import { caseDate } from '../types/flightcases'
import type { WarehouseAction } from './warehouseBookingProof'
import { withTabLock } from '../utils/tabLock'
export interface WarehouseDraft { action: WarehouseAction; location: string; quantity: string; condition: string; reason: string; reference: string }
export interface WarehouseCopy { equipment: CountEquipmentChoice; stock: LocatedStock; locations: StockLocation[]; savedAt: string }
export const warehouseKey = (s: CountSelectionOwner, suffix = '') => `warehouse-booking:${s.server}:${s.tenantId}:${s.userId}:${suffix}`
const durableSlot = (slot: string) => /^(pending|receipt|accepted|resolution):/.test(slot)
const storageFor = (slot: string) => durableSlot(slot) ? durableBrowserStorage() : browserStorage()
export function readWarehouseLocal<T>(s: CountSelectionOwner, slot: string, parse: (v: unknown) => T): T | null {
  assertCountSelection(s); const raw = storageFor(slot).getItem(warehouseKey(s, slot)); if (raw === null) return null
  const v: unknown = JSON.parse(raw)
  if (!record(v) || v.owner !== warehouseKey(s)) throw new Error('Lokale Buchungsdaten gehören nicht zu diesem Konto und Server.')
  return parse(v.data)
}
export function saveWarehouseLocal(s: CountSelectionOwner, slot: string, data: unknown) { assertCountSelection(s); storageFor(slot).setItem(warehouseKey(s, slot), JSON.stringify({ owner: warehouseKey(s), data })) }
export function removeWarehouseLocal(s: CountSelectionOwner, slot: string) { assertCountSelection(s); storageFor(slot).removeItem(warehouseKey(s, slot)) }
export async function warehouseLock<T>(s: CountSelectionOwner, id: string, work: () => Promise<T>): Promise<T> {
  assertCountSelection(s)
  if (!navigator.locks) throw new Error('Sichere Buchungen benötigen einen Browser mit Web-Locks-Unterstützung.')
  return withTabLock(warehouseKey(s, `lock:${id}`), async () => { assertCountSelection(s); return work() })
}
export function parseWarehouseCopy(s: CountSelectionOwner, v: unknown): WarehouseCopy {
  if (!record(v) || !record(v.equipment) || !uuid(v.equipment.id) || v.equipment.tenant_id !== s.tenantId || typeof v.equipment.name !== 'string' || !v.equipment.name.trim() || typeof v.equipment.sku !== 'string' || typeof v.equipment.barcode !== 'string' || typeof v.equipment.serial_number !== 'string' || typeof v.equipment.is_active !== 'boolean' || !caseDate(v.savedAt) || !Array.isArray(v.locations)) throw new Error('Lokale Arbeitskopie ist ungültig.')
  const locations = v.locations.map(l => { if (!record(l) || !uuid(l.id) || l.tenant_id !== s.tenantId || typeof l.code !== 'string' || !l.code.trim() || typeof l.is_active !== 'boolean') throw new Error('Gespeicherte Lagerorte sind ungültig.'); return l as unknown as StockLocation })
  if (new Set(locations.map(l => l.id)).size !== locations.length) throw new Error('Gespeicherte Lagerorte sind doppelt.')
  return { equipment: v.equipment as unknown as CountEquipmentChoice, stock: parseLocatedStock(v.stock, v.equipment.id), locations, savedAt: v.savedAt }
}
export const warehouseCopy = (s: CountSelectionOwner, id: string) => readWarehouseLocal(s, `copy:${id}`, v => parseWarehouseCopy(s, v))
export function warehouseCopies(s: CountSelectionOwner): WarehouseCopy[] {
  assertCountSelection(s); const prefix = warehouseKey(s, 'copy:'), result: WarehouseCopy[] = [], storage = browserStorage()
  for (let i = 0; i < storage.length; i++) { const key = storage.key(i); if (key?.startsWith(prefix)) { try { const copy = warehouseCopy(s, key.slice(prefix.length)); if (copy) result.push(copy) } catch { /* A damaged copy must not hide other recoverable articles. */ } } }
  return result
}
export function parseWarehouseDraft(v: unknown): WarehouseDraft {
  if (!record(v) || !['receive_stock', 'block_stock'].includes(String(v.action)) || !['location', 'quantity', 'condition', 'reason', 'reference'].every(k => typeof v[k] === 'string')) throw new Error('Gespeicherter Buchungsentwurf ist ungültig.')
  return v as unknown as WarehouseDraft
}
