import axios from 'axios'
import { api } from './api'
import { object } from './equipmentWire'
import { listOf } from './finance'
import { wireReader, wireRequest } from './moduleWire'

// Zweiter Speicherort: jede Sicherung wird zusätzlich in einen NAS-Ordner oder Online-Speicher kopiert.

export type CopyKind = '' | 'folder' | 'webdav'
export interface BackupCopy {
  kind: CopyKind
  url: string
  username: string
  fingerprint: string
  has_password: boolean
  encrypted: boolean
  keep_days: number
  folder_available: boolean
  same_drive: boolean
  running: boolean
  last_success_at: string | null
  last_file: string
  last_failure_at: string | null
  last_error: string
}
/** null lässt ein gespeichertes Kennwort unverändert. */
export interface BackupCopyInput { kind: CopyKind; url: string; username: string; password: string | null; fingerprint: string; passphrase: string | null; keep_days: number }
export interface BackupCopyFile { filename: string; size: number }

const URL = '/api/v1/system/backup-copy'
const KINDS = { '': 1, folder: 1, webdav: 1 } as const

function parse(raw: unknown): BackupCopy {
  const read = wireReader(raw, 'Zweiter Speicherort')
  return {
    kind: read.oneOf('kind', KINDS), url: read.text('url'), username: read.text('username'), fingerprint: read.text('fingerprint'), has_password: read.flag('has_password'), encrypted: read.flag('encrypted'),
    keep_days: read.number('keep_days'), folder_available: read.flag('folder_available'), same_drive: read.flag('same_drive'), running: read.flag('running'),
    last_success_at: read.optional('last_success_at', read.time), last_file: read.text('last_file'), last_failure_at: read.optional('last_failure_at', read.time), last_error: read.text('last_error'),
  }
}

function parseFile(raw: unknown): BackupCopyFile {
  const read = wireReader(raw, 'Kopie')
  return { filename: read.text('filename'), size: read.number('size') }
}

export const backupCopyApi = {
  get: () => wireRequest('get', URL, parse),
  save: async (input: BackupCopyInput) => parse((await api.put<unknown>(URL, input, { timeout: 90_000 })).data),
  run: () => wireRequest('post', `${URL}/run`, parse, {}),
  files: async () => listOf(parseFile, 'Kopien')((await api.get<unknown>(`${URL}/files`, { timeout: 45_000 })).data),
  /** Holt eine Kopie auf den Server zurück; bei großen Sicherungen dauert das lange. */
  fetch: async (filename: string) => { await api.post(`${URL}/files/${encodeURIComponent(filename)}/fetch`, {}, { timeout: 3_600_000 }) },
}

/** Fingerabdruck eines nicht beglaubigten Zertifikats, wenn die Prüfung daran scheiterte. */
export function unknownCertificate(error: unknown): string {
  const body: unknown = axios.isAxiosError(error) ? error.response?.data : null
  const details = object(body) && object(body.error) ? body.error.details : null
  return object(details) && typeof details.fingerprint === 'string' ? details.fingerprint : ''
}

/** Der letzte Versuch ist gescheitert, wenn danach keine Kopie mehr gelang. */
export const copyFailed = (copy: BackupCopy) => !!copy.last_failure_at && (!copy.last_success_at || Date.parse(copy.last_failure_at) > Date.parse(copy.last_success_at))
