import type { EquipmentAvailability } from '../../types/equipmentAvailability'
import { berlinClock, endBound, spanText, startBound, wallDate } from '../../utils/berlinTime'

// ============================================================================
// Types
// ============================================================================

export type ViewMode = 'week' | 'month'

export interface Allocation {
  id: string
  equipmentId: string
  projectId: string
  projectName: string
  clientName: string
  /** Belegung als genaue Zeitpunkte, das Ende zählt nicht mit. */
  from: string
  until: string
  /** Zeitraum zum Lesen, mit Uhrzeit, wo es eine gibt. */
  period: string
  /** Kurze Uhrzeiten für den Balken, etwa „ab 14:00“. */
  times: string
  overdue: boolean
  color: string
  checkedOut: boolean
}

/** Anzeigename eines Projekts mit Kunde. */
export interface PlanningProject { name: string; client: string }

export interface Conflict {
  equipmentId: string
  allocations: Allocation[]
}

export interface TooltipData {
  allocation: Allocation
  conflict?: Allocation[]
  x: number
  y: number
}

// ============================================================================
// Constants
// ============================================================================

export const DAY_NAMES_DE = ['So', 'Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa']
export const MONTH_NAMES_DE = [
  'Januar', 'Februar', 'März', 'April', 'Mai', 'Juni',
  'Juli', 'August', 'September', 'Oktober', 'November', 'Dezember',
]
export const MONTH_SHORT_DE = [
  'Jan', 'Feb', 'Mär', 'Apr', 'Mai', 'Jun',
  'Jul', 'Aug', 'Sep', 'Okt', 'Nov', 'Dez',
]

// Weiße Schrift muss auf jeder Farbe lesbar bleiben (mindestens 4,5:1).
export const PROJECT_COLORS = [
  '#2563eb', '#7c3aed', '#047857', '#b45309',
  '#dc2626', '#0e7490', '#be185d', '#0f766e',
  '#c2410c', '#4f46e5', '#4d7c0f', '#9333ea',
]

// ============================================================================
// Date helpers
// ============================================================================

export function startOfDay(d: Date): Date {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate())
}

export function addDays(d: Date, n: number): Date {
  const r = new Date(d)
  r.setDate(r.getDate() + n)
  return r
}

export function isSameDay(a: Date, b: Date): boolean {
  return a.getFullYear() === b.getFullYear() && a.getMonth() === b.getMonth() && a.getDate() === b.getDate()
}

export function isWeekend(d: Date): boolean {
  const day = d.getDay()
  return day === 0 || day === 6
}

export function getMonday(d: Date): Date {
  const result = new Date(d)
  const day = result.getDay()
  const diff = day === 0 ? -6 : 1 - day
  result.setDate(result.getDate() + diff)
  return startOfDay(result)
}

export function getColorForProject(projectId: string): string {
  let hash = 0
  for (let i = 0; i < projectId.length; i++) {
    hash = ((hash << 5) - hash + projectId.charCodeAt(i)) | 0
  }
  return PROJECT_COLORS[Math.abs(hash) % PROJECT_COLORS.length]
}

// ============================================================================
// Build allocations from the inventory service's authoritative rental data
// ============================================================================

/** Lage auf der Zeitachse in Tagen nach deren Beginn; Zeitumstellungen verschieben nichts. */
function position(start: Date, instant: string): number {
  const at = wallDate(instant)
  return (Date.UTC(at.getFullYear(), at.getMonth(), at.getDate(), at.getHours(), at.getMinutes()) - Date.UTC(start.getFullYear(), start.getMonth(), start.getDate())) / 86400000
}

/** Balken einer Belegung, null außerhalb der Ansicht. */
export function barPlace(item: Allocation, start: Date, days: number, cellWidth: number): { left: string; width: string } | null {
  const from = Math.max(position(start, item.from), 0), until = Math.min(position(start, item.until), days)
  if (until <= 0 || from >= days || until <= from) return null
  return { left: `${from * cellWidth}px`, width: `${Math.max((until - from) * cellWidth - 2, 4)}px` }
}

function barTimes(from: string, until: string): string {
  const start = startBound(from).includes('T') ? berlinClock(from).time : '', end = endBound(until).includes('T') ? berlinClock(until).time : ''
  return start && end ? `${start}–${end}` : start ? `ab ${start}` : end ? `bis ${end}` : ''
}

export function dateKey(value: Date): string {
  return `${value.getFullYear()}-${String(value.getMonth() + 1).padStart(2, '0')}-${String(value.getDate()).padStart(2, '0')}`
}

export function buildAllocations(availability: EquipmentAvailability[], projects: Map<string, PlanningProject>): Allocation[] {
  return availability.flatMap(item => item.bookings
    .filter(booking => !['cancelled', 'released', 'returned'].includes(booking.status))
    .map(booking => {
      const project = projects.get(booking.project_id)
      // Offene Zeiträume binden das Material über die ganze Ansicht.
      const from = booking.effective_start ?? item.from, until = booking.effective_end ?? item.to
      const booked = [booking.starts_at ?? from, booking.ends_at ?? until] as const
      return {
        id: booking.allocation_id,
        equipmentId: booking.equipment_id,
        projectId: booking.project_id,
        projectName: project?.name || `Projekt ${booking.project_id.slice(0, 8)}`,
        clientName: project?.client || '',
        from, until, period: spanText(...booked), times: barTimes(...booked), overdue: booking.overdue,
        color: getColorForProject(booking.project_id),
        checkedOut: booking.quantity_outstanding > 0 || ['checked_out', 'partial_return'].includes(booking.status),
      }
    }))
}

// ============================================================================
// Detect conflicts (overlapping allocations on same equipment)
// ============================================================================

export function detectConflicts(allocations: Allocation[], availability: EquipmentAvailability[]): Map<string, Conflict> {
  const byEquipment = new Map<string, Allocation[]>()
  allocations.forEach(a => {
    if (!byEquipment.has(a.equipmentId)) byEquipment.set(a.equipmentId, [])
    byEquipment.get(a.equipmentId)!.push(a)
  })

  const conflicts = new Map<string, Conflict>()

  availability.forEach(item => {
    const overloaded = item.intervals.filter(interval => interval.reserved > item.capacity)
    if (!overloaded.length) return
    const affected = (byEquipment.get(item.equipment_id) || []).filter(allocation => overloaded.some(interval =>
      Date.parse(allocation.from) < Date.parse(interval.to) && Date.parse(interval.from) < Date.parse(allocation.until)))
    if (affected.length) conflicts.set(item.equipment_id, { equipmentId: item.equipment_id, allocations: affected })
  })

  return conflicts
}
