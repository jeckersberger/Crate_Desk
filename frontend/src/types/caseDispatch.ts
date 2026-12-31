import { count, record } from './equipmentStock'
import { uuid, parseLocatedStock, type LocatedStock } from '../services/locationStock'
import { caseCanonical, caseDate, caseHash, caseText, parseCaseObservation, parseCaseSnapshot, verifyCaseSnapshot, type CaseObservation, type CaseSnapshot } from './flightcases'
export type RequirementLevel = 'mandatory' | 'recommended' | 'optional'
export const requirementLabels: Record<RequirementLevel, string> = { mandatory: 'Pflicht', recommended: 'Empfohlen', optional: 'Optional' }
export interface CasePolicyItem { equipment_id: string; requirement_level: RequirementLevel }
export interface CasePolicy { case_id: string; tenant_id: string; revision: number; case_type: string; items: CasePolicyItem[] }
export interface DispatchPlanLine { equipment_id: string; allocation_id: string; quantity: number; from_location_id: string | null }
export interface DispatchLine extends DispatchPlanLine { checked_out: number; returned: number; returned_damaged: number; outstanding: number }
export interface DispatchMeasured { equipment_id: string; quantity: number | null }
export interface DispatchDecision { equipment_id: string; requirement_level: RequirementLevel; expected_quantity: number; actual_quantity: number | null; bound_quantity: number; missing_quantity: number; severity: string; code: string }
export interface DispatchCheck { id: string; dispatch_id: string; dispatch_revision: number; actor_id: string; accepted_at: string; eligible: boolean; decisions: DispatchDecision[]; warning_ids: string[]; measurements: DispatchMeasured[]; observations: CaseObservation[]; sha256: string; manifest_json: string }
export interface CaseDispatch { id: string; tenant_id: string; case_id: string; project_id: string; actor_id: string; revision: number; status: 'draft' | 'prepared' | 'checked_out' | 'returned' | 'cancelled'; container_returned: boolean; created_at: string; updated_at: string; notes: string; snapshot: CaseSnapshot; policy: CasePolicy; lines: DispatchLine[]; check: DispatchCheck | null }
export interface DispatchReturn { equipment_id: string; quantity: number; disposition: 'serviceable' | 'damaged'; to_location_id: string | null }
export type DispatchAction = 'policy' | 'create' | 'replace' | 'prepare' | 'check' | 'checkout' | 'return' | 'cancel'
export interface DispatchMovement { equipment_id: string; quantity: number; disposition: string; result: { from_location_id: string | null; to_location_id: string | null; stock_revision: number; operation_id: string; action: string; allocation: { id: string; project_id: string; equipment_id: string; quantity: number; checked_out: number; returned: number; returned_damaged: number; outstanding: number; status: string }; quantity_available: number; quantity_blocked: number; accepted_at: string }; before: LocatedStock; after: LocatedStock }
export interface DispatchReceipt { operation_id: string; tenant_id: string; actor_id: string; action: DispatchAction; accepted_at: string; dispatch: CaseDispatch | null; policy: CasePolicy | null; movements: DispatchMovement[]; sha256: string; manifest_json: string }
export const dispatchStatuses = { draft: 'Entwurf', prepared: 'Vorbereitet', checked_out: 'Ausgegeben', returned: 'Zurück', cancelled: 'Abgebrochen' }
export const nullableLocation = (v: unknown) => v === null || uuid(v)
export const dispatchQuantity = (v: unknown): v is number => count(v) && v <= 1000000
const level = (v: unknown): v is RequirementLevel => typeof v === 'string' && Object.prototype.hasOwnProperty.call(requirementLabels, v)
const fail = (): never => { throw new Error('Case-Ausgabedaten sind unvollständig, widersprüchlich oder gehören zu einem anderen Konto.') }
const unique = <T>(rows: T[], key: (v: T) => string) => new Set(rows.map(key)).size === rows.length
export async function verifyDispatchManifest(v: { sha256: string; manifest_json: string }) {
  if (!caseHash(v.sha256) || typeof v.manifest_json !== 'string') return fail()
  const { sha256, manifest_json, ...fields } = v
  const digest = [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(manifest_json)))].map(n => n.toString(16).padStart(2, '0')).join('')
  if (sha256 !== digest || caseCanonical(JSON.parse(manifest_json)) !== caseCanonical(fields)) throw new Error('Prüfsumme der Case-Ausgabe stimmt nicht mit dem Beleg überein.')
}
export function parseCasePolicy(v: unknown, tenant: string, id?: string): CasePolicy {
  if (!record(v) || !uuid(v.case_id) || id && v.case_id !== id || v.tenant_id !== tenant || !count(v.revision) || !caseText(v.case_type, 255) || !Array.isArray(v.items) || v.items.length > 500 || v.items.some(i => !record(i) || !uuid(i.equipment_id) || !level(i.requirement_level)) || !unique(v.items, i => i.equipment_id)) return fail()
  return v as unknown as CasePolicy
}
export function parseDispatchPlan(v: unknown): DispatchPlanLine[] {
  if (!Array.isArray(v) || !v.length || v.length > 500 || v.some(l => !record(l) || !uuid(l.equipment_id) || !uuid(l.allocation_id) || !dispatchQuantity(l.quantity) || !l.quantity || !nullableLocation(l.from_location_id)) || !unique(v, l => l.equipment_id) || !unique(v, l => l.allocation_id)) return fail()
  return v as DispatchPlanLine[]
}
export function parseDispatchCheck(v: unknown, id: string): DispatchCheck {
  if (!record(v) || !uuid(v.id) || v.dispatch_id !== id || !count(v.dispatch_revision) || !v.dispatch_revision || !uuid(v.actor_id) || !caseDate(v.accepted_at) || typeof v.eligible !== 'boolean' || !Array.isArray(v.decisions) || !Array.isArray(v.warning_ids) || v.warning_ids.some(i => typeof i !== 'string' || !i) || !unique(v.warning_ids, i => i) || !Array.isArray(v.measurements) || v.measurements.length > 500 || !Array.isArray(v.observations) || v.observations.length > 1000 || !caseHash(v.sha256) || typeof v.manifest_json !== 'string') return fail()
  for (const d of v.decisions) if (!record(d) || !uuid(d.equipment_id) || !level(d.requirement_level) || !dispatchQuantity(d.expected_quantity) || !(d.actual_quantity === null || dispatchQuantity(d.actual_quantity)) || !dispatchQuantity(d.bound_quantity) || !dispatchQuantity(d.missing_quantity) || typeof d.severity !== 'string' || typeof d.code !== 'string') return fail()
  if (v.measurements.some(m => !record(m) || !uuid(m.equipment_id) || !(m.quantity === null || dispatchQuantity(m.quantity))) || !unique(v.measurements, m => m.equipment_id)) return fail()
  v.observations.forEach(parseCaseObservation)
  return v as unknown as DispatchCheck
}
export function parseCaseDispatch(v: unknown, tenant: string, id?: string): CaseDispatch {
  if (!record(v) || !uuid(v.id) || id && v.id !== id || v.tenant_id !== tenant || !uuid(v.case_id) || !uuid(v.project_id) || !uuid(v.actor_id) || !count(v.revision) || !v.revision || !Object.prototype.hasOwnProperty.call(dispatchStatuses, String(v.status)) || typeof v.container_returned !== 'boolean' || !caseDate(v.created_at) || !caseDate(v.updated_at) || !caseText(v.notes, 2000)) return fail()
  const snapshot = parseCaseSnapshot(v.snapshot, tenant); if (snapshot.case.id !== v.case_id) return fail()
  parseCasePolicy(v.policy, tenant, v.case_id); const lines = parseDispatchPlan(v.lines)
  for (const raw of lines) { const l = raw as DispatchLine; if (!snapshot.items.some(i => i.equipment_id === l.equipment_id) || ![l.checked_out, l.returned, l.returned_damaged, l.outstanding].every(dispatchQuantity) || l.checked_out > l.quantity || l.returned + l.returned_damaged + l.outstanding !== l.checked_out || ['draft', 'prepared', 'cancelled'].includes(String(v.status)) && l.checked_out !== 0 || ['checked_out', 'returned'].includes(String(v.status)) && l.checked_out !== l.quantity || v.status === 'returned' && l.outstanding !== 0) return fail() }
  if (v.status === 'returned' && !v.container_returned || ['draft', 'prepared', 'cancelled'].includes(String(v.status)) && v.container_returned) return fail()
  if (v.check !== null) { const check = parseDispatchCheck(v.check, v.id); if (check.dispatch_revision > v.revision) return fail(); validateDispatchDecision({ ...v, snapshot } as unknown as CaseDispatch, check) }
  return v as unknown as CaseDispatch
}
export function validateDispatchDecision(d: CaseDispatch, c: DispatchCheck) {
  if (c.measurements.length !== d.snapshot.items.length || d.snapshot.items.some(i => !c.measurements.some(m => m.equipment_id === i.equipment_id))) return fail()
  const decisions: { equipment_id: string; code: string; severity: string; requirement_level: RequirementLevel; actual: number | null; expected: number; bound: number }[] = d.snapshot.items.map(item => {
    const actual = c.measurements.find(m => m.equipment_id === item.equipment_id)!.quantity, bound = d.lines.find(l => l.equipment_id === item.equipment_id)?.quantity || 0, requirement = d.policy.items.find(i => i.equipment_id === item.equipment_id)?.requirement_level || 'mandatory'
    const code = actual === null ? 'uncounted' : actual !== bound ? 'binding' : actual < item.quantity ? 'missing' : 'ok'
    const severity = code === 'uncounted' || code === 'binding' ? 'blocker' : code === 'missing' ? requirement === 'mandatory' ? 'blocker' : requirement === 'recommended' ? 'warning' : 'info' : 'none'
    return { equipment_id: item.equipment_id, code: `${code}:${item.equipment_id}`, severity, requirement_level: requirement, actual, expected: item.quantity, bound }
  })
  c.observations.forEach((o, i) => { if (!o.equipment_id || !d.snapshot.items.some(item => item.equipment_id === o.equipment_id)) decisions.push({ equipment_id: o.equipment_id || '00000000-0000-0000-0000-000000000000', code: `observation:${i}`, severity: 'blocker', requirement_level: 'mandatory', actual: null, expected: 0, bound: 0 }) })
  if (c.decisions.length !== decisions.length || decisions.some(e => !c.decisions.some(v => v.code === e.code && v.equipment_id === e.equipment_id && v.severity === e.severity && v.requirement_level === e.requirement_level && v.actual_quantity === e.actual && v.expected_quantity === e.expected && v.bound_quantity === e.bound && v.missing_quantity === (e.actual === null ? 0 : Math.max(0, e.expected - e.actual)))) || c.eligible !== decisions.every(d => d.severity !== 'blocker') || caseCanonical([...c.warning_ids].sort()) !== caseCanonical(decisions.filter(d => d.severity === 'warning').map(d => d.code).sort())) return fail()
}
export async function verifyCaseDispatch(d: CaseDispatch) { await verifyCaseSnapshot(d.snapshot); if (d.check) await verifyDispatchManifest(d.check) }
export async function parseDispatchReceipt(v: unknown, tenant: string): Promise<DispatchReceipt> {
  if (!record(v) || !uuid(v.operation_id) || v.tenant_id !== tenant || !uuid(v.actor_id) || !['policy', 'create', 'replace', 'prepare', 'check', 'checkout', 'return', 'cancel'].includes(String(v.action)) || !caseDate(v.accepted_at) || !Array.isArray(v.movements) || !caseHash(v.sha256) || typeof v.manifest_json !== 'string') return fail()
  if (v.dispatch !== null) { const d = parseCaseDispatch(v.dispatch, tenant); await verifyCaseDispatch(d) }
  if (v.policy !== null) parseCasePolicy(v.policy, tenant)
  if (v.action === 'policy' ? v.dispatch !== null || v.policy === null || v.movements.length !== 0 : v.dispatch === null || v.policy !== null) return fail()
  for (const m of v.movements) {
    if (!record(m) || !uuid(m.equipment_id) || !dispatchQuantity(m.quantity) || !m.quantity || typeof m.disposition !== 'string' || !record(m.result) || !uuid(m.result.operation_id) || !count(m.result.stock_revision) || !caseDate(m.result.accepted_at) || !nullableLocation(m.result.from_location_id) || !nullableLocation(m.result.to_location_id) || !record(m.result.allocation) || !uuid(m.result.allocation.id) || m.result.allocation.equipment_id !== m.equipment_id) return fail()
    parseLocatedStock(m.before, m.equipment_id); parseLocatedStock(m.after, m.equipment_id)
  }
  await verifyDispatchManifest(v as unknown as DispatchReceipt)
  return v as unknown as DispatchReceipt
}
