import axios from 'axios'
import { api } from './api'
import { assertCountSelection, type CountSelectionOwner } from './countEquipment'
import { canMoveStock, parseLocatedStock, uuid, type LocatedStock } from './locationStock'
import { count, record, unwrapStock } from '../types/equipmentStock'
import { caseCanonical, caseDate } from '../types/flightcases'
import { parseWarehouseCommand, parseWarehouseReceipt, validateWarehouseStock, verifyWarehouseReceipt, type WarehouseCommand, type WarehouseReceipt } from './warehouseBookingProof'
import { parseWarehouseDraft, readWarehouseLocal, removeWarehouseLocal, saveWarehouseLocal, warehouseLock } from './warehouseBookingStorage'
export interface PendingWarehouse { before: LocatedStock; command: WarehouseCommand; resolving: boolean }
export interface WarehouseResolution { operation_id: string; tenant_id: string; equipment_id: string; actor_id: string; action: string; outcome: 'accepted' | 'cancelled'; resolved_at: string; command: WarehouseCommand; receipt: WarehouseReceipt | null }
const path = (id: string) => { if (!uuid(id)) throw new Error('Ungültiger Artikel.'); return `/api/v1/equipment/${id}` }
function parsePending(v: unknown, id: string): PendingWarehouse {
  if (!record(v) || typeof v.resolving !== 'boolean') throw new Error('Gespeicherter Buchungsauftrag ist ungültig.')
  const before = parseLocatedStock(v.before, id), command = parseWarehouseCommand(v.command); validateWarehouseStock(before, command)
  return { before, command, resolving: v.resolving }
}
export const pendingWarehouse = (s: CountSelectionOwner, id: string) => readWarehouseLocal(s, `pending:${id}`, v => parsePending(v, id))
function writePermission(s: CountSelectionOwner) { assertCountSelection(s); if (!canMoveStock()) throw new Error('Keine Berechtigung für Lagerbuchungen.') }
function archive(s: CountSelectionOwner, id: string, p: PendingWarehouse, receipt: WarehouseReceipt) {
  // Persist the accepted proof before removing the outbox, independently of refresh.
  saveWarehouseLocal(s, `receipt:${receipt.operation_id}`, { pending: p, receipt })
  saveWarehouseLocal(s, `accepted:${id}`, { pending: p, receipt })
  removeWarehouseLocal(s, `draft:${id}`)
  removeWarehouseLocal(s, `pending:${id}`)
}
async function retry(s: CountSelectionOwner, id: string): Promise<WarehouseReceipt | null> {
  writePermission(s); const p = pendingWarehouse(s, id); if (!p) return null
  if (p.resolving) return resolve(s, id)
  const raw = unwrapStock((await api.post(`${path(id)}/warehouse-commands`, p.command, { authSession: s, headers: { 'Idempotency-Key': p.command.operation_id } })).data)
  assertCountSelection(s); const receipt = await verifyWarehouseReceipt(s, p.before, p.command, raw); assertCountSelection(s); archive(s, id, p, receipt); return receipt
}
export async function parseWarehouseResolution(s: CountSelectionOwner, id: string, p: PendingWarehouse, v: unknown): Promise<WarehouseResolution> {
  if (!record(v) || v.operation_id !== p.command.operation_id || v.tenant_id !== s.tenantId || v.equipment_id !== id || v.actor_id !== s.userId || v.action !== p.command.action || !caseDate(v.resolved_at) || !['accepted', 'cancelled'].includes(String(v.outcome)) || caseCanonical(v.command) !== caseCanonical(p.command) || v.outcome === 'cancelled' && v.receipt !== null || v.outcome === 'accepted' && !v.receipt) throw new Error('Klärungsbeleg passt nicht zum gespeicherten Auftrag. Auftrag bleibt erhalten.')
  if (v.outcome === 'accepted') await verifyWarehouseReceipt(s, p.before, p.command, v.receipt)
  return v as unknown as WarehouseResolution
}
async function resolve(s: CountSelectionOwner, id: string): Promise<WarehouseReceipt | null> {
  writePermission(s); const p = pendingWarehouse(s, id); if (!p) return null
  p.resolving = true; saveWarehouseLocal(s, `pending:${id}`, p)
  const raw = unwrapStock((await api.post(`${path(id)}/warehouse-operations/${p.command.operation_id}/resolve`, { command: p.command }, { authSession: s })).data)
  const result = await parseWarehouseResolution(s, id, p, raw); assertCountSelection(s)
  saveWarehouseLocal(s, `resolution:${id}`, { pending: p, result })
  if (result.receipt) archive(s, id, p, result.receipt)
  else removeWarehouseLocal(s, `pending:${id}`)
  return result.receipt
}
export const warehouseBookings = {
  async snapshot(s: CountSelectionOwner, id: string) { assertCountSelection(s); const v = unwrapStock((await api.get(`${path(id)}/stock`, { authSession: s })).data); assertCountSelection(s); return parseLocatedStock(v, id) },
  send: (s: CountSelectionOwner, before: LocatedStock, fields: Omit<WarehouseCommand, 'operation_id' | 'expected_revision'>) => warehouseLock(s, before.equipment_id, async () => {
    writePermission(s); const id = before.equipment_id
    if (pendingWarehouse(s, id)) throw new Error('Zuerst den offenen Auftrag für diesen Artikel klären.')
    const command = parseWarehouseCommand({ ...fields, operation_id: crypto.randomUUID(), expected_revision: before.stock_revision }); validateWarehouseStock(before, command)
    const draft = readWarehouseLocal(s, `draft:${id}`, parseWarehouseDraft)
    if (draft && (draft.action !== command.action || (draft.location === 'unassigned' ? null : draft.location) !== command.location_id || Number(draft.quantity) !== command.quantity || draft.condition !== command.condition || draft.reason.trim() !== command.reason || draft.reference.trim() !== command.reference)) throw new Error('Der gespeicherte Entwurf wurde geändert. Vor dem Buchen die aktuelle Eingabe erneut prüfen.')
    saveWarehouseLocal(s, `pending:${id}`, { before, command, resolving: false }); return retry(s, id)
  }),
  retry: (s: CountSelectionOwner, id: string) => warehouseLock(s, id, () => retry(s, id)),
  resolve: (s: CountSelectionOwner, id: string) => warehouseLock(s, id, () => resolve(s, id)),
  async accepted(s: CountSelectionOwner, id: string) {
    const v = readWarehouseLocal(s, `accepted:${id}`, raw => { if (!record(raw)) throw new Error('Lokaler Beleg ist ungültig.'); return { pending: parsePending(raw.pending, id), receipt: raw.receipt } })
    if (!v) return null; const receipt = await verifyWarehouseReceipt(s, v.pending.before, v.pending.command, v.receipt); assertCountSelection(s); return receipt
  },
  async resolution(s: CountSelectionOwner, id: string) {
    const v = readWarehouseLocal(s, `resolution:${id}`, raw => { if (!record(raw)) throw new Error('Lokale Klärung ist ungültig.'); return { pending: parsePending(raw.pending, id), result: raw.result } })
    return v ? parseWarehouseResolution(s, id, v.pending, v.result) : null
  },
  async history(s: CountSelectionOwner, id: string, page: number) {
    assertCountSelection(s); if (!count(page) || page < 1) throw new Error('Ungültige Belegseite.')
    const raw: unknown = (await api.get(`${path(id)}/warehouse-history`, { authSession: s, params: { page, per_page: 20 }, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (v: unknown) => record(v) && !v.error ? { data: v.data, meta: v.meta } : v] })).data
    assertCountSelection(s)
    if (!record(raw) || !Array.isArray(raw.data) || !record(raw.meta) || raw.meta.page !== page || raw.meta.per_page !== 20 || !(count(raw.meta.total) || raw.meta.total === undefined && !raw.data.length)) throw new Error('Belegliste ist unvollständig.')
    const total = Number(raw.meta.total || 0)
    if (raw.data.length !== Math.min(20, Math.max(0, total - (page - 1) * 20))) throw new Error('Belegseite ist unvollständig.')
    const items = await Promise.all(raw.data.map(v => parseWarehouseReceipt(v, s.tenantId!, id))); assertCountSelection(s)
    if (new Set(items.map(i => i.operation_id)).size !== items.length) throw new Error('Belegseite enthält doppelte Buchungen.')
    return { items, total }
  },
}
