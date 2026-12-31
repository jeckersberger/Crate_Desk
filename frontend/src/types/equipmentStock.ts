import { parseHolds, type EquipmentHold } from './equipmentHold'
export const stockConditions = { operational: 'Einsatzbereit', good: 'Gut', fair: 'Gebraucht', damaged: 'Beschädigt', decommissioned: 'Ausgemustert' } as const
export type StockCondition = keyof typeof stockConditions
export type StockAction = 'checkout' | 'checkin' | 'reconcile_stock' | 'release_repaired' | 'count_completed' | 'transfer_dispatched' | 'transfer_received' | 'transfer_returned' | 'transfer_loss'
export type ServiceState = 'ready' | 'maintenance' | 'retired'
export interface StockConflict { code: string; message: string; allocation_id?: string; project_id?: string; required: number; available: number }
export interface EquipmentStock {
  locations?: { location_id: string; quantity_available: number; quantity_blocked: number }[]
  unassigned_available?: number; unassigned_blocked?: number
  equipment_id: string; stock_revision: number; quantity_total: number; quantity_available: number; quantity_blocked: number
  quantity_outstanding: number; quantity_in_transit: number; prepared_remaining: number; condition: string; status: string; is_active: boolean
  reconciliation_required: boolean; conflicts: StockConflict[]
  quantity_held: number; holds: EquipmentHold[]
}
export interface StockReceipt {
  operation_id: string; action: StockAction; reason: string; actor_id: string; accepted_at: string; before: EquipmentStock; after: EquipmentStock
}
export interface StockCorrection { quantity_total: number; quantity_available: number; quantity_blocked: number; condition: StockCondition; service_state: ServiceState; reason: string }
export const record = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value)
export const count = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value >= 0
const signedCount = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value)
export const unwrapStock = (value: unknown): unknown => record(value) && 'data' in value ? value.data : value
export const conditionValid = (value: unknown): value is StockCondition => typeof value === 'string' && Object.prototype.hasOwnProperty.call(stockConditions, value)
export const serviceState = (stock: EquipmentStock): ServiceState => stock.status === 'in_maintenance' ? 'maintenance' : stock.status === 'retired' ? 'retired' : 'ready'
const invalid = (): never => { throw new Error('Unvollständige Bestandsdaten. Bitte erneut laden; es wurde kein Bestand angenommen.') }
export function parseStock(value: unknown, equipmentId: string): EquipmentStock {
  if (!record(value) || value.equipment_id !== equipmentId || !count(value.stock_revision) || !signedCount(value.quantity_total) ||
      !signedCount(value.quantity_available) || !signedCount(value.quantity_blocked) || !signedCount(value.quantity_outstanding) || !count(value.prepared_remaining) ||
      typeof value.condition !== 'string' || typeof value.status !== 'string' || typeof value.is_active !== 'boolean' ||
      typeof value.reconciliation_required !== 'boolean' || !Array.isArray(value.conflicts) || value.quantity_in_transit !== undefined && !count(value.quantity_in_transit)) return invalid()
  const held = value.quantity_held ?? 0, holds = parseHolds(value.holds)
  if (!count(held) || !holds) return invalid()
  const transit = value.quantity_in_transit === undefined ? 0 : value.quantity_in_transit as number
  const conflicts = value.conflicts.map(row => {
    if (!record(row) || typeof row.code !== 'string' || typeof row.message !== 'string' || !count(row.required) || !signedCount(row.available) ||
        row.allocation_id != null && typeof row.allocation_id !== 'string' || row.project_id != null && typeof row.project_id !== 'string') return invalid()
    return { code: row.code, message: row.message, required: row.required, available: row.available,
      allocation_id: typeof row.allocation_id === 'string' ? row.allocation_id : undefined, project_id: typeof row.project_id === 'string' ? row.project_id : undefined }
  })
  if (!value.reconciliation_required && (value.quantity_total !== value.quantity_available + value.quantity_blocked + value.quantity_outstanding + transit ||
      !count(value.quantity_total) || !count(value.quantity_available) || !count(value.quantity_blocked) || !count(value.quantity_outstanding))) return invalid()
  return { equipment_id: equipmentId, stock_revision: value.stock_revision, quantity_total: value.quantity_total,
    quantity_available: value.quantity_available, quantity_blocked: value.quantity_blocked, quantity_outstanding: value.quantity_outstanding, quantity_in_transit: transit,
    prepared_remaining: value.prepared_remaining, condition: value.condition, status: value.status, is_active: value.is_active,
    reconciliation_required: value.reconciliation_required, conflicts, quantity_held: held, holds,
    ...(Array.isArray(value.locations) ? { locations: value.locations as EquipmentStock['locations'], unassigned_available: value.unassigned_available as number, unassigned_blocked: value.unassigned_blocked as number } : {}) }
}
export function parseReceipt(value: unknown, equipmentId: string): StockReceipt {
  if (!record(value) || typeof value.operation_id !== 'string' || !['checkout', 'checkin', 'reconcile_stock', 'release_repaired', 'count_completed', 'transfer_dispatched', 'transfer_received', 'transfer_returned', 'transfer_loss'].includes(String(value.action)) ||
      typeof value.reason !== 'string' || !value.reason.trim() || typeof value.actor_id !== 'string' || !value.actor_id ||
      typeof value.accepted_at !== 'string' || !Number.isFinite(Date.parse(value.accepted_at))) return invalid()
  return { operation_id: value.operation_id, action: value.action as StockAction,
    reason: value.reason, actor_id: value.actor_id, accepted_at: value.accepted_at,
    before: parseStock(value.before, equipmentId), after: parseStock(value.after, equipmentId) }
}
