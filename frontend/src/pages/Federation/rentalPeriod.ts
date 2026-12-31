import { displayCalendarDate } from '../../services/projectReads'
import type { SubRental } from '../../types/federation'

export function rentalPeriod({ start_date, end_date }: Pick<SubRental, 'start_date' | 'end_date'>): string {
  if (!start_date && !end_date) return 'Kein Zeitraum'
  return start_date === end_date ? displayCalendarDate(start_date) : `${displayCalendarDate(start_date)} – ${displayCalendarDate(end_date)}`
}
