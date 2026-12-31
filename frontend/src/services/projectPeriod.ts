import axios from 'axios'
import { object, uuid } from './equipmentWire'
import { wireReader, wireRequest } from './moduleWire'
import { loanName } from './scanResolve'

/** Buchung eines anderen Projekts, die den neuen Zeiten im Weg steht. */
export interface PeriodBooking { project_id: string; project_name: string; starts_at: string | null; ends_at: string | null; quantity: number; overdue: boolean }
export interface PeriodConflict { equipment_id: string; equipment_name: string; missing: number; buffer_hours: number; bookings: PeriodBooking[]; loan_from: string | null; loan_until: string | null }

const what = 'Terminkonflikte'
function parseConflict(raw: unknown): PeriodConflict {
  const row = wireReader(raw, what)
  return {
    equipment_id: row.id('equipment_id'), equipment_name: loanName(row.text('equipment_name'), row.optional('loan_partner', row.text)), missing: row.number('missing'), buffer_hours: row.number('buffer_hours'), loan_from: row.optional('loan_from', row.time), loan_until: row.optional('loan_until', row.time),
    bookings: row.list('bookings', value => {
      const item = wireReader(value, what)
      return { project_id: item.id('project_id'), project_name: item.optional('project_name', item.text) ?? '', starts_at: item.optional('starts_at', item.time), ends_at: item.optional('ends_at', item.time), quantity: item.number('quantity'), overdue: item.flag('overdue') }
    }),
  }
}

/** Betroffene Geräte, wenn neue Projektzeiten am Bestand gescheitert sind, sonst leer. */
export function periodConflicts(error: unknown): PeriodConflict[] {
  if (!axios.isAxiosError(error) || error.response?.status !== 409) return []
  const body: unknown = error.response.data
  const details = object(body) && object(body.error) && body.error.code === 'PERIOD_CONFLICT' && object(body.error.details) ? body.error.details : null
  try { return Array.isArray(details?.conflicts) ? details.conflicts.map(parseConflict) : [] } catch { return [] }
}

/** Was mit dem Material geschah, als sich die Projektzeiten geändert haben. */
export function shiftedMaterial(saved: unknown): string {
  const material = object(saved) && object(saved.material) ? saved.material : null
  const count = (value: unknown) => typeof value === 'number' && value > 0 ? value : 0
  const moved = count(material?.moved), kept = count(material?.kept)
  return [
    moved && `${moved === 1 ? 'Eine Zuweisung wurde' : `${moved} Zuweisungen wurden`} auf die neuen Zeiten verschoben.`,
    kept && `${kept === 1 ? 'Eine Zuweisung mit eigenem Zeitraum bleibt' : `${kept} Zuweisungen mit eigenem Zeitraum bleiben`} unverändert.`,
  ].filter(Boolean).join(' ')
}

/** Überfälliges Material eines anderen Projekts, das hier gebraucht wird. */
export interface LateReturn { equipment_id: string; equipment_name: string; project_id: string; quantity: number; due_at: string; needed_at: string }

export async function loadLateReturns(projectId: string): Promise<LateReturn[]> {
  if (!uuid(projectId)) return []
  return wireRequest('get', `/api/v1/rental/projects/${projectId}/late-returns`, raw => {
    if (raw != null && !Array.isArray(raw)) throw new Error('Überfällige Rückgaben konnten nicht gelesen werden.')
    return (raw ?? []).map(value => {
      const row = wireReader(value, 'Überfällige Rückgaben')
      return { equipment_id: row.id('equipment_id'), equipment_name: row.text('equipment_name'), project_id: row.id('project_id'), quantity: row.number('quantity'), due_at: row.time('due_at'), needed_at: row.time('needed_at') }
    })
  })
}
