import { count, record } from '../types/equipmentStock'
import { bucket, uuid } from './locationStock'
import type { TransferDetail, TransferItem, TransferPlanLine, TransferResult } from '../types/stockTransfers'
export interface PendingTransfer { server: string; tenant: string; actor: string; before: TransferDetail | null; request: Record<string, unknown>; uncertain: boolean }
const fail = (): never => { throw new Error('Transferbestätigung passt nicht zur gespeicherten Buchung. Dieselbe Buchung erneut senden.') }
const planFields = ['equipment_id', 'from_location_id', 'to_location_id', 'stock_class', 'quantity'] as const
const counters = ['quantity_dispatched', 'received_available', 'received_blocked', 'returned_available', 'returned_blocked', 'quantity_lost', 'quantity_in_transit'] as const
const positive = (v: unknown) => count(v) && v > 0 && v <= 2147483647
export function validateTransferRequest(p: PendingTransfer) {
  const r = p.request, before = p.before
  if (!uuid(r.operation_id)) fail()
  if (!before) {
    if (typeof r.notes !== 'string' || new TextEncoder().encode(r.notes).length > 2000 || !Array.isArray(r.items) || !r.items.length || r.items.length > 200) fail()
    for (const l of r.items as unknown[]) if (!record(l) || !uuid(l.equipment_id) || !uuid(l.from_location_id) || !uuid(l.to_location_id) || l.from_location_id === l.to_location_id || !['available', 'blocked'].includes(String(l.stock_class)) || !positive(l.quantity)) fail()
    return
  }
  if (r.expected_revision !== before.transfer.revision || typeof r.reason !== 'string' || !r.reason.trim() || new TextEncoder().encode(r.reason).length > 2000 || !['dispatch', 'receive', 'return_to_source', 'resolve_loss', 'cancel'].includes(String(r.action))) fail()
  if (r.action === 'dispatch' || r.action === 'cancel') { if (before.transfer.status !== 'planned' || r.items !== undefined) fail() }
  else {
    if (before.transfer.status !== 'in_transit' || !Array.isArray(r.items) || !r.items.length) fail()
    const seen = new Set<string>()
    for (const i of r.items as TransferItem[]) {
      if (!record(i) || !uuid(i.line_id) || seen.has(i.line_id)) fail()
      seen.add(i.line_id); const line = before.lines.find(l => l.id === i.line_id)
      const n = r.action === 'resolve_loss' ? i.quantity : Number(i.quantity_available) + Number(i.quantity_blocked)
      if (!line || !positive(n) || Number(n) > line.quantity_in_transit || line.stock_class === 'blocked' && Number(i.quantity_available || 0) > 0 || (r.action === 'resolve_loss' ? i.quantity_available !== undefined || i.quantity_blocked !== undefined : !count(i.quantity_available) || !count(i.quantity_blocked) || i.quantity !== undefined)) fail()
    }
  }
  if (r.action === 'cancel') { if (r.expected_stock_revisions !== undefined) fail(); return }
  const affected = r.action === 'dispatch' ? before.lines : before.lines.filter(l => (r.items as TransferItem[]).some(i => i.line_id === l.id))
  const ids = new Set(affected.map(l => l.equipment_id))
  if (!Array.isArray(r.expected_stock_revisions) || r.expected_stock_revisions.length !== ids.size) fail()
  const seen = new Set<string>()
  for (const s of r.expected_stock_revisions as unknown[]) {
    if (!record(s) || !uuid(s.equipment_id) || seen.has(s.equipment_id) || !ids.has(s.equipment_id) || s.expected_revision !== before.equipment.find(e => e.equipment_id === s.equipment_id)?.stock.stock_revision) fail()
    seen.add((s as { equipment_id: string }).equipment_id)
  }
}
export function verifyTransfer(result: TransferResult, pending: PendingTransfer) {
  const { before, request: r } = pending, action = before ? r.action : 'create'
  if (result.operation_id !== r.operation_id || result.actor_id !== pending.actor || result.action !== action || result.transfer.tenant_id !== pending.tenant) fail()
  if (!before) {
    const plans = [...r.items as TransferPlanLine[]]
    if (result.transfer.status !== 'planned' || result.transfer.revision !== 1 || result.transfer.created_by !== pending.actor || result.transfer.notes !== r.notes || result.changes.length || result.lines.length !== plans.length) fail()
    for (const line of result.lines) { const index = plans.findIndex(p => planFields.every(f => p[f] === line[f])); if (index < 0) fail(); plans.splice(index, 1) }
    return
  }
  if (result.transfer_id !== before.transfer.id || result.transfer.revision !== before.transfer.revision + 1 || result.reason !== r.reason || result.lines.length !== before.lines.length || result.transfer.notes !== before.transfer.notes) fail()
  if (result.transfer.created_by !== before.transfer.created_by || result.transfer.created_at !== before.transfer.created_at || result.transfer.line_count !== before.transfer.line_count) fail()
  if (action === 'dispatch') { if (result.transfer.dispatched_by !== pending.actor || result.transfer.dispatched_at !== result.accepted_at) fail() }
  else if (result.transfer.dispatched_by !== before.transfer.dispatched_by || result.transfer.dispatched_at !== before.transfer.dispatched_at) fail()
  const items = (r.items || []) as TransferItem[], affected = new Set<string>()
  for (const old of before.lines) {
    const next = result.lines.find(l => l.id === old.id), i = items.find(i => i.line_id === old.id)
    if (!next || planFields.some(f => next[f] !== old[f]) || next.equipment_name !== old.equipment_name || next.barcode !== old.barcode) fail()
    const expected = { ...old }
    if (action === 'dispatch') { expected.quantity_dispatched = old.quantity; expected.quantity_in_transit = old.quantity; affected.add(old.equipment_id) }
    if (i) {
      affected.add(old.equipment_id)
      if (action === 'resolve_loss') { expected.quantity_lost += i.quantity!; expected.quantity_in_transit -= i.quantity! }
      else { const prefix = action === 'receive' ? 'received' : 'returned'; expected[`${prefix}_available`] += i.quantity_available!; expected[`${prefix}_blocked`] += i.quantity_blocked!; expected.quantity_in_transit -= i.quantity_available! + i.quantity_blocked! }
    }
    if (counters.some(f => next![f] !== expected[f])) fail()
  }
  const status = action === 'cancel' ? 'cancelled' : result.lines.some(l => l.quantity_in_transit > 0) ? 'in_transit' : 'completed'
  if (result.transfer.status !== status || result.changes.length !== affected.size || result.changes.some(c => !affected.has(c.equipment_id))) fail()
  if (status === 'completed' || status === 'cancelled') { if (result.transfer.completed_by !== pending.actor || result.transfer.completed_at !== result.accepted_at) fail() }
  else if (result.transfer.completed_by !== before.transfer.completed_by || result.transfer.completed_at !== before.transfer.completed_at) fail()
  for (const c of result.changes) {
    const frozen = before.equipment.find(e => e.equipment_id === c.equipment_id)!.stock
    if (c.before.stock_revision !== frozen.stock_revision || c.after.stock_revision !== frozen.stock_revision + 1) fail()
    for (const f of ['quantity_total', 'quantity_available', 'quantity_blocked', 'quantity_outstanding', 'quantity_in_transit', 'condition', 'status', 'is_active'] as const) if (c.before[f] !== frozen[f]) fail()
    if (c.after.quantity_outstanding !== frozen.quantity_outstanding || c.after.condition !== frozen.condition || c.after.is_active !== frozen.is_active) fail()
    let available = 0, blocked = 0, transit = 0, lost = 0
    const deltas = new Map<string, { available: number; blocked: number }>()
    for (const line of before.lines.filter(l => l.equipment_id === c.equipment_id)) {
      const i = items.find(i => i.line_id === line.id); const location = action === 'receive' ? line.to_location_id : line.from_location_id
      const delta = deltas.get(location) || { available: 0, blocked: 0 }
      if (action === 'dispatch') { delta[line.stock_class] -= line.quantity; transit += line.quantity }
      else if (i && action === 'resolve_loss') { lost += i.quantity!; transit -= i.quantity! }
      else if (i) { delta.available += i.quantity_available!; delta.blocked += i.quantity_blocked!; transit -= i.quantity_available! + i.quantity_blocked! }
      deltas.set(location, delta)
    }
    for (const d of deltas.values()) { available += d.available; blocked += d.blocked }
    if (c.after.quantity_total !== frozen.quantity_total - lost || c.after.quantity_available !== frozen.quantity_available + available || c.after.quantity_blocked !== frozen.quantity_blocked + blocked || c.after.quantity_in_transit !== frozen.quantity_in_transit + transit) fail()
    const status = ['retired', 'in_maintenance'].includes(frozen.status) ? frozen.status : c.after.quantity_available > 0 || c.after.quantity_total === 0 ? 'available' : c.after.quantity_blocked === c.after.quantity_total ? 'damaged' : c.after.quantity_outstanding > 0 ? 'checked_out' : c.after.quantity_in_transit > 0 ? 'in_transit' : 'damaged'
    if (c.after.status !== status || c.after.reconciliation_required) fail()
    const ids = new Set([null, ...frozen.locations.map(l => l.location_id), ...c.before.locations.map(l => l.location_id), ...c.after.locations.map(l => l.location_id), ...deltas.keys()])
    for (const id of ids) for (const kind of ['available', 'blocked'] as const) if (bucket(c.before, id, kind) !== bucket(frozen, id, kind) || bucket(c.after, id, kind) !== bucket(frozen, id, kind) + (id ? deltas.get(id)?.[kind] || 0 : 0)) fail()
  }
}
