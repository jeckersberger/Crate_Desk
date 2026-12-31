import { wireReader, wireRequest } from './moduleWire'
import type { PendingRentalWrite } from './rentalOperations'

/** Eine bestätigte Rücknahme mit Schaden, für die ein Werkstattauftrag angeboten wird. */
export interface DamagedReturn {
  /** Kennung der Buchung. Sie wird zur Kennung des Auftrags, damit je Rücknahme höchstens einer entsteht. */
  id: string
  equipment_id: string
  quantity: number
  notes: string
  name?: string
  /** Nur in der Liste der offenen Schäden bekannt. */
  origin?: DamageOrigin
  reported_at?: string
  project_id?: string | null
}

export type DamageOrigin = 'return' | 'warehouse'
export const DAMAGE_ORIGIN_LABELS: Record<DamageOrigin, string> = { return: 'Rücknahme', warehouse: 'Lager' }

const object = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value)

/** Liest den Schaden aus einer bestätigten Buchung am Projekt (items) oder an der Packliste (request, expected). */
export function damagedReturn({ operationId, body }: PendingRentalWrite): DamagedReturn | null {
  const items: unknown = body.items
  const direct: unknown = Array.isArray(items) ? items[0] : null
  const move: unknown = direct ?? body.request, target: unknown = direct ?? body.expected
  if (!object(move) || !object(target) || move.disposition !== 'damaged' || typeof target.equipment_id !== 'string' || typeof move.quantity !== 'number') return null
  const notes = direct ? move.condition_notes : move.notes
  return { id: operationId, equipment_id: target.equipment_id, quantity: move.quantity, notes: typeof notes === 'string' ? notes : '' }
}

const what = 'Gemeldete Schäden'

/** Gesperrte Schäden ohne Werkstattauftrag, gleich ob am Handscanner, im Browser oder im Lager gemeldet. */
export const loadOpenDamages = () => wireRequest('get', '/api/v1/equipment/damages', value => {
  if (value != null && !Array.isArray(value)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
  return (value ?? []).map((raw): DamagedReturn => {
    const row = wireReader(raw, what)
    return {
      id: row.id('operation_id'), equipment_id: row.id('equipment_id'), name: row.text('equipment_name'), quantity: row.number('quantity'), notes: row.text('notes'),
      origin: row.oneOf('origin', DAMAGE_ORIGIN_LABELS), reported_at: row.time('reported_at'), project_id: row.optional('project_id', row.id),
    }
  })
})
