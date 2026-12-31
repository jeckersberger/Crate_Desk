import { api } from './api'
import { saveBlobResponse } from './download'
import { fetchPage, type Page } from './finance'
import { wireReader, wireRequest } from './moduleWire'

/** Ein Eintrag des unveränderlichen Protokolls. */
export interface AuditEntry {
  id: string
  sequence: number
  userId: string | null
  action: string
  entityType: string
  entityId: string | null
  step: string
  details: Record<string, string>
  createdAt: string
  checksum: string
}

export interface AuditFilter {
  action?: string
  entityType?: string
  entityId?: string
  userId?: string
  /** Kalendertage in der Zeitzone des Browsers. */
  fromDay?: string
  toDay?: string
}

export interface ChainCheck { valid: boolean; total: number; from: number; to: number; firstBroken: number | null }

const BASE = '/api/v1/audit-logs'

function parseDetails(raw: unknown): Record<string, string> {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return {}
  return Object.fromEntries(Object.entries(raw).filter((entry): entry is [string, string] => typeof entry[1] === 'string'))
}

function parseEntry(raw: unknown): AuditEntry {
  const read = wireReader(raw, 'Protokoll')
  return {
    id: read.id('id'), sequence: read.number('sequence_number'), userId: read.optional('user_id', read.id), action: read.text('action'),
    entityType: read.text('entity_type'), entityId: read.optional('entity_id', read.id), step: read.text('step'),
    details: parseDetails((raw as { details?: unknown }).details), createdAt: read.time('created_at'), checksum: read.text('checksum'),
  }
}

function boundary(day: string | undefined, end: boolean): string | undefined {
  if (!day) return undefined
  const [year, month, date] = day.split('-').map(Number)
  // Der Dienst schließt das Ende aus: bis einschließlich 3. heißt "vor dem 4. um 0 Uhr".
  return new Date(year, month - 1, end ? date + 1 : date).toISOString()
}

/** Leere Filter werden nicht gesendet. */
function query(filter: AuditFilter) {
  return Object.fromEntries(Object.entries({
    action: filter.action, entity_type: filter.entityType, entity_id: filter.entityId, user_id: filter.userId,
    from: boundary(filter.fromDay, false), to: boundary(filter.toDay, true),
  }).filter(([, value]) => value))
}

export const auditLog = {
  list: (filter: AuditFilter = {}, page = 1, perPage = 25): Promise<Page<AuditEntry>> =>
    fetchPage(BASE, { ...query(filter), page, per_page: perPage }, 'Protokoll', parseEntry),
  verify: () => wireRequest('get', `${BASE}/verify`, (raw): ChainCheck => {
    const read = wireReader(raw, 'Prüfung')
    return { valid: read.flag('valid'), total: read.number('total_checked'), from: read.number('checked_from'), to: read.number('checked_to'), firstBroken: read.optional('first_broken', read.number) }
  }),
  export: async (filter: AuditFilter = {}) => {
    saveBlobResponse(await api.get<Blob>(`${BASE}/export`, { params: query(filter), responseType: 'blob' }), 'protokoll.csv')
  },
}
