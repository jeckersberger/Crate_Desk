import { api } from './api'
import { record, unwrapStock } from '../types/equipmentStock'
import { canManageStock } from './equipmentStock'
import { canMoveStock } from './locationStock'
import { useAuthStore } from '../stores/authStore'
import { caseCanonical, caseDate } from '../types/flightcases'
import type { HandoverEvent } from '../types/handoverProtocol'
import { parseCaseDispatch, type CaseDispatch, type DispatchReceipt } from '../types/caseDispatch'
import { parsePendingDispatch, verifyDispatchReceipt, type PendingDispatch } from './caseDispatchProof'
import { assertDispatchOwner, readDispatchLocal, removeDispatchLocal, saveDispatchLocal, withDispatchLock, type DispatchOwner } from './caseDispatchStorage'
import { dispatchRoot } from './caseDispatches'
import { parseDispatchEvents } from './caseDispatchHandover'
export interface DispatchAccepted { pending: PendingDispatch; receipt: DispatchReceipt; events: HandoverEvent[] }
export interface DispatchResolution { operation_id: string; tenant_id: string; actor_id: string; target_id: string | null; action: string; outcome: 'accepted' | 'cancelled'; resolved_at: string; command: Record<string, unknown>; receipt: DispatchReceipt | null }
export const pendingDispatch = (s: DispatchOwner) => readDispatchLocal(s, 'pending', v => parsePendingDispatch(s, v))
export function dispatchCountNeedsReview(s: DispatchOwner, d: CaseDispatch): boolean {
  const draft = readDispatchLocal(s, `draft:check:${d.id}`, v => {
    if (!record(v) || !Array.isArray(v.measurements) || !Array.isArray(v.observations)) throw new Error('Gespeicherte Inhaltsprüfung ist ungültig.')
    const before = parseCaseDispatch(v.before, s.tenantId!, d.id)
    if (v.measurements.some(m => !record(m) || typeof m.quantity !== 'string' || !/^\d{0,7}$/.test(m.quantity))) throw new Error('Gespeicherte Zählwerte sind ungültig.')
    return { before, measurements: v.measurements.map(m => ({ equipment_id: m.equipment_id, quantity: m.quantity === '' ? null : Number(m.quantity) })), observations: v.observations }
  })
  return !!draft && (!d.check || draft.before.revision !== d.revision || caseCanonical(draft.measurements) !== caseCanonical(d.check.measurements) || caseCanonical(draft.observations) !== caseCanonical(d.check.observations))
}
const physical = (p: PendingDispatch) => p.action === 'checkout' || p.action === 'return'
function permission(s: DispatchOwner, p: PendingDispatch) { assertDispatchOwner(s); if (['create', 'policy'].includes(p.action) ? !canManageStock(useAuthStore.getState().token) : !canMoveStock()) throw new Error('Keine Berechtigung für diese Case-Aktion.') }
async function accepted(s: DispatchOwner, p: PendingDispatch, raw: unknown, rawEvents: unknown): Promise<DispatchAccepted> {
  const receipt = await verifyDispatchReceipt(s, p, raw), events = physical(p) ? parseDispatchEvents(receipt, rawEvents) : []
  assertDispatchOwner(s); const result = { pending: p, receipt, events }
  saveDispatchLocal(s, `accepted:${receipt.operation_id}`, result); saveDispatchLocal(s, 'latest', result)
  if (p.draft && caseCanonical(readDispatchLocal(s, p.draft.slot, v => v)) === caseCanonical(p.draft.value)) removeDispatchLocal(s, p.draft.slot)
  // Clearing follows both immutable receipt persistence and confirmed event persistence.
  removeDispatchLocal(s, 'pending'); return result
}
async function retry(s: DispatchOwner): Promise<DispatchAccepted | null> {
  const p = pendingDispatch(s); if (!p) return null; permission(s, p)
  if (p.resolving) return resolve(s)
  const path = p.action === 'policy' ? `/api/v1/flightcases/${p.target}/policy` : p.action === 'create' ? `${dispatchRoot}/create-commands` : physical(p) ? `/api/v1/scanner/flightcase-dispatches/${p.target}/commands` : `${dispatchRoot}/${p.target}/commands`
  const raw = unwrapStock((await api.post(path, p.command, { authSession: s, headers: { 'Idempotency-Key': String(p.command.operation_id) } })).data); assertDispatchOwner(s)
  if (physical(p)) { if (!record(raw)) throw new Error('Bestätigte Case-Bewegungen fehlen.'); return accepted(s, p, raw.receipt, raw.events) }
  return accepted(s, p, raw, [])
}
export async function parseDispatchResolution(s: DispatchOwner, p: PendingDispatch, v: unknown): Promise<DispatchResolution> {
  if (!record(v) || v.operation_id !== p.command.operation_id || v.tenant_id !== s.tenantId || v.actor_id !== s.userId || v.target_id !== p.target || v.action !== p.action || !caseDate(v.resolved_at) || !['accepted', 'cancelled'].includes(String(v.outcome)) || caseCanonical(v.command) !== caseCanonical(p.command) || v.outcome === 'cancelled' && v.receipt !== null || v.outcome === 'accepted' && !v.receipt) throw new Error('Die Klärung gehört nicht zum gespeicherten Case-Auftrag. Er bleibt erhalten.')
  if (v.receipt) await verifyDispatchReceipt(s, p, v.receipt)
  return v as unknown as DispatchResolution
}
async function resolve(s: DispatchOwner): Promise<DispatchAccepted | null> {
  const p = pendingDispatch(s); if (!p) return null; permission(s, p); p.resolving = true; saveDispatchLocal(s, 'pending', p)
  const endpoint = physical(p) ? `/api/v1/scanner/flightcase-dispatch-operations/${p.command.operation_id}/resolve` : `${dispatchRoot}/operations/${p.command.operation_id}/resolve`
  const body = unwrapStock((await api.post(endpoint, { target_id: p.target, action: p.action, command: p.command }, { authSession: s })).data)
  if (physical(p) && !record(body)) throw new Error('Ungültiger Scanner-Klärungsbeleg.')
  const result = await parseDispatchResolution(s, p, physical(p) ? (body as Record<string, unknown>).resolution : body), events = physical(p) ? (body as Record<string, unknown>).events : []
  if (physical(p) && result.outcome === 'cancelled' && (!Array.isArray(events) || events.length)) throw new Error('Gesperrte Case-Buchung enthält unerwartete Übergabeereignisse.')
  assertDispatchOwner(s); saveDispatchLocal(s, 'resolution', { pending: p, result, events })
  if (result.receipt) return accepted(s, p, result.receipt, events)
  removeDispatchLocal(s, 'pending'); return null
}
export const caseDispatchCommands = {
  send: (s: DispatchOwner, frame: Omit<PendingDispatch, 'command' | 'resolving'>, fields: Record<string, unknown>) => withDispatchLock(s, async () => {
    if (pendingDispatch(s)) throw new Error('Zuerst den gespeicherten Case-Auftrag klären.')
    const p = parsePendingDispatch(s, { ...frame, command: { ...fields, operation_id: crypto.randomUUID() }, resolving: false }); permission(s, p)
    if (p.action === 'checkout' && dispatchCountNeedsReview(s, p.before!)) throw new Error('Lokale Zählwerte oder Kennungen wurden seit der bestätigten Prüfung geändert. Inhalt erneut verbindlich prüfen, bevor die Ausgabe gebucht wird.')
    if (p.draft && caseCanonical(readDispatchLocal(s, p.draft.slot, v => v)) !== caseCanonical(p.draft.value)) throw new Error('Der lokale Entwurf wurde geändert. Aktuelle Eingaben vor dem Buchen erneut prüfen.')
    saveDispatchLocal(s, 'pending', p); return retry(s)
  }),
  retry: (s: DispatchOwner) => withDispatchLock(s, () => retry(s)),
  resolve: (s: DispatchOwner) => withDispatchLock(s, () => resolve(s)),
  async accepted(s: DispatchOwner, operation?: string) {
    const saved = readDispatchLocal(s, operation ? `accepted:${operation}` : 'latest', raw => { if (!record(raw)) throw new Error('Ungültiger gespeicherter Case-Beleg.'); return { pending: parsePendingDispatch(s, raw.pending), receipt: raw.receipt, events: raw.events } })
    if (!saved) return null
    const receipt = await verifyDispatchReceipt(s, saved.pending, saved.receipt), events = physical(saved.pending) ? parseDispatchEvents(receipt, saved.events) : []
    assertDispatchOwner(s); return { pending: saved.pending, receipt, events }
  },
  async resolution(s: DispatchOwner) { const raw = readDispatchLocal(s, 'resolution', v => { if (!record(v)) throw new Error('Ungültige gespeicherte Klärung.'); return { pending: parsePendingDispatch(s, v.pending), result: v.result } }); return raw ? parseDispatchResolution(s, raw.pending, raw.result) : null },
}
