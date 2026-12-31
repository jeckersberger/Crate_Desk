import axios from 'axios'
import { api } from './api'
import { maintenanceApi } from './maintenance'
import { wireList, wireReader, wireRequest } from './moduleWire'
import { holdSources, type EquipmentHold } from '../types/equipmentHold'

/** Sperre mit der Angabe, wer sie wann gesetzt oder aufgehoben hat. */
export interface HoldRecord extends EquipmentHold {
  active: boolean
  created_by: string | null
  created_at: string | null
}

const holdActions = { 'hold.set': 'gesetzt', 'hold.released': 'aufgehoben' }
export interface HoldEvent { id: string; action: keyof typeof holdActions; actor_id: string; created_at: string; hold: HoldRecord }

const what = 'Verleihsperren'
const path = (equipmentId: string) => `/api/v1/equipment/${encodeURIComponent(equipmentId)}/holds`

function parseHold(value: unknown): HoldRecord {
  const row = wireReader(value, what)
  const source = row.oneOf('source', holdSources)
  return {
    reference_id: row.id('reference_id'), source, quantity: row.number('quantity'), reason: row.text('reason').trim() || holdSources[source],
    active: row.flag('active'), created_by: row.optional('created_by', row.id), created_at: row.optional('created_at', row.time),
  }
}

function parseEvent(value: unknown): HoldEvent {
  const row = wireReader(value, what)
  const [hold] = row.list('holds', parseHold)
  return { id: row.id('id'), action: row.oneOf('action', holdActions), actor_id: row.id('actor_id'), created_at: row.time('created_at'), hold }
}

export const loadHolds = (equipmentId: string) => wireRequest('get', path(equipmentId), value => {
  if (!Array.isArray(value)) throw new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)
  return value.map(parseHold)
})

export const loadHoldHistory = (equipmentId: string) => wireList(`${path(equipmentId)}/history`, what,
  value => parseEvent(value && typeof value === 'object' && 'hold' in value ? { ...value, holds: [value.hold] } : value))

/** Beschreibt eine Änderung; eine gesetzte Sperre mit neuer Menge oder neuem Grund gilt als geändert. */
export function holdActionLabel(event: HoldEvent, history: HoldEvent[]): string {
  if (event.action === 'hold.released') return holdActions[event.action]
  const earlier = history.slice(history.indexOf(event) + 1).find(item => item.hold.reference_id === event.hold.reference_id)
  return earlier?.action === 'hold.set' ? 'geändert' : holdActions[event.action]
}

/**
 * Stand des Vorgangs hinter einer Sperre: needed = verbietet den Verleih weiterhin,
 * settled = erledigt, orphan = kein gespeicherter Vorgang.
 */
export type HoldState = 'needed' | 'settled' | 'orphan'

async function taskExists(id: string): Promise<boolean> {
  try { await maintenanceApi.getTask(id); return true } catch (error) {
    if (axios.isAxiosError(error) && error.response?.status === 404) return false
    throw error
  }
}

export async function reviewHolds(equipmentId: string, holds: EquipmentHold[]): Promise<Record<string, HoldState>> {
  const locks = await maintenanceApi.listHolds(equipmentId)
  const tests = holds.some(hold => hold.source === 'echeck') ? await maintenanceApi.listEquipmentTests(equipmentId) : []
  const states = holds.map(async (hold): Promise<[string, HoldState]> => {
    const needed = locks.some(lock => lock.reference_id === hold.reference_id && lock.needed) || hold.source === 'echeck' && tests[0]?.result === 'failed'
    if (needed) return [hold.reference_id, 'needed']
    const known = hold.source === 'echeck' ? tests.some(test => test.id === hold.reference_id) : await taskExists(hold.reference_id)
    return [hold.reference_id, known ? 'settled' : 'orphan']
  })
  return Object.fromEntries(await Promise.all(states))
}

/**
 * Hebt eine Sperre auf. Ist der Vorgang erledigt, übernimmt das die Werkstatt, damit
 * sie ihren Stand mitführt. Alle anderen Sperren hebt nur das Inventar selbst auf.
 */
export async function releaseHold(equipmentId: string, hold: EquipmentHold, state?: HoldState): Promise<void> {
  const lock = state === 'settled' ? (await maintenanceApi.listHolds(equipmentId)).find(item => item.reference_id === hold.reference_id) : undefined
  if (lock) await maintenanceApi.releaseHold(lock)
  else await api.delete(`${path(equipmentId)}/${hold.reference_id}`)
  if ((await loadHolds(equipmentId)).some(item => item.active && item.reference_id === hold.reference_id)) {
    throw new Error('Die Sperre besteht weiterhin. Bitte neu laden und erneut versuchen.')
  }
}
