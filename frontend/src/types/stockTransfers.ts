import { count, record } from './equipmentStock'
import { parseLocatedStock, uuid, type LocatedStock } from '../services/locationStock'
export type TransferAction = 'create' | 'dispatch' | 'receive' | 'return_to_source' | 'resolve_loss' | 'cancel'
export interface TransferPlanLine { equipment_id: string; from_location_id: string; to_location_id: string; stock_class: 'available' | 'blocked'; quantity: number }
export interface TransferLine extends TransferPlanLine { id: string; equipment_name: string; barcode: string; quantity_dispatched: number; received_available: number; received_blocked: number; returned_available: number; returned_blocked: number; quantity_lost: number; quantity_in_transit: number }
export interface TransferHeader { id: string; tenant_id: string; status: 'planned' | 'in_transit' | 'completed' | 'cancelled'; revision: number; line_count: number; created_by: string; created_at: string; dispatched_by: string | null; dispatched_at: string | null; completed_by: string | null; completed_at: string | null; notes: string }
export interface TransferResult { operation_id: string; action: TransferAction; transfer_id: string; actor_id: string; accepted_at: string; reason: string; transfer: TransferHeader; lines: TransferLine[]; changes: { equipment_id: string; before: LocatedStock; after: LocatedStock }[] }
export interface TransferDetail { transfer: TransferHeader; lines: TransferLine[]; equipment: { equipment_id: string; stock: LocatedStock }[]; last_receipt: TransferResult | null }
export interface TransferItem { line_id: string; quantity_available?: number; quantity_blocked?: number; quantity?: number }
export const transferActions: Record<TransferAction, string> = { create: 'Transfer geplant', dispatch: 'Versendet', receive: 'Wareneingang', return_to_source: 'An Quelle zurückgenommen', resolve_loss: 'Verlust bestätigt', cancel: 'Plan storniert' }
export const transferStatus = { planned: 'Geplant', in_transit: 'Unterwegs', completed: 'Abgeschlossen', cancelled: 'Storniert' }
const fail = (): never => { throw new Error('Transferdaten sind unvollständig oder widersprüchlich. Bitte erneut laden.') }
const date = (v: unknown) => typeof v === 'string' && Number.isFinite(Date.parse(v))
export function parseTransferHeader(v: unknown, tenant: string): TransferHeader {
  if (!record(v) || !uuid(v.id) || v.tenant_id !== tenant || !Object.prototype.hasOwnProperty.call(transferStatus, String(v.status)) || !count(v.revision) || v.revision < 1 || !count(v.line_count) || v.line_count < 1 || !uuid(v.created_by) || !date(v.created_at) || typeof v.notes !== 'string') return fail()
  for (const prefix of ['dispatched', 'completed']) if (!(v[`${prefix}_by`] === null && v[`${prefix}_at`] === null || uuid(v[`${prefix}_by`]) && date(v[`${prefix}_at`]))) return fail()
  if (['in_transit', 'completed'].includes(String(v.status)) && !v.dispatched_by || v.status === 'completed' && !v.completed_by) return fail()
  return v as unknown as TransferHeader
}
function parseLine(v: unknown): TransferLine {
  if (!record(v) || !uuid(v.id) || !uuid(v.equipment_id) || !uuid(v.from_location_id) || !uuid(v.to_location_id) || v.from_location_id === v.to_location_id || !['available', 'blocked'].includes(String(v.stock_class)) || typeof v.equipment_name !== 'string' || typeof v.barcode !== 'string') return fail()
  for (const field of ['quantity', 'quantity_dispatched', 'received_available', 'received_blocked', 'returned_available', 'returned_blocked', 'quantity_lost', 'quantity_in_transit']) if (!count(v[field])) return fail()
  const l = v as unknown as TransferLine
  if (!l.quantity || l.quantity_dispatched > l.quantity || l.quantity_dispatched !== l.received_available + l.received_blocked + l.returned_available + l.returned_blocked + l.quantity_lost + l.quantity_in_transit) return fail()
  return l
}
function linesFor(v: unknown, header: TransferHeader) {
  if (!Array.isArray(v)) return fail()
  const lines = v.map(parseLine)
  if (lines.length !== header.line_count || new Set(lines.map(l => l.id)).size !== lines.length || lines.some(l => ['planned', 'cancelled'].includes(header.status) ? l.quantity_dispatched !== 0 : l.quantity_dispatched !== l.quantity) || header.status === 'completed' && lines.some(l => l.quantity_in_transit !== 0) || header.status === 'in_transit' && !lines.some(l => l.quantity_in_transit > 0)) return fail()
  return lines
}
export function parseTransferResult(v: unknown, tenant: string): TransferResult {
  if (!record(v) || !uuid(v.operation_id) || !uuid(v.transfer_id) || !uuid(v.actor_id) || !date(v.accepted_at) || typeof v.reason !== 'string' || !Object.prototype.hasOwnProperty.call(transferActions, String(v.action)) || !Array.isArray(v.changes)) return fail()
  const transfer = parseTransferHeader(v.transfer, tenant), lines = linesFor(v.lines, transfer)
  if (transfer.id !== v.transfer_id) return fail()
  const changes = v.changes.map(c => { if (!record(c) || !uuid(c.equipment_id)) return fail(); return { equipment_id: c.equipment_id, before: parseLocatedStock(c.before, c.equipment_id), after: parseLocatedStock(c.after, c.equipment_id) } })
  if (new Set(changes.map(c => c.equipment_id)).size !== changes.length || changes.some(c => !lines.some(l => l.equipment_id === c.equipment_id))) return fail()
  return { ...v, transfer, lines, changes } as TransferResult
}
export function parseTransferDetail(v: unknown, tenant: string): TransferDetail {
  if (!record(v) || !Array.isArray(v.equipment)) return fail()
  const transfer = parseTransferHeader(v.transfer, tenant), lines = linesFor(v.lines, transfer)
  const equipment = v.equipment.map(e => { if (!record(e) || !uuid(e.equipment_id)) return fail(); return { equipment_id: e.equipment_id, stock: parseLocatedStock(e.stock, e.equipment_id) } })
  if (new Set(equipment.map(e => e.equipment_id)).size !== equipment.length || equipment.length !== new Set(lines.map(l => l.equipment_id)).size || lines.some(l => !equipment.some(e => e.equipment_id === l.equipment_id))) return fail()
  const last_receipt = v.last_receipt === null ? null : parseTransferResult(v.last_receipt, tenant)
  if (last_receipt && (last_receipt.transfer_id !== transfer.id || last_receipt.transfer.revision > transfer.revision)) return fail()
  return { transfer, lines, equipment, last_receipt }
}
