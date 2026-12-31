import { api } from './api'
import { captureAuthSession } from './authSession'
import { object } from './equipmentWire'

export interface CrewAccountEvent {
  id: number
  old_user_id: string | null
  new_user_id: string | null
  actor_email: string
  created_at: string
}

const path = (memberId: string, suffix: string) => `/api/v1/crew/${encodeURIComponent(memberId)}${suffix}`
const nullableId = (value: unknown) => typeof value === 'string' && value ? value : null

function linkedAccount(value: unknown, memberId: string): string | null {
  // Fehlt das Feld, kennt der Dienst die Verknüpfung nicht; das ist etwas anderes als "kein Konto".
  if (!object(value) || value.id !== memberId || !('user_id' in value)) throw new Error('Ungültige Serverantwort: Crew-Mitglied.')
  const tenant = captureAuthSession().tenantId
  if (tenant && value.tenant_id !== tenant) throw new Error('Serverantwort gehört zu einem anderen Mandanten.')
  return nullableId(value.user_id)
}

function parseEvent(value: unknown): CrewAccountEvent {
  if (!object(value) || typeof value.id !== 'number' || typeof value.created_at !== 'string') throw new Error('Ungültige Serverantwort: Protokoll.')
  return {
    id: value.id, created_at: value.created_at, actor_email: typeof value.actor_email === 'string' ? value.actor_email : '',
    old_user_id: nullableId(value.old_user_id), new_user_id: nullableId(value.new_user_id),
  }
}

/** Verknüpfung zwischen Crew-Mitglied und Benutzerkonto. Schreiben und Protokoll nur für Administratoren. */
export const crewAccountApi = {
  get: async (memberId: string) => linkedAccount((await api.get(path(memberId, ''))).data, memberId),
  /** null löst die Verknüpfung. */
  set: async (memberId: string, userId: string | null) => linkedAccount((await api.put(path(memberId, '/account'), { user_id: userId })).data, memberId),
  history: async (memberId: string): Promise<CrewAccountEvent[]> => {
    const rows: unknown = (await api.get(path(memberId, '/account-events'))).data
    if (!Array.isArray(rows)) throw new Error('Ungültige Serverantwort: Protokoll.')
    return rows.map(parseEvent)
  },
}
