import { record, count } from './equipmentStock'
import { uuid } from '../services/locationStock'
import { parseHolds, type EquipmentHold } from './equipmentHold'
import { availabilityRange } from './availabilityDates'
export interface AvailabilityBooking { allocation_id: string; project_id: string; equipment_id: string; status: string; quantity: number; quantity_outstanding: number; starts_at: string | null; ends_at: string | null; effective_start: string | null; effective_end: string | null; overdue: boolean; source_kind: string }
export interface AvailabilityInterval { from: string; to: string; reserved: number; available: number }
/** Zurückgegebenes Material, dessen Rüst- und Pufferzeit noch läuft. */
export interface AvailabilityTurnaround { quantity: number; returned_at: string; available_from: string }
export interface EquipmentAvailability { held: number; holds: EquipmentHold[]; buffer_hours: number; turnarounds: AvailabilityTurnaround[]; equipment_id: string; equipment_name: string; from: string; to: string; as_of: string; stock_revision: number; total_qty: number; capacity: number; available: number; reserved: number; blocked: number; in_maintenance: number; in_transit: number; prepared_remaining: number; quantity_outstanding: number; is_active: boolean; condition: string; status: string; reconciliation_required: boolean; provenance: 'rental_allocations_and_current_stock'; bookings: AvailabilityBooking[]; intervals: AvailabilityInterval[] }
/** Abschnitte, in denen die benötigte Menge durchgehend frei ist. */
export function freeWindows(data: Pick<EquipmentAvailability, 'intervals'>, from: string, to: string, needed: number): { from: string; to: string }[] {
  const windows: { from: string; to: string }[] = []
  for (const part of data.intervals) {
    if (part.available < needed || Date.parse(part.from) >= Date.parse(to) || Date.parse(part.to) <= Date.parse(from)) continue
    const start = Date.parse(part.from) < Date.parse(from) ? from : part.from, end = Date.parse(part.to) > Date.parse(to) ? to : part.to
    const last = windows[windows.length - 1]
    if (last && Date.parse(last.to) === Date.parse(start)) last.to = end
    else windows.push({ from: start, to: end })
  }
  return windows
}
const timestamp = (v: unknown): v is string => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}T.*(?:Z|[+-]\d{2}:\d{2})$/.test(v) && Number.isFinite(Date.parse(v))
const fail = (): never => { throw new Error('Verfügbarkeitsdaten sind unvollständig oder widersprüchlich. Es wird keine freie Menge angenommen.') }
export function parseAvailability(v: unknown, equipmentId: string, from: string, to: string): EquipmentAvailability {
  const range = availabilityRange(from, to)
  if (!record(v) || v.equipment_id !== equipmentId || typeof v.equipment_name !== 'string' || !timestamp(v.from) || !timestamp(v.to) || Date.parse(v.from) !== Date.parse(range.from) || Date.parse(v.to) !== Date.parse(range.to) || !timestamp(v.as_of) || v.provenance !== 'rental_allocations_and_current_stock' || typeof v.is_active !== 'boolean' || typeof v.condition !== 'string' || typeof v.status !== 'string' || typeof v.reconciliation_required !== 'boolean' || !Array.isArray(v.bookings) || !Array.isArray(v.intervals) || !v.intervals.length) return fail()
  for (const key of ['stock_revision', 'total_qty', 'capacity', 'available', 'reserved', 'blocked', 'in_maintenance', 'in_transit', 'prepared_remaining', 'quantity_outstanding']) if (!count(v[key])) return fail()
  const holds = parseHolds(v.holds), held = v.held ?? 0, buffer = v.buffer_hours ?? 0
  if (!holds || !count(held) || !count(buffer)) return fail()
  const turnarounds = (Array.isArray(v.turnarounds) ? v.turnarounds as unknown[] : []).map(row => {
    if (!record(row) || !count(row.quantity) || !timestamp(row.returned_at) || !timestamp(row.available_from)) return fail()
    return { quantity: row.quantity, returned_at: row.returned_at, available_from: row.available_from }
  })
  const result = { ...v, holds, held, buffer_hours: buffer, turnarounds } as unknown as EquipmentAvailability
  const serviceable = result.is_active && ['operational', 'good', 'fair'].includes(result.condition) && !['in_maintenance', 'retired'].includes(result.status) && !result.reconciliation_required
  if (result.capacity !== (serviceable ? Math.max(0, result.total_qty - result.blocked - result.in_transit - result.held) : 0) || result.available !== Math.max(0, result.capacity - result.reserved)) return fail()
  const bookings = v.bookings.map(b => {
    if (!record(b) || !uuid(b.allocation_id) || !uuid(b.project_id) || b.equipment_id !== equipmentId || typeof b.status !== 'string' || typeof b.source_kind !== 'string' || typeof b.overdue !== 'boolean' || !count(b.quantity) || !count(b.quantity_outstanding) || b.quantity_outstanding > b.quantity) return fail()
    for (const key of ['starts_at', 'ends_at', 'effective_start', 'effective_end']) if (b[key] !== null && !timestamp(b[key])) return fail()
    for (const [start, end] of [['starts_at', 'ends_at'], ['effective_start', 'effective_end']]) if (b[start] !== null && b[end] !== null && Date.parse(String(b[start])) >= Date.parse(String(b[end]))) return fail()
    return b as unknown as AvailabilityBooking
  })
  if (new Set(bookings.map(b => b.allocation_id)).size !== bookings.length) return fail()
  let cursor = Date.parse(result.from), peak = 0, minimum = result.capacity
  const intervals = v.intervals.map(i => {
    if (!record(i) || !timestamp(i.from) || !timestamp(i.to) || Date.parse(i.from) !== cursor || Date.parse(i.to) <= cursor || Date.parse(i.to) > Date.parse(result.to) || !count(i.reserved) || !count(i.available) || i.available !== Math.max(0, result.capacity - i.reserved)) return fail()
    cursor = Date.parse(i.to); peak = Math.max(peak, i.reserved); minimum = Math.min(minimum, i.available)
    return i as unknown as AvailabilityInterval
  })
  if (cursor !== Date.parse(result.to) || peak !== result.reserved || minimum !== result.available) return fail()
  return { ...result, bookings, intervals }
}
