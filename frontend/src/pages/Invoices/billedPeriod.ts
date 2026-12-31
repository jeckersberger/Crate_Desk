import { endBound, endInstant, periodBounds, startBound, startInstant, type ProjectPeriod } from '../../utils/berlinTime'

export type RentedProject = { id: string; customer_id?: string | null; occupied_from?: string | null; occupied_until?: string | null } & ProjectPeriod

/**
 * Mietzeit einer Zuweisung: Aufbau und Abbau belegen das Material, werden aber nicht berechnet.
 * Wer über das Projekt hinaus reserviert, mietet auch länger.
 */
export function billedPeriod(project: RentedProject, from: string, until: string): { start: string; end: string } {
  const { start, end } = periodBounds(project)
  const inside = (at: string, first?: string | null, last?: string | null) => !!first && !!last && Date.parse(at) >= Date.parse(first) && Date.parse(at) <= Date.parse(last)
  const begins = start && startInstant(start), ends = end && endInstant(end)
  const billed = { from: inside(from, project.occupied_from, begins) ? begins : from, until: inside(until, ends, project.occupied_until) ? ends : until }
  // Nur für den Aufbau oder Abbau reserviert: dann zählt die eigene Zeit.
  const valid = Date.parse(billed.until) > Date.parse(billed.from)
  return { start: startBound(valid ? billed.from : from), end: endBound(valid ? billed.until : until) }
}
