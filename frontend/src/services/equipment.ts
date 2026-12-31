import { wireReader, wireRequest } from './moduleWire'
import { validCalendarDate } from './projectReads'
import { loanName } from './scanResolve'
import { endDay, startDay } from '../utils/berlinTime'

/** Ein Projekt, das an einem Engpass beteiligt ist. */
export interface ShortageProject {
  project_id: string
  /** Bereits verbindlich zugesagte Menge. */
  confirmed: number
  /** Gewünschte Menge, für die noch kein Bestand reserviert ist. */
  open: number
}

export interface EquipmentShortage {
  equipment_id: string
  equipment_name: string
  capacity: number
  required: number
  missing: number
  /** Genauer Zeitraum des Engpasses. */
  from: string
  to: string
  /** Erster und letzter betroffener Kalendertag. */
  first_day: string
  last_day: string
  projects: ShortageProject[]
}

const what = 'Engpässe'

function parseShortage(value: unknown): EquipmentShortage {
  const row = wireReader(value, what)
  const from = row.time('from'), to = row.time('to')
  const shortage = {
    equipment_id: row.id('equipment_id'), equipment_name: loanName(row.text('equipment_name'), row.optional('loan_partner', row.text)),
    capacity: row.number('capacity'), required: row.number('required'), missing: row.number('missing'),
    // Das Ende zählt nicht mehr zum Engpass.
    from, to, first_day: startDay(from), last_day: endDay(to),
    projects: row.list('projects', raw => { const part = wireReader(raw, what); return { project_id: part.id('project_id'), confirmed: part.number('confirmed'), open: part.number('open') } }),
  }
  if (Date.parse(to) <= Date.parse(from) || shortage.missing < 1 || shortage.required - shortage.capacity !== shortage.missing) throw new Error(`${what}: Die Antwort des Servers ist widersprüchlich. Bitte neu laden.`)
  return shortage
}

/** Bedarf aller Projekte gegen den vermietbaren Bestand, einschließlich Sperren und Pufferzeit. */
export async function loadShortages(from: string, to: string): Promise<EquipmentShortage[]> {
  if (!validCalendarDate(from) || !validCalendarDate(to) || to < from) throw new Error('Bitte einen gültigen Zeitraum angeben.')
  const query = new URLSearchParams({ from, to })
  return wireRequest('get', `/api/v1/equipment/shortages?${query.toString()}`, value => {
    if (value != null && !Array.isArray(value)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
    return (value ?? []).map(parseShortage)
  })
}

/** Rüst- und Pufferzeit einer Kategorie in Stunden (0 bis 90 Tage). */
export const maxBufferHours = 2160
export async function saveCategoryBuffer(categoryId: string, hours: number): Promise<number> {
  if (!Number.isInteger(hours) || hours < 0 || hours > maxBufferHours) throw new Error(`Bitte ganze Stunden zwischen 0 und ${maxBufferHours} angeben.`)
  const saved = await wireRequest('put', `/api/v1/categories/${encodeURIComponent(categoryId)}`, value => {
    const row = wireReader(value, 'Kategorie')
    return { id: row.id('id'), hours: row.number('buffer_hours') }
  }, { buffer_hours: hours })
  if (saved.id !== categoryId || saved.hours !== hours) throw new Error('Die Pufferzeit wurde nicht bestätigt. Bitte neu laden.')
  return saved.hours
}
