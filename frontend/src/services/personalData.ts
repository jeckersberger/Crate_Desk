import { api } from './api'
import { wireReader, wireRequest } from './moduleWire'

/** Wessen Personendaten gemeint sind. name ist auch der Text, der zur Bestätigung eingetippt wird. */
export type PersonalDataTarget = { id: string; name: string } & (
  | { kind: 'customer' }
  | { kind: 'contact'; customerId: string; email: string }
  | { kind: 'user' }
)

export interface OpenItem { id: string; label: string; reason: string }
export interface AnonymizationPreview { open: OpenItem[]; removes: string[]; keeps: string[] }

const PATHS: Record<PersonalDataTarget['kind'], string> = { customer: 'customers', contact: 'contacts', user: 'users' }
export const personalDataUrl = (target: PersonalDataTarget) => `/api/v1/${PATHS[target.kind]}/${encodeURIComponent(target.id)}`

const WHAT = 'Vorschau'
const sentence = (raw: unknown): string => { if (typeof raw !== 'string') throw new Error(`${WHAT}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`); return raw }

function parsePreview(raw: unknown): AnonymizationPreview {
  const read = wireReader(raw, WHAT)
  return {
    open: read.list('open', item => { const entry = wireReader(item, WHAT); return { id: entry.id('id'), label: entry.text('label'), reason: entry.text('reason') } }),
    removes: read.list('removes', sentence), keeps: read.list('keeps', sentence),
  }
}

export const personalDataApi = {
  preview: (target: PersonalDataTarget) => wireRequest('post', `${personalDataUrl(target)}/anonymization/preview`, parsePreview),
  /** Nicht umkehrbar. */
  anonymize: async (target: PersonalDataTarget, confirm: string): Promise<void> => { await api.post(`${personalDataUrl(target)}/anonymization`, { confirm }) },
}

/** Leerraum zählt beim Eintippen nicht, Groß- und Kleinschreibung schon – wie im Dienst. */
export const sameName = (typed: string, name: string) => typed.trim() !== '' && typed.trim().split(/\s+/).join(' ') === name.trim().split(/\s+/).join(' ')
