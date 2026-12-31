import { api } from './api'
import { record, unwrapStock } from '../types/equipmentStock'
import { canMoveStock, uuid } from './locationStock'
import { canManageStock } from './equipmentStock'
import { useAuthStore } from '../stores/authStore'
import { caseRoot } from './flightcases'
import { draftSlot, parseCaseDraft, caseDraftFields } from './flightcaseDrafts'
import { assertFlightcaseOwner, readFlightcaseLocal, saveFlightcaseLocal, removeFlightcaseLocal, withFlightcaseLock, type FlightcaseOwner } from './flightcaseStorage'
import { caseCanonical, caseDate, caseQuantity, caseText, parseCaseObservation, parseCaseReceipt, parseCaseReport, parseCaseSnapshot, verifyCaseSnapshot, verifyCaseReport, type CaseReceipt, type CaseReport, type CaseSnapshot } from '../types/flightcases'
export interface PendingCase { kind: 'create' | 'replace' | 'archive' | 'check'; caseId: string | null; before: CaseSnapshot | null; command: Record<string, unknown>; uncertain: boolean; resolving?: boolean }
export type CaseAccepted = { pending: PendingCase; receipt: CaseReceipt | CaseReport }
function validate(scope: FlightcaseOwner, v: unknown): PendingCase {
  if (!record(v) || !['create', 'replace', 'archive', 'check'].includes(String(v.kind)) || typeof v.uncertain !== 'boolean' || v.resolving !== undefined && typeof v.resolving !== 'boolean' || !(v.caseId === null || uuid(v.caseId)) || !record(v.command) || !uuid(v.command.operation_id)) throw new Error('Gespeicherter Flightcase-Auftrag ist ungültig.')
  const before = v.before === null ? null : parseCaseSnapshot(v.before, scope.tenantId!), r = v.command
  if ((v.kind === 'create') !== (before === null) || (before?.case.id || null) !== v.caseId || before && r.expected_revision !== before.case.revision || v.kind !== 'create' && v.kind !== 'check' && r.action !== v.kind) throw new Error('Auftrag passt nicht zum gespeicherten Flightcase-Stand.')
  if (v.kind === 'create' || v.kind === 'replace') {
    if (!caseText(r.name, 255, true) || !caseText(r.barcode, 255, true) || !caseText(r.description, 2000) || !Array.isArray(r.items) || r.items.length > 500 || r.items.some(i => !record(i) || !uuid(i.equipment_id) || !caseQuantity(i.quantity) || i.quantity < 1) || new Set(r.items.map(i => i.equipment_id)).size !== r.items.length) throw new Error('Name, Barcode und eindeutige Artikel mit positiver Menge prüfen (maximal 500).')
  }
  if (v.kind === 'check') {
    if (!before || r.snapshot_sha256 !== before.sha256 || !Array.isArray(r.measurements) || r.measurements.length > 500 || !Array.isArray(r.observations) || r.observations.length > 1000 || !caseText(r.notes, 2000)) throw new Error('Prüfung passt nicht zur geladenen Inhaltsvorlage.')
    if (r.measurements.some(m => !record(m) || !uuid(m.equipment_id) || !(m.quantity === null || caseQuantity(m.quantity))) || new Set(r.measurements.map(m => m.equipment_id)).size !== r.measurements.length || before.items.some(item => !(r.measurements as Record<string, unknown>[]).some(m => m.equipment_id === item.equipment_id))) throw new Error('Alle Sollpositionen müssen eindeutig enthalten sein. Leere Mengen bleiben ungezählt.')
    r.observations.forEach(parseCaseObservation)
  }
  return { ...v, before } as unknown as PendingCase
}
export const pendingFlightcase = (scope: FlightcaseOwner) => readFlightcaseLocal(scope, 'pending', v => validate(scope, v))
async function verify(scope: FlightcaseOwner, p: PendingCase, raw: unknown): Promise<CaseReceipt | CaseReport> {
  if (p.before) await verifyCaseSnapshot(p.before)
  const r = p.command
  if (p.kind === 'check') {
    const report = parseCaseReport(raw, scope.tenantId!); await verifyCaseReport(report)
    const measured = r.measurements as { equipment_id: string; quantity: number | null }[]
    const observed = r.observations as { equipment_id: string | null }[]
    const expectedIds = new Set([...measured.map(m => m.equipment_id), ...observed.flatMap(o => o.equipment_id ? [o.equipment_id] : [])])
    if (report.operation_id !== r.operation_id || report.actor_id !== scope.userId || report.case_id !== p.caseId || caseCanonical(report.snapshot) !== caseCanonical(p.before) || report.notes !== r.notes || caseCanonical(report.observations) !== caseCanonical(r.observations) || report.lines.length !== expectedIds.size || [...expectedIds].some(id => !report.lines.some(line => line.equipment_id === id && line.actual_quantity === (measured.find(m => m.equipment_id === id)?.quantity ?? null)))) throw new Error('Prüfbericht passt nicht zu den gespeicherten Mengen und Kennungen. Auftrag bleibt unbestätigt.')
    return report
  }
  const receipt = parseCaseReceipt(raw, scope.tenantId!); await verifyCaseSnapshot(receipt.snapshot)
  const snapshot = receipt.snapshot, header = snapshot.case
  if (receipt.operation_id !== r.operation_id || receipt.actor_id !== scope.userId || receipt.action !== p.kind || p.caseId && header.id !== p.caseId || p.before && (header.revision <= p.before.case.revision || header.created_at !== p.before.case.created_at)) throw new Error('Bestätigung passt nicht zur gespeicherten Flightcase-Änderung.')
  if (p.kind === 'archive') {
    if (header.is_active || !p.before || header.name !== p.before.case.name || header.barcode !== p.before.case.barcode || header.description !== p.before.case.description || snapshot.items.length !== p.before.items.length || snapshot.items.some(i => !p.before!.items.some(b => b.equipment_id === i.equipment_id && b.quantity === i.quantity))) throw new Error('Archivbestätigung hat den erwarteten Inhalt verändert.')
  } else {
    const items = r.items as { equipment_id: string; quantity: number }[]
    if (!header.is_active || header.name !== r.name || header.barcode !== r.barcode || header.description !== r.description || snapshot.items.length !== items.length || items.some(i => !snapshot.items.some(s => s.equipment_id === i.equipment_id && s.quantity === i.quantity))) throw new Error('Gespeicherter Flightcase-Inhalt stimmt nicht mit der Änderung überein.')
  }
  return receipt
}
function clearMatchingDraft(scope: FlightcaseOwner, p: PendingCase) {
  if (p.kind === 'archive') return
  const mode = p.kind === 'check' ? 'check' : 'template', slot = draftSlot(mode, p.caseId || '')
  const draft = readFlightcaseLocal(scope, slot, v => parseCaseDraft(scope, v, mode, p.caseId || ''))
  if (!draft || caseCanonical(draft.snapshot) !== caseCanonical(p.before)) return
  const fields = caseDraftFields(draft)
  if (Object.keys(fields).every(key => caseCanonical(fields[key]) === caseCanonical(p.command[key]))) removeFlightcaseLocal(scope, slot)
}
async function retry(scope: FlightcaseOwner): Promise<CaseAccepted | null> {
  const p = pendingFlightcase(scope); if (!p) return null
  if (p.kind === 'check' ? !canMoveStock() : !canManageStock(useAuthStore.getState().token)) throw new Error('Keine Berechtigung für diese Flightcase-Aktion.')
  if (p.before) await verifyCaseSnapshot(p.before)
  if (p.resolving) return resolve(scope)
  assertFlightcaseOwner(scope); p.uncertain = true; saveFlightcaseLocal(scope, 'pending', p)
  const path = p.kind === 'create' ? `${caseRoot}/create-commands` : `${caseRoot}/${p.caseId}/${p.kind === 'check' ? 'checks' : 'commands'}`
  const raw = unwrapStock((await api.post(path, p.command, { authSession: scope, headers: { 'Idempotency-Key': String(p.command.operation_id) } })).data); assertFlightcaseOwner(scope); const receipt = await verify(scope, p, raw); assertFlightcaseOwner(scope)
  const accepted = { pending: p, receipt }; saveFlightcaseLocal(scope, 'accepted', accepted); clearMatchingDraft(scope, p); removeFlightcaseLocal(scope, 'pending'); return accepted
}
export interface CaseResolution { operation_id: string; case_id: string | null; tenant_id: string; actor_id: string; action: string; outcome: 'accepted' | 'cancelled'; resolved_at: string; command: Record<string, unknown>; receipt: CaseReceipt | CaseReport | null }
export async function parseCaseResolution(scope: FlightcaseOwner, p: PendingCase, raw: unknown): Promise<CaseResolution> {
  if (!record(raw) || raw.operation_id !== p.command.operation_id || raw.tenant_id !== scope.tenantId || raw.actor_id !== scope.userId || raw.case_id !== p.caseId || raw.action !== p.kind || !['accepted', 'cancelled'].includes(String(raw.outcome)) || !caseDate(raw.resolved_at) || caseCanonical(raw.command) !== caseCanonical(p.command)) throw new Error('Die Klärung passt nicht zum gespeicherten Auftrag. Er bleibt erhalten.')
  if (raw.outcome === 'cancelled' ? raw.receipt !== null : !raw.receipt) throw new Error('Ungültiger Klärungsbeleg.')
  if (raw.outcome === 'accepted') await verify(scope, p, raw.receipt)
  return raw as unknown as CaseResolution
}
async function resolve(scope: FlightcaseOwner): Promise<CaseAccepted | null> {
  const p = pendingFlightcase(scope); if (!p) return null
  p.resolving = true; saveFlightcaseLocal(scope, 'pending', p)
  const raw = unwrapStock((await api.post(`${caseRoot}/operations/${p.command.operation_id}/resolve`, { case_id: p.caseId, action: p.kind, command: p.command }, { authSession: scope })).data)
  const result = await parseCaseResolution(scope, p, raw); assertFlightcaseOwner(scope)
  saveFlightcaseLocal(scope, 'resolution', { pending: p, result })
  const accepted = result.receipt ? { pending: p, receipt: result.receipt } : null
  if (accepted) { saveFlightcaseLocal(scope, 'accepted', accepted); clearMatchingDraft(scope, p) }
  removeFlightcaseLocal(scope, 'pending'); return accepted
}
export const flightcaseCommands = {
  async resolution(scope: FlightcaseOwner) { const v = readFlightcaseLocal(scope, 'resolution', raw => { if (!record(raw)) throw new Error('Ungültiger Klärungsbeleg.'); return { pending: validate(scope, raw.pending), result: raw.result } }); return v ? parseCaseResolution(scope, v.pending, v.result) : null },
  resolve: (scope: FlightcaseOwner) => withFlightcaseLock(scope, () => resolve(scope)),
  retry: (scope: FlightcaseOwner) => withFlightcaseLock(scope, () => retry(scope)),
  send: (scope: FlightcaseOwner, kind: PendingCase['kind'], before: CaseSnapshot | null, fields: Record<string, unknown>) => withFlightcaseLock(scope, async () => {
    if (kind === 'check' ? !canMoveStock() : !canManageStock(useAuthStore.getState().token)) throw new Error('Keine Berechtigung für diese Flightcase-Aktion.')
    if (pendingFlightcase(scope)) throw new Error('Zuerst den gespeicherten Flightcase-Auftrag klären.')
    const p = validate(scope, { kind, before, caseId: before?.case.id || null, command: { ...fields, operation_id: crypto.randomUUID(), ...(before ? { expected_revision: before.case.revision } : {}), ...(['replace', 'archive'].includes(kind) ? { action: kind } : {}) }, uncertain: false })
    saveFlightcaseLocal(scope, 'pending', p); return retry(scope)
  }),
  async accepted(scope: FlightcaseOwner): Promise<CaseAccepted | null> { const saved = readFlightcaseLocal(scope, 'accepted', v => { if (!record(v)) throw new Error('Ungültiger lokaler Beleg.'); return { pending: validate(scope, v.pending), receipt: v.receipt } }); if (!saved) return null; const receipt = await verify(scope, saved.pending, saved.receipt); assertFlightcaseOwner(scope); return { pending: saved.pending, receipt } },
}
