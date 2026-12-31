import { api } from './api'
import { captureAuthSession, assertAuthSession } from './authSession'
import { useAuthStore } from '../stores/authStore'
import { uuid } from './locationStock'
import { unwrapStock } from '../types/equipmentStock'
import { availabilityRange } from '../types/availabilityDates'
import { parseAvailability, type EquipmentAvailability } from '../types/equipmentAvailability'

const batchSize = 100

function chunks<T>(items: T[], size: number): T[][] {
  const result: T[][] = []
  for (let index = 0; index < items.length; index += size) result.push(items.slice(index, index + size))
  return result
}

export const equipmentAvailability = {
  async load(equipmentId: string, from: string, to: string) {
    availabilityRange(from, to)
    const session = captureAuthSession()
    if (!uuid(equipmentId) || !session.tenantId || !session.userId || !useAuthStore.getState().token) throw new Error('Gültiges Equipment und angemeldetes Konto erforderlich.')
    const response = await api.get(`/api/v1/equipment/${equipmentId}/availability`, { params: { from, to }, authSession: session })
    assertAuthSession(session)
    return parseAvailability(unwrapStock(response.data), equipmentId, from, to)
  },
  async loadBatch(equipmentIds: string[], from: string, to: string): Promise<EquipmentAvailability[]> {
    availabilityRange(from, to)
    const session = captureAuthSession()
    if (!equipmentIds.length || equipmentIds.some(id => !uuid(id)) || new Set(equipmentIds).size !== equipmentIds.length ||
        !session.tenantId || !session.userId || !useAuthStore.getState().token) {
      throw new Error('Gültiges Equipment und angemeldetes Konto erforderlich.')
    }

    const responses = await Promise.all(chunks(equipmentIds, batchSize).map(ids => api.post('/api/v1/equipment/batch-availability', {
      items: ids.map(equipmentId => ({ equipment_id: equipmentId, start_date: from, end_date: to, quantity: 1 })),
    }, { authSession: session })))
    assertAuthSession(session)

    const rows = responses.flatMap(response => {
      const payload = unwrapStock(response.data)
      if (!Array.isArray(payload)) throw new Error('Verfügbarkeitsdaten sind unvollständig oder widersprüchlich. Es wird keine freie Menge angenommen.')
      return payload
    })
    if (rows.length !== equipmentIds.length) throw new Error('Verfügbarkeitsdaten sind unvollständig oder widersprüchlich. Es wird keine freie Menge angenommen.')

    const byEquipment = new Map<string, unknown>()
    for (const row of rows) {
      if (!row || typeof row !== 'object' || Array.isArray(row) || typeof (row as Record<string, unknown>).equipment_id !== 'string') {
        throw new Error('Verfügbarkeitsdaten sind unvollständig oder widersprüchlich. Es wird keine freie Menge angenommen.')
      }
      const equipmentId = (row as Record<string, unknown>).equipment_id as string
      if (byEquipment.has(equipmentId)) throw new Error('Verfügbarkeitsdaten sind unvollständig oder widersprüchlich. Es wird keine freie Menge angenommen.')
      byEquipment.set(equipmentId, row)
    }
    return equipmentIds.map(equipmentId => parseAvailability(byEquipment.get(equipmentId), equipmentId, from, to))
  },
}
