import { count, record } from '../types/equipmentStock'
import { bucket, parseLocatedStock, uuid, type LocatedStock } from './locationStock'
import { caseCanonical, caseText, parseCaseObservation, parseCaseSnapshot, type CaseSnapshot } from '../types/flightcases'
import { dispatchQuantity, nullableLocation, parseCaseDispatch, parseCasePolicy, parseDispatchPlan, parseDispatchReceipt, type CaseDispatch, type CasePolicy, type DispatchAction, type DispatchReceipt, type DispatchReturn } from '../types/caseDispatch'
import type { DispatchOwner } from './caseDispatchStorage'
import { sameWarehouseStock } from './warehouseBookingProof'
import { rentalUuidV5 } from './rentalOperations'
export interface PendingDispatch { action: DispatchAction; target: string | null; command: Record<string, unknown>; before: CaseDispatch | null; snapshot: CaseSnapshot | null; policy: CasePolicy | null; stocks: LocatedStock[]; resolving: boolean; draft?: { slot: string; value: unknown } }
const fail = (): never => { throw new Error('Case-Ausgabebestätigung passt nicht zum gespeicherten Auftrag. Auftrag bleibt erhalten.') }
const equivalentLines = (a: unknown, b: unknown) => caseCanonical((a as { equipment_id: string }[]).map(v => ({ ...v })).sort((x, y) => x.equipment_id.localeCompare(y.equipment_id))) === caseCanonical((b as { equipment_id: string }[]).map(v => ({ ...v })).sort((x, y) => x.equipment_id.localeCompare(y.equipment_id)))
const planOnly = (d: CaseDispatch) => d.lines.map(({ equipment_id, allocation_id, quantity, from_location_id }) => ({ equipment_id, allocation_id, quantity, from_location_id }))
export function parsePendingDispatch(s: DispatchOwner, v: unknown): PendingDispatch {
  if (!record(v) || !['policy', 'create', 'replace', 'prepare', 'check', 'checkout', 'return', 'cancel'].includes(String(v.action)) || !(v.target === null || uuid(v.target)) || !record(v.command) || !uuid(v.command.operation_id) || typeof v.resolving !== 'boolean' || !Array.isArray(v.stocks)) return fail()
  if (v.draft !== undefined && (!record(v.draft) || typeof v.draft.slot !== 'string' || !v.draft.slot.startsWith('draft:') || !(v.draft.value === null || record(v.draft.value)))) return fail()
  const before = v.before === null ? null : parseCaseDispatch(v.before, s.tenantId!), snapshot = v.snapshot === null ? null : parseCaseSnapshot(v.snapshot, s.tenantId!), policy = v.policy === null ? null : parseCasePolicy(v.policy, s.tenantId!)
  const r = v.command, action = v.action as DispatchAction, stocks = v.stocks.map(stock => { if (!record(stock) || !uuid(stock.equipment_id)) return fail(); return parseLocatedStock(stock, stock.equipment_id) })
  const keys: Record<DispatchAction, string[]> = { policy: ['expected_revision', 'expected_case_revision', 'case_type', 'items'], create: ['case_id', 'project_id', 'expected_case_revision', 'expected_policy_revision', 'lines', 'notes'], replace: ['action', 'expected_revision', 'lines', 'notes'], prepare: ['action', 'expected_revision'], cancel: ['action', 'expected_revision'], check: ['action', 'expected_revision', 'measurements', 'observations'], checkout: ['action', 'expected_revision', 'check_id', 'check_sha256', 'acknowledged_warning_ids', 'expected_stock_revisions'], return: ['action', 'expected_revision', 'returns', 'container_returned', 'expected_stock_revisions'] }
  if (Object.keys(r).some(k => k !== 'operation_id' && !keys[action].includes(k)) || keys[action].some(k => !Object.prototype.hasOwnProperty.call(r, k))) return fail()
  if (new Set(stocks.map(x => x.equipment_id)).size !== stocks.length) return fail()
  if (action === 'policy' || action === 'create') {
    if (before || !snapshot || !policy || snapshot.case.id !== policy.case_id || r.expected_case_revision !== snapshot.case.revision) return fail()
    if (action === 'policy') {
      if (v.target !== policy.case_id || r.expected_revision !== policy.revision || !caseText(r.case_type, 255, true) || !Array.isArray(r.items)) return fail()
      const proposed = parseCasePolicy({ ...policy, case_type: r.case_type, items: r.items }, s.tenantId!)
      if (proposed.items.length !== snapshot.items.length || snapshot.items.some(i => !proposed.items.some(p => p.equipment_id === i.equipment_id))) return fail()
    } else if (v.target !== null || r.case_id !== snapshot.case.id || !uuid(r.project_id) || r.expected_policy_revision !== policy.revision || !caseText(r.notes, 2000)) return fail()
  } else if (!before || v.target !== before.id || r.action !== action || r.expected_revision !== before.revision) return fail()
  if (action === 'create' || action === 'replace') {
    const lines = parseDispatchPlan(r.lines), expected = snapshot || before?.snapshot
    if (!expected || lines.some(l => !expected.items.some(i => i.equipment_id === l.equipment_id)) || action === 'replace' && (before?.status !== 'draft' || !caseText(r.notes, 2000))) return fail()
  }
  if (action === 'prepare' && before?.status !== 'draft' || action === 'cancel' && !['draft', 'prepared'].includes(before?.status || '')) return fail()
  if (action === 'check') {
    if (before?.status !== 'prepared' || !Array.isArray(r.measurements) || !Array.isArray(r.observations) || r.observations.length > 1000 || r.measurements.length !== before.snapshot.items.length || r.measurements.some(m => !record(m) || !uuid(m.equipment_id) || !(m.quantity === null || dispatchQuantity(m.quantity))) || new Set(r.measurements.map(m => m.equipment_id)).size !== r.measurements.length || before.snapshot.items.some(i => !(r.measurements as { equipment_id: string }[]).some(m => m.equipment_id === i.equipment_id))) return fail()
    r.observations.forEach(parseCaseObservation)
  }
  if (action === 'checkout') {
    if (before?.status !== 'prepared' || !before.check?.eligible || before.check.dispatch_revision !== before.revision || r.check_id !== before.check.id || r.check_sha256 !== before.check.sha256 || !Array.isArray(r.acknowledged_warning_ids) || caseCanonical([...r.acknowledged_warning_ids].sort()) !== caseCanonical([...before.check.warning_ids].sort())) return fail()
  }
  if (action === 'return') {
    if (before?.status !== 'checked_out' || typeof r.container_returned !== 'boolean' || !Array.isArray(r.returns) || r.returns.length > 500 || !r.returns.length && !r.container_returned || r.returns.some(i => !record(i) || !uuid(i.equipment_id) || !dispatchQuantity(i.quantity) || !i.quantity || !['serviceable', 'damaged'].includes(String(i.disposition)) || !nullableLocation(i.to_location_id) || i.quantity > (before.lines.find(l => l.equipment_id === i.equipment_id)?.outstanding || 0)) || new Set(r.returns.map(i => i.equipment_id)).size !== r.returns.length) return fail()
  }
  if (action === 'checkout' || action === 'return') {
    const ids = action === 'checkout' ? before!.lines.map(l => l.equipment_id) : (r.returns as DispatchReturn[]).map(l => l.equipment_id)
    if (!Array.isArray(r.expected_stock_revisions) || r.expected_stock_revisions.length !== ids.length || stocks.length !== ids.length || ids.some(id => !stocks.some(stock => stock.equipment_id === id) || !(r.expected_stock_revisions as { equipment_id: string; expected_revision: number }[]).some(x => x.equipment_id === id && x.expected_revision === stocks.find(stock => stock.equipment_id === id)!.stock_revision))) return fail()
  }
  return { ...v, before, snapshot, policy, stocks } as unknown as PendingDispatch
}
export async function verifyDispatchReceipt(s: DispatchOwner, p: PendingDispatch, raw: unknown): Promise<DispatchReceipt> {
  const r = await parseDispatchReceipt(raw, s.tenantId!), c = p.command, d = r.dispatch, before = p.before
  if (r.operation_id !== c.operation_id || r.actor_id !== s.userId || r.action !== p.action) return fail()
  if (p.action === 'policy') {
    if (!r.policy || r.policy.case_id !== p.target || r.policy.revision !== p.policy!.revision + 1 || r.policy.case_type !== c.case_type || !equivalentLines(r.policy.items, c.items)) return fail()
    return r
  }
  if (!d) return fail()
  if (p.action === 'create') {
    if (caseCanonical(d.snapshot.case) !== caseCanonical(p.snapshot!.case) || !equivalentLines(d.snapshot.items.map(i => ({ equipment_id: i.equipment_id, quantity: i.quantity })), p.snapshot!.items.map(i => ({ equipment_id: i.equipment_id, quantity: i.quantity }))) || caseCanonical(d.policy) !== caseCanonical(p.policy)) return fail()
    if (d.case_id !== c.case_id || d.project_id !== c.project_id || d.actor_id !== s.userId || d.revision !== 1 || d.status !== 'draft' || d.created_at !== r.accepted_at || d.updated_at !== r.accepted_at || d.notes !== c.notes || d.snapshot.case.revision !== c.expected_case_revision || d.policy.revision !== c.expected_policy_revision || !equivalentLines(planOnly(d), c.lines) || d.lines.some(l => l.checked_out || l.returned || l.returned_damaged || l.outstanding) || d.check !== null || d.container_returned || r.movements.length) return fail()
    return r
  }
  if (!before || d.id !== before.id || d.case_id !== before.case_id || d.project_id !== before.project_id || d.actor_id !== before.actor_id || d.created_at !== before.created_at || d.updated_at !== r.accepted_at || d.revision !== before.revision + 1) return fail()
  if (p.action !== 'prepare' && (caseCanonical(d.snapshot) !== caseCanonical(before.snapshot) || caseCanonical(d.policy) !== caseCanonical(before.policy))) return fail()
  if (p.action === 'replace') { if (!equivalentLines(planOnly(d), c.lines) || d.notes !== c.notes || d.status !== 'draft' || d.lines.some(l => l.checked_out || l.outstanding || l.returned || l.returned_damaged)) return fail() }
  else if (!equivalentLines(planOnly(d), planOnly(before)) || d.notes !== before.notes) return fail()
  if (p.action === 'check') {
    if (!d.check || d.check.actor_id !== s.userId || d.check.dispatch_revision !== d.revision || d.check.accepted_at !== r.accepted_at || !equivalentLines(d.check.measurements, c.measurements) || caseCanonical(d.check.observations) !== caseCanonical(c.observations)) return fail()
  } else if (p.action !== 'prepare' && caseCanonical(d.check) !== caseCanonical(before.check)) return fail()
  for (const next of d.lines) {
    const old = before.lines.find(l => l.equipment_id === next.equipment_id)
    if (p.action === 'replace') continue
    if (!old) return fail()
    const returned = p.action === 'return' ? (c.returns as DispatchReturn[]).find(i => i.equipment_id === next.equipment_id) : undefined
    if (next.checked_out !== old.checked_out + (p.action === 'checkout' ? old.quantity : 0) || next.returned !== old.returned + (returned?.disposition === 'serviceable' ? returned.quantity : 0) || next.returned_damaged !== old.returned_damaged + (returned?.disposition === 'damaged' ? returned.quantity : 0) || next.outstanding !== old.outstanding + (p.action === 'checkout' ? old.quantity : -(returned?.quantity || 0))) return fail()
  }
  const container = before.container_returned || p.action === 'return' && c.container_returned === true
  const status = p.action === 'cancel' ? 'cancelled' : p.action === 'prepare' || p.action === 'check' ? 'prepared' : p.action === 'checkout' ? 'checked_out' : p.action === 'return' ? container && d.lines.every(l => !l.outstanding) ? 'returned' : 'checked_out' : 'draft'
  if (d.status !== status || d.container_returned !== container) return fail()
  const affected = p.action === 'checkout' ? before.lines.map(l => ({ ...l, disposition: '', location: l.from_location_id })) : p.action === 'return' ? (c.returns as DispatchReturn[]).map(l => ({ ...l, location: l.to_location_id })) : []
  if (r.movements.length !== affected.length || new Set(r.movements.map(m => m.equipment_id)).size !== r.movements.length) return fail()
  for (const m of r.movements) {
    const item = affected.find(i => i.equipment_id === m.equipment_id), frozen = p.stocks.find(stock => stock.equipment_id === m.equipment_id)
    const old = parseLocatedStock(m.before, m.equipment_id), next = parseLocatedStock(m.after, m.equipment_id), out = p.action === 'checkout'
    if (!item || !frozen || !sameWarehouseStock(old, frozen) || m.quantity !== item.quantity || m.disposition !== item.disposition || next.stock_revision !== old.stock_revision + 1 || next.quantity_total !== old.quantity_total || next.quantity_in_transit !== old.quantity_in_transit || next.condition !== old.condition || next.is_active !== old.is_active || next.reconciliation_required) return fail()
    const available = out ? -item.quantity : item.disposition === 'serviceable' ? item.quantity : 0, blocked = !out && item.disposition === 'damaged' ? item.quantity : 0
    if (next.quantity_available !== old.quantity_available + available || next.quantity_blocked !== old.quantity_blocked + blocked || next.quantity_outstanding !== old.quantity_outstanding + (out ? item.quantity : -item.quantity)) return fail()
    const status = ['in_maintenance', 'retired'].includes(old.status) ? old.status : next.quantity_available > 0 || next.quantity_total === 0 ? 'available' : next.quantity_blocked === next.quantity_total ? 'damaged' : next.quantity_outstanding > 0 ? 'checked_out' : next.quantity_in_transit > 0 ? 'in_transit' : 'damaged'
    if (next.status !== status || next.prepared_remaining !== old.prepared_remaining - (out ? item.quantity : 0) || m.result.operation_id !== await rentalUuidV5(r.operation_id, `case-movement:${m.equipment_id}`)) return fail()
    const locations = new Set([null, ...old.locations.map(l => l.location_id), ...next.locations.map(l => l.location_id)])
    for (const id of locations) if (bucket(next, id, 'available') !== bucket(old, id, 'available') + (id === item.location ? available : 0) || bucket(next, id, 'blocked') !== bucket(old, id, 'blocked') + (id === item.location ? blocked : 0)) return fail()
    const a = m.result.allocation, line = before.lines.find(l => l.equipment_id === item.equipment_id)!
    if (a.id !== line.allocation_id || a.project_id !== before.project_id || a.equipment_id !== item.equipment_id || ![a.quantity, a.checked_out, a.returned, a.returned_damaged, a.outstanding].every(count) || a.checked_out > a.quantity || a.checked_out !== a.returned + a.returned_damaged + a.outstanding || m.result.action !== (out ? 'checkout' : 'checkin') || m.result.stock_revision !== next.stock_revision || m.result.quantity_available !== next.quantity_available || m.result.quantity_blocked !== next.quantity_blocked || m.result.from_location_id !== (out ? item.location : null) || m.result.to_location_id !== (out ? null : item.location)) return fail()
  }
  return r
}
