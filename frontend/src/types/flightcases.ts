import { count, record } from './equipmentStock'
import { uuid } from '../services/locationStock'
export interface FlightcaseHeader { id: string; tenant_id: string; name: string; barcode: string; description: string; is_active: boolean; revision: number; created_at: string; updated_at: string }
export interface CaseIdentity { equipment_id: string; name: string; barcode: string; rfid: { equipment_id: string; rfid_tag: string | null; rfid_revision: number } }
export interface CaseItem extends CaseIdentity { quantity: number }
export interface CaseSnapshot { case: FlightcaseHeader; items: CaseItem[]; sha256: string; manifest_json: string }
export interface CaseObservation { kind: 'barcode' | 'rfid'; value: string; equipment_id: string | null; rfid_revision?: number }
export interface CaseLine extends CaseIdentity { expected_quantity: number; actual_quantity: number | null; missing_quantity: number; extra_quantity: number }
export interface CaseReport { id: string; operation_id: string; tenant_id: string; case_id: string; actor_id: string; accepted_at: string; status: 'complete' | 'incomplete'; snapshot: CaseSnapshot; lines: CaseLine[]; observations: CaseObservation[]; notes: string; sha256: string; manifest_json: string }
export interface CaseReceipt { operation_id: string; actor_id: string; action: 'create' | 'replace' | 'archive'; accepted_at: string; snapshot: CaseSnapshot }
export const caseCanonical = (v: unknown): string => Array.isArray(v) ? `[${v.map(caseCanonical).join(',')}]` : record(v) ? `{${Object.keys(v).sort().map(k => `${JSON.stringify(k)}:${caseCanonical(v[k])}`).join(',')}}` : JSON.stringify(v)
export const caseText = (v: unknown, max: number, required = false): v is string => typeof v === 'string' && new TextEncoder().encode(v).length <= max && (!required || !!v.trim())
export const caseDate = (v: unknown): v is string => typeof v === 'string' && Number.isFinite(Date.parse(v))
export const caseQuantity = (v: unknown): v is number => count(v) && v <= 1000000
export const caseHash = (v: unknown): v is string => typeof v === 'string' && /^[0-9a-f]{64}$/.test(v)
const fail = (): never => { throw new Error('Flightcase-Daten sind unvollständig, widersprüchlich oder gehören zu einem anderen Konto.') }
export function parseCaseHeader(v: unknown, tenant: string): FlightcaseHeader {
  if (!record(v) || !uuid(v.id) || v.tenant_id !== tenant || !caseText(v.name, 255, true) || !caseText(v.barcode, 255, true) || !caseText(v.description, 2000) || typeof v.is_active !== 'boolean' || !count(v.revision) || !v.revision || !caseDate(v.created_at) || !caseDate(v.updated_at)) return fail()
  return v as unknown as FlightcaseHeader
}
function identity(v: unknown): CaseIdentity {
  if (!record(v) || !uuid(v.equipment_id) || !caseText(v.name, 10000, true) || typeof v.barcode !== 'string' || !record(v.rfid) || v.rfid.equipment_id !== v.equipment_id || !count(v.rfid.rfid_revision) || !(v.rfid.rfid_tag === null || caseText(v.rfid.rfid_tag, 255, true))) return fail()
  return v as unknown as CaseIdentity
}
export function parseCaseSnapshot(v: unknown, tenant: string): CaseSnapshot {
  if (!record(v) || !Array.isArray(v.items) || v.items.length > 500 || !caseHash(v.sha256) || typeof v.manifest_json !== 'string') return fail()
  parseCaseHeader(v.case, tenant)
  for (const item of v.items) { identity(item); if (!record(item) || !caseQuantity(item.quantity) || !item.quantity) return fail() }
  if (new Set(v.items.map(item => item.equipment_id)).size !== v.items.length) return fail()
  return v as unknown as CaseSnapshot
}
export function parseCaseObservation(v: unknown): CaseObservation {
  if (!record(v) || !['barcode', 'rfid'].includes(String(v.kind)) || !caseText(v.value, 255, true) || !(v.equipment_id === null || uuid(v.equipment_id)) || v.rfid_revision !== undefined && !count(v.rfid_revision) || v.kind === 'rfid' && v.equipment_id !== null && !count(v.rfid_revision)) return fail()
  return v as unknown as CaseObservation
}
export function parseCaseReport(v: unknown, tenant: string): CaseReport {
  if (!record(v) || !uuid(v.id) || !uuid(v.operation_id) || v.tenant_id !== tenant || !uuid(v.case_id) || !uuid(v.actor_id) || !caseDate(v.accepted_at) || !['complete', 'incomplete'].includes(String(v.status)) || !Array.isArray(v.lines) || v.lines.length > 500 || !Array.isArray(v.observations) || v.observations.length > 1000 || !caseText(v.notes, 2000) || !caseHash(v.sha256) || typeof v.manifest_json !== 'string') return fail()
  const snapshot = parseCaseSnapshot(v.snapshot, tenant)
  if (snapshot.case.id !== v.case_id) return fail()
  const lines = v.lines.map(line => {
    identity(line)
    if (!record(line) || !caseQuantity(line.expected_quantity) || !(line.actual_quantity === null || caseQuantity(line.actual_quantity)) || !caseQuantity(line.missing_quantity) || !caseQuantity(line.extra_quantity)) return fail()
    const expected = snapshot.items.find(item => item.equipment_id === line.equipment_id)
    if (line.expected_quantity !== (expected?.quantity || 0) || line.missing_quantity !== (line.actual_quantity === null ? 0 : Math.max(0, line.expected_quantity - line.actual_quantity)) || line.extra_quantity !== (line.actual_quantity === null ? 0 : Math.max(0, line.actual_quantity - line.expected_quantity))) return fail()
    if (expected && (line.name !== expected.name || line.barcode !== expected.barcode || caseCanonical(line.rfid) !== caseCanonical(expected.rfid))) return fail()
    return line as unknown as CaseLine
  })
  const observations = v.observations.map(parseCaseObservation)
  if (new Set(lines.map(line => line.equipment_id)).size !== lines.length || snapshot.items.some(item => !lines.some(line => line.equipment_id === item.equipment_id))) return fail()
  const complete = snapshot.items.length > 0 && lines.every(line => line.actual_quantity !== null && line.missing_quantity === 0 && line.extra_quantity === 0) && observations.every(o => o.equipment_id !== null && snapshot.items.some(i => i.equipment_id === o.equipment_id))
  if ((v.status === 'complete') !== complete) return fail()
  return v as unknown as CaseReport
}
export function parseCaseReceipt(v: unknown, tenant: string): CaseReceipt {
  if (!record(v) || !uuid(v.operation_id) || !uuid(v.actor_id) || !['create', 'replace', 'archive'].includes(String(v.action)) || !caseDate(v.accepted_at)) return fail()
  parseCaseSnapshot(v.snapshot, tenant); return v as unknown as CaseReceipt
}
async function verifyManifest(hash: string, manifest: string, value: unknown) {
  const actual = [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(manifest)))].map(b => b.toString(16).padStart(2, '0')).join('')
  if (actual !== hash || caseCanonical(JSON.parse(manifest)) !== caseCanonical(value)) throw new Error('Flightcase-Prüfsumme stimmt nicht mit den angezeigten Daten überein.')
}
export const verifyCaseSnapshot = (v: CaseSnapshot) => verifyManifest(v.sha256, v.manifest_json, { case: v.case, items: v.items })
export async function verifyCaseReport(v: CaseReport) { await verifyCaseSnapshot(v.snapshot); const { sha256, manifest_json, ...manifest } = v; await verifyManifest(sha256, manifest_json, manifest) }
