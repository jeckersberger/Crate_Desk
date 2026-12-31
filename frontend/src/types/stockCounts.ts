import { record, count, unwrapStock } from './equipmentStock'
import { parseLocatedStock, uuid, type LocatedStock } from '../services/locationStock'
export { unwrapStock }
export interface CountHeader { id: string; tenant_id: string; status: string; revision: number; location_ids: (string | null)[]; scope_mode: string; equipment_count: number; line_count: number; measured_line_count: number; created_by: string; created_at: string; completed_by: string | null; completed_at: string | null; notes: string }
export interface CountLine { equipment_id: string; location_id: string | null; expected_stock_revision: number; expected_available: number; expected_blocked: number; measured_available: number | null; measured_blocked: number | null; recorded_by: string | null; recorded_at: string | null; notes: string }
export interface CountEquipment { rfid?: { equipment_id: string; rfid_tag: string | null; rfid_revision: number }; equipment_id: string; name: string; barcode: string; current_stock_revision: number; frozen_at: string; baseline: LocatedStock }
export interface CountResult { operation_id: string; action: string; count_id: string; actor_id: string; accepted_at: string; reason: string; check: CountHeader; lines: CountLine[]; changes: { equipment_id: string; before: LocatedStock; after: LocatedStock }[] }
export interface CountDetail { check: CountHeader; equipment: CountEquipment[]; lines: CountLine[]; completion: CountResult | null }
export const cellKey = (r: { equipment_id: string; location_id: string | null }) => `${r.equipment_id}:${r.location_id || 'unassigned'}`
const fail = (): never => { throw new Error('Inventurdaten sind unvollständig oder widersprüchlich. Bitte erneut laden.') }
const date = (v: unknown): v is string => typeof v === 'string' && Number.isFinite(Date.parse(v))
const nullableId = (v: unknown): v is string | null => v === null || uuid(v)
export function parseCountHeader(v: unknown, tenant: string): CountHeader {
  if (!record(v) || !uuid(v.id) || v.tenant_id !== tenant || !['in_progress', 'completed', 'cancelled'].includes(String(v.status)) || !count(v.revision) || !Array.isArray(v.location_ids) || !v.location_ids.length || !v.location_ids.every(nullableId) || new Set(v.location_ids).size !== v.location_ids.length || !['all', 'subset'].includes(String(v.scope_mode)) || !count(v.equipment_count) || !count(v.line_count) || !count(v.measured_line_count) || v.measured_line_count > v.line_count || !uuid(v.created_by) || !date(v.created_at) || !nullableId(v.completed_by) || !(v.completed_at === null || date(v.completed_at)) || typeof v.notes !== 'string') return fail()
  return v as unknown as CountHeader
}
export function parseCountLine(v: unknown): CountLine {
  if (!record(v) || !uuid(v.equipment_id) || !nullableId(v.location_id) || !count(v.expected_stock_revision) || !count(v.expected_available) || !count(v.expected_blocked) || !(v.measured_available === null || count(v.measured_available)) || !(v.measured_blocked === null || count(v.measured_blocked)) || (v.measured_available === null) !== (v.measured_blocked === null) || !nullableId(v.recorded_by) || !(v.recorded_at === null || date(v.recorded_at)) || typeof v.notes !== 'string') return fail()
  return v as unknown as CountLine
}
export function parseCountResult(v: unknown, tenant: string): CountResult {
  if (!record(v) || !uuid(v.operation_id) || !uuid(v.count_id) || !uuid(v.actor_id) || !date(v.accepted_at) || typeof v.reason !== 'string' || typeof v.action !== 'string' || !Array.isArray(v.lines) || !Array.isArray(v.changes)) return fail()
  const check = parseCountHeader(v.check, tenant)
  if (check.id !== v.count_id) return fail()
  return { operation_id: v.operation_id, count_id: v.count_id, actor_id: v.actor_id, accepted_at: v.accepted_at, action: v.action, reason: v.reason, check, lines: v.lines.map(parseCountLine), changes: v.changes.map(row => {
    if (!record(row) || !uuid(row.equipment_id)) return fail()
    return { equipment_id: row.equipment_id, before: parseLocatedStock(row.before, row.equipment_id), after: parseLocatedStock(row.after, row.equipment_id) }
  }) }
}
export function parseCountDetail(v: unknown, tenant: string): CountDetail {
  if (!record(v) || !Array.isArray(v.equipment) || !Array.isArray(v.lines)) return fail()
  const check = parseCountHeader(v.check, tenant), lines = v.lines.map(parseCountLine)
  const equipment = v.equipment.map(row => {
    if (!record(row) || !uuid(row.equipment_id) || typeof row.name !== 'string' || typeof row.barcode !== 'string' || !count(row.current_stock_revision) || !date(row.frozen_at)) return fail()
    if (row.rfid !== undefined && (!record(row.rfid) || row.rfid.equipment_id !== row.equipment_id || !count(row.rfid.rfid_revision) || !(row.rfid.rfid_tag === null || typeof row.rfid.rfid_tag === 'string' && row.rfid.rfid_tag.trim().length > 0))) return fail()
    return { ...(row.rfid !== undefined ? { rfid: row.rfid as unknown as CountEquipment['rfid'] } : {}), equipment_id: row.equipment_id, name: row.name, barcode: row.barcode, current_stock_revision: row.current_stock_revision, frozen_at: row.frozen_at, baseline: parseLocatedStock(row.baseline, row.equipment_id) }
  })
  if (equipment.length !== check.equipment_count || lines.length !== check.line_count || new Set(equipment.map(e => e.equipment_id)).size !== equipment.length || check.line_count !== equipment.length * check.location_ids.length || new Set(lines.map(cellKey)).size !== lines.length || lines.some(r => !check.location_ids.includes(r.location_id) || !equipment.some(e => e.equipment_id === r.equipment_id)) || lines.filter(r => r.measured_available !== null).length !== check.measured_line_count) return fail()
  for (const line of lines) { const baseline = equipment.find(e => e.equipment_id === line.equipment_id)!.baseline; const location = baseline.locations.find(l => l.location_id === line.location_id); if (line.expected_stock_revision !== baseline.stock_revision || line.expected_available !== (line.location_id === null ? baseline.unassigned_available : location?.quantity_available || 0) || line.expected_blocked !== (line.location_id === null ? baseline.unassigned_blocked : location?.quantity_blocked || 0)) return fail() }
  const completion = v.completion === null ? null : parseCountResult(v.completion, tenant)
  if (completion && completion.count_id !== check.id) return fail()
  return { check, lines, equipment, completion }
}
