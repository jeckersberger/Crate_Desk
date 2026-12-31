import { api } from './api'
import { saveBlobResponse } from './download'

export interface BackupEntry { filename: string; size: number; size_human: string; created_at: string; type: string; status: string }
export interface BackupSchedule {
  enabled: boolean
  daily_time?: string
  timezone?: string
  running: boolean
  next_run_at?: string
  last_success_at?: string
  last_success_file?: string
  last_failure_at?: string
  state_error: boolean
}

const isRecord = (value: unknown): value is Record<string, unknown> => typeof value === 'object' && value !== null && !Array.isArray(value)

function parseEntry(raw: unknown): BackupEntry {
  if (!isRecord(raw) || typeof raw.filename !== 'string' || typeof raw.size !== 'number' || ['size_human', 'created_at', 'type', 'status'].some(key => typeof raw[key] !== 'string')) throw new Error('Die Sicherungsliste ist unvollständig.')
  return raw as unknown as BackupEntry
}

function parseSchedule(raw: unknown): BackupSchedule {
  const optional = ['daily_time', 'timezone', 'next_run_at', 'last_success_at', 'last_success_file', 'last_failure_at']
  if (!isRecord(raw) || ['enabled', 'running', 'state_error'].some(key => typeof raw[key] !== 'boolean') || optional.some(key => raw[key] !== undefined && typeof raw[key] !== 'string')) throw new Error('Der Stand der automatischen Sicherung ist unvollständig.')
  return raw as unknown as BackupSchedule
}

const filePath = (filename: string) => `/api/v1/system/backups/${encodeURIComponent(filename)}`

export const backupApi = {
  list: async (): Promise<BackupEntry[]> => {
    const raw: unknown = (await api.get('/api/v1/system/backups')).data
    if (!Array.isArray(raw)) throw new Error('Die Sicherungsliste ist ungültig.')
    return raw.map(parseEntry)
  },
  schedule: async () => parseSchedule((await api.get('/api/v1/system/backups/schedule')).data),
  create: async () => parseEntry((await api.post('/api/v1/system/backup')).data),
  remove: async (filename: string) => { await api.delete(filePath(filename)) },
  download: async (filename: string) => saveBlobResponse(await api.get<Blob>(filePath(filename), { responseType: 'blob' }), filename),
  upload: async (file: File) => {
    const form = new FormData()
    form.append('file', file)
    return parseEntry((await api.post('/api/v1/system/backups/upload', form, { headers: { 'Content-Type': 'multipart/form-data' } })).data)
  },
}
