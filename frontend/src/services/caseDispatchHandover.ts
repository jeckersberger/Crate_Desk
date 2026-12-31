import { api } from './api'
import { record, unwrapStock } from '../types/equipmentStock'
import { uuid } from './locationStock'
import { caseCanonical } from '../types/flightcases'
import { parseHandoverProtocol, verifyHandoverProtocol } from './handoverProtocols'
import { validCaseReference, type HandoverEvent, type HandoverProtocol } from '../types/handoverProtocol'
import type { DispatchReceipt } from '../types/caseDispatch'
import { assertDispatchOwner, readDispatchLocal, saveDispatchLocal, withDispatchLock, type DispatchOwner } from './caseDispatchStorage'
function instant(value: unknown): string | null {
  if (typeof value !== 'string') return null
  const m = /^(.*T\d{2}:\d{2}:\d{2})(?:\.(\d{1,9}))?(Z|[+-]\d{2}:\d{2})$/.exec(value)
  if (!m) return null
  const seconds = Date.parse(m[1] + m[3])
  return Number.isFinite(seconds) ? `${seconds}:${(m[2] || '').padEnd(9, '0')}` : null
}
export function parseDispatchEvents(receipt: DispatchReceipt, raw: unknown): HandoverEvent[] {
  const d = receipt.dispatch
  if (!d || !['checkout', 'return'].includes(receipt.action) || !Array.isArray(raw) || raw.length !== receipt.movements.length || new Set(raw.map(e => record(e) ? e.id : null)).size !== raw.length) throw new Error('Bestätigte Case-Bewegungen fehlen im Übergabejournal.')
  for (const e of raw) {
    if (!record(e)) throw new Error('Ungültiges Case-Ereignis.')
    const m = receipt.movements.find(m => m.result.operation_id === e.id), ref = e.case_reference
    if (!m || e.tenant_id !== receipt.tenant_id || e.user_id !== receipt.actor_id || e.project_id !== d.project_id || e.equipment_id !== m.equipment_id || e.action !== (receipt.action === 'checkout' ? 'checkout' : 'checkin') || e.quantity !== m.quantity || e.stock_revision !== m.result.stock_revision || e.from_location_id !== m.result.from_location_id || e.to_location_id !== m.result.to_location_id || e.allocation_id !== m.result.allocation.id || (!instant(e.timestamp) || instant(e.timestamp) !== instant(m.result.accepted_at)) || receipt.action === 'return' && e.disposition !== m.disposition || !validCaseReference(ref) || ref.dispatch_id !== d.id || ref.case_id !== d.case_id || ref.operation_id !== receipt.operation_id || ref.receipt_sha256 !== receipt.sha256 || ref.policy_revision !== d.policy.revision || d.check && (ref.check_id !== d.check.id || ref.check_sha256 !== d.check.sha256)) throw new Error('Übergabeereignis stimmt nicht mit dem bestätigten Case-Beleg überein.')
  }
  return raw as HandoverEvent[]
}
interface DispatchFinalization { session_id: string; request: { session_type: 'checkout' | 'checkin'; project_id: string; event_ids: string[]; signature_data?: string }; protocol: HandoverProtocol | null }
function read(s: DispatchOwner, receipt: DispatchReceipt, events: HandoverEvent[]): DispatchFinalization | null {
  return readDispatchLocal(s, `handover:${receipt.operation_id}`, raw => {
    if (!record(raw) || !uuid(raw.session_id) || !record(raw.request) || raw.request.session_type !== (receipt.action === 'checkout' ? 'checkout' : 'checkin') || raw.request.project_id !== receipt.dispatch?.project_id || caseCanonical(raw.request.event_ids) !== caseCanonical(events.map(e => e.id)) || raw.request.signature_data !== undefined && typeof raw.request.signature_data !== 'string') throw new Error('Gespeicherter Case-Abschluss passt nicht zu den bestätigten Ereignissen.')
    if (raw.protocol !== null) parseHandoverProtocol(raw.protocol, s.tenantId!, receipt.dispatch!.project_id, raw.session_id)
    return raw as unknown as DispatchFinalization
  })
}
async function verify(s: DispatchOwner, r: DispatchReceipt, events: HandoverEvent[], f: DispatchFinalization, raw: unknown) {
  const p = parseHandoverProtocol(raw, s.tenantId!, r.dispatch!.project_id, f.session_id); await verifyHandoverProtocol(p)
  if (!p.finalized_at || p.session.started_by !== s.userId || p.session.session_type !== f.request.session_type || (p.session.signature_data || '') !== (f.request.signature_data || '') || caseCanonical(p.events) !== caseCanonical(events)) throw new Error('Unterschriebener Case-Abschluss stimmt nicht mit den bestätigten Ereignissen überein.')
  assertDispatchOwner(s); return p
}
export const caseDispatchHandover = {
  async saved(s: DispatchOwner, receipt: DispatchReceipt, events: HandoverEvent[]) { parseDispatchEvents(receipt, events); const f = read(s, receipt, events); if (f?.protocol) await verify(s, receipt, events, f, f.protocol); return f },
  finalize: (s: DispatchOwner, receipt: DispatchReceipt, events: HandoverEvent[], signature?: string) => withDispatchLock(s, async () => {
    parseDispatchEvents(receipt, events)
    if (!events.length || receipt.actor_id !== s.userId) throw new Error('Nur die buchende Person kann diese bestätigten Bewegungen abschließen.')
    let f = read(s, receipt, events)
    if (!f) {
      if (signature && !signature.startsWith('data:image/png;base64,')) throw new Error('Ungültige Unterschrift.')
      f = { session_id: crypto.randomUUID(), request: { session_type: receipt.action === 'checkout' ? 'checkout' : 'checkin', project_id: receipt.dispatch!.project_id, event_ids: events.map(e => e.id), ...(signature ? { signature_data: signature.slice('data:image/png;base64,'.length) } : {}) }, protocol: null }
      saveDispatchLocal(s, `handover:${receipt.operation_id}`, f)
    }
    if (f.protocol) return verify(s, receipt, events, f, f.protocol)
    const raw = unwrapStock((await api.put(`/api/v1/scanner/sessions/${f.session_id}/finalize`, f.request, { authSession: s })).data)
    const protocol = await verify(s, receipt, events, f, raw); saveDispatchLocal(s, `handover:${receipt.operation_id}`, { ...f, protocol }); return protocol
  }),
}
