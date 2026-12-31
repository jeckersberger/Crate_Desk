import { conditionValid, count, record, type StockCondition } from '../types/equipmentStock'
import { bucket, parseLocatedStock, uuid, type LocatedStock } from './locationStock'
import { caseCanonical, caseDate, caseHash, caseText } from '../types/flightcases'
import type { CountSelectionOwner } from './countEquipment'

export type WarehouseAction = 'receive_stock' | 'block_stock'
export interface WarehouseCommand { operation_id: string; action: WarehouseAction; expected_revision: number; location_id: string | null; quantity: number; condition: StockCondition; reason: string; reference: string }
export interface WarehouseReceipt extends Omit<WarehouseCommand, 'expected_revision'> { tenant_id: string; equipment_id: string; actor_id: string; accepted_at: string; stock_class: 'available' | 'blocked'; before: LocatedStock; after: LocatedStock; sha256: string; manifest_json: string }
export const warehouseClass = (condition: StockCondition) => condition === 'damaged' || condition === 'decommissioned' ? 'blocked' : 'available'
export function parseWarehouseCommand(v: unknown): WarehouseCommand {
  if (!record(v) || Object.keys(v).sort().join(',') !== 'action,condition,expected_revision,location_id,operation_id,quantity,reason,reference' || !uuid(v.operation_id) || !['receive_stock', 'block_stock'].includes(String(v.action)) || !count(v.expected_revision) || !(v.location_id === null || uuid(v.location_id)) || !count(v.quantity) || v.quantity < 1 || v.quantity > 2147483647 || !conditionValid(v.condition) || v.action === 'block_stock' && warehouseClass(v.condition) !== 'blocked' || !caseText(v.reason, 2000, true) || !caseText(v.reference, 200)) throw new Error('Buchungsdaten sind unvollständig. Menge, Zustand, Ort und Grund prüfen.')
  return v as unknown as WarehouseCommand
}
export function validateWarehouseStock(before: LocatedStock, c: WarehouseCommand) {
  if (c.expected_revision !== before.stock_revision || !before.is_active || before.reconciliation_required) throw new Error('Bestandsstand ist nicht buchbar. Aktuellen Stand laden und prüfen.')
  if (c.action === 'block_stock' && c.quantity > bucket(before, c.location_id, 'available')) throw new Error('Die Schadensmenge übersteigt den verfügbaren Bestand am ausgewählten Ort.')
  if (c.action === 'receive_stock' && warehouseClass(c.condition) === 'available' && (['damaged', 'decommissioned'].includes(before.condition) || ['in_maintenance', 'retired'].includes(before.status))) throw new Error('Der Gesamtzustand oder die Wartungs-/Ausmusterungssperre des Artikels erlaubt keinen verfügbaren Wareneingang.')
}
const physicalFields = ['quantity_total', 'quantity_available', 'quantity_blocked', 'quantity_outstanding', 'quantity_in_transit', 'condition', 'status', 'is_active', 'stock_revision', 'reconciliation_required'] as const
export function sameWarehouseStock(a: LocatedStock, b: LocatedStock) {
  if (physicalFields.some(k => a[k] !== b[k])) return false
  const ids = new Set([null, ...a.locations.map(l => l.location_id), ...b.locations.map(l => l.location_id)])
  return [...ids].every(id => bucket(a, id, 'available') === bucket(b, id, 'available') && bucket(a, id, 'blocked') === bucket(b, id, 'blocked'))
}
export async function parseWarehouseReceipt(v: unknown, tenant: string, equipment: string): Promise<WarehouseReceipt> {
  if (!record(v) || v.tenant_id !== tenant || v.equipment_id !== equipment || !uuid(v.actor_id) || !caseDate(v.accepted_at) || !caseHash(v.sha256) || typeof v.manifest_json !== 'string') throw new Error('Buchungsbeleg gehört nicht zum Artikel oder Konto.')
  const digest = [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(v.manifest_json)))].map(n => n.toString(16).padStart(2, '0')).join('')
  const fields = Object.fromEntries(Object.entries(v).filter(([k]) => k !== 'sha256' && k !== 'manifest_json'))
  if (digest !== v.sha256 || caseCanonical(JSON.parse(v.manifest_json)) !== caseCanonical(fields)) throw new Error('Prüfsumme oder Inhalt des Buchungsbelegs stimmt nicht.')
  const before = parseLocatedStock(v.before, equipment), after = parseLocatedStock(v.after, equipment)
  const c = parseWarehouseCommand({ operation_id: v.operation_id, action: v.action, expected_revision: before.stock_revision, location_id: v.location_id, quantity: v.quantity, condition: v.condition, reason: v.reason, reference: v.reference })
  validateWarehouseStock(before, c)
  const stockClass = warehouseClass(c.condition), availableDelta = c.action === 'block_stock' ? -c.quantity : stockClass === 'available' ? c.quantity : 0
  const blockedDelta = c.action === 'block_stock' || stockClass === 'blocked' ? c.quantity : 0
  if (v.stock_class !== stockClass || after.stock_revision !== before.stock_revision + 1 || after.quantity_total !== before.quantity_total + (c.action === 'receive_stock' ? c.quantity : 0) || after.quantity_available !== before.quantity_available + availableDelta || after.quantity_blocked !== before.quantity_blocked + blockedDelta || after.quantity_outstanding !== before.quantity_outstanding || after.quantity_in_transit !== before.quantity_in_transit || after.prepared_remaining !== before.prepared_remaining || after.condition !== before.condition || after.is_active !== before.is_active || after.reconciliation_required) throw new Error('Bestandsänderung im Beleg passt nicht zur Buchung.')
  const ids = new Set([null, ...before.locations.map(l => l.location_id), ...after.locations.map(l => l.location_id)])
  for (const id of ids) for (const kind of ['available', 'blocked'] as const) if (bucket(after, id, kind) !== bucket(before, id, kind) + (id === c.location_id ? kind === 'available' ? availableDelta : blockedDelta : 0)) throw new Error('Lagerortänderung im Beleg stimmt nicht.')
  const status = ['in_maintenance', 'retired'].includes(before.status) ? before.status : after.quantity_available > 0 || after.quantity_total === 0 ? 'available' : after.quantity_blocked === after.quantity_total ? 'damaged' : after.quantity_outstanding > 0 ? 'checked_out' : after.quantity_in_transit > 0 ? 'in_transit' : 'damaged'
  if (after.status !== status) throw new Error('Bestandsstatus im Beleg stimmt nicht.')
  return v as unknown as WarehouseReceipt
}
export async function verifyWarehouseReceipt(scope: CountSelectionOwner, before: LocatedStock, command: WarehouseCommand, raw: unknown) {
  const receipt = await parseWarehouseReceipt(raw, scope.tenantId!, before.equipment_id)
  if (receipt.actor_id !== scope.userId || !sameWarehouseStock(receipt.before, before) || Object.entries(command).some(([key, value]) => key !== 'expected_revision' && receipt[key as keyof WarehouseReceipt] !== value)) throw new Error('Bestätigung passt nicht zum gespeicherten Auftrag. Auftrag bleibt erhalten.')
  return receipt
}
