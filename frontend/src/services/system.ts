import { api } from './api'
import { wireReader, wireRequest } from './moduleWire'

/** Deployed release; empty when the installation did not record one. */
export async function systemVersion(): Promise<string> {
  const raw: unknown = (await api.get('/api/v1/system/version')).data
  if (typeof raw !== 'object' || raw === null || !('version' in raw) || typeof raw.version !== 'string') throw new Error('Die Softwareversion konnte nicht gelesen werden.')
  return raw.version
}

const STATES = { pending: '', current: '', available: '', unknown_installed: '', no_release: '', failed: '' }
export type UpdateState = keyof typeof STATES
export interface ReleaseNote { version: string; date: string; changes: string[] }
export interface UpdateStatus {
  enabled: boolean; state: UpdateState; installed: string; latest: string; notes: ReleaseNote[]
  scannerState: UpdateState; scannerLatest: string; scannerNotes: ReleaseNote[]; checkedAt: string | null
}

const WHAT = 'Update-Suche'

function parseNote(raw: unknown): ReleaseNote {
  const read = wireReader(raw, WHAT)
  const change = (value: unknown) => { if (typeof value !== 'string') throw new Error(`${WHAT}: Die Änderungen sind nicht lesbar.`); return value }
  return { version: read.text('version'), date: read.optional('date', read.text) ?? '', changes: read.list('changes', change) }
}

function parseStatus(raw: unknown): UpdateStatus {
  const read = wireReader(raw, WHAT)
  return {
    enabled: read.flag('enabled'), state: read.oneOf('state', STATES), installed: read.text('installed'),
    latest: read.optional('latest', read.text) ?? '', notes: read.list('notes', parseNote),
    scannerState: read.oneOf('scanner_state', STATES), scannerLatest: read.optional('scanner_latest', read.text) ?? '',
    scannerNotes: read.list('scanner_notes', parseNote), checkedAt: read.optional('checked_at', read.time),
  }
}

/** Ergebnis der täglichen Suche auf GitHub; nur für Administratoren. */
export const softwareUpdate = {
  queryKey: ['software-update'],
  status: () => wireRequest('get', '/api/v1/system/update', parseStatus),
  check: () => wireRequest('post', '/api/v1/system/update/check', parseStatus),
}

/** Nach einer fehlgeschlagenen Suche bleibt die zuvor gefundene Version gültig. */
export const updateFound = (status: UpdateStatus | undefined) =>
  !!status && (status.state === 'available' || (status.state === 'failed' && status.notes.length > 0))
