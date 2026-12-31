import { api } from './api'
import { saveBlobResponse } from './download'

export const DOCUMENT_STATUSES = ['draft', 'generated', 'sent', 'signed', 'archived'] as const
export type DocumentStatus = typeof DOCUMENT_STATUSES[number]
export const DOCUMENT_STATUS_LABELS: Record<DocumentStatus, string> = {
  draft: 'Entwurf', generated: 'Fertig', sent: 'Versendet', signed: 'Unterzeichnet', archived: 'Archiviert',
}
export const DOCUMENT_TYPE_LABELS: Record<string, string> = {
  quote: 'Angebot', invoice: 'Rechnung', delivery_note: 'Lieferschein', return_note: 'Rückgabeschein',
  packing_list: 'Packliste', contract: 'Vertrag', other: 'Sonstiges',
}
/** Same rules as the document service (domain/document_status.go). */
export const DOCUMENT_TRANSITIONS: Record<DocumentStatus, DocumentStatus[]> = {
  draft: ['generated', 'archived'], generated: ['draft', 'sent', 'archived'], sent: ['signed', 'archived'], signed: ['archived'], archived: [],
}

export interface BusinessDocument {
  id: string
  document_number: string
  type: string
  title: string
  template_id?: string
  reference_id?: string
  reference_type?: string
  content?: string
  mime_type: string
  status: string
  created_by?: string
  created_at: string
  updated_at: string
}

export interface DocumentInput {
  document_number: string
  type: string
  title: string
  reference_id?: string
  reference_type?: string
  template_id?: string
  content?: string
  mime_type?: string
}

export interface Attachment {
  id: string
  reference_id: string
  reference_type: string
  file_name: string
  /** Worum es geht, etwa „Anleitung“. */
  label?: string
  file_size: number
  mime_type?: string
  has_content: boolean
  created_at: string
}

export const MAX_ATTACHMENT_BYTES = 10 * 1024 * 1024
/** Am Gerät sind nur PDF und Bilder möglich. */
export const EQUIPMENT_FILE_ACCEPT = '.pdf,.png,.jpg,.jpeg,.gif,.webp'
export const ATTACHMENT_ACCEPT = '.pdf,.png,.jpg,.jpeg,.gif,.webp,.docx,.xlsx,.pptx,.odt,.ods,.txt,.csv'

type Wire = Record<string, unknown>
const isRecord = (value: unknown): value is Wire => typeof value === 'object' && value !== null && !Array.isArray(value)
const hasStrings = (value: Wire, keys: string[]) => keys.every(key => typeof value[key] === 'string')

function parseDocument(raw: unknown): BusinessDocument {
  if (!isRecord(raw) || !hasStrings(raw, ['id', 'document_number', 'type', 'title', 'mime_type', 'status', 'created_at', 'updated_at'])) throw new Error('Die Antwort des Dokumentdienstes ist unvollständig.')
  return raw as unknown as BusinessDocument
}

function parseAttachment(raw: unknown): Attachment {
  if (!isRecord(raw) || !hasStrings(raw, ['id', 'reference_id', 'reference_type', 'file_name', 'created_at']) || typeof raw.file_size !== 'number' || typeof raw.has_content !== 'boolean') throw new Error('Die Antwort zum Anhang ist unvollständig.')
  return raw as unknown as Attachment
}

function parseList<T>(raw: unknown, parse: (value: unknown) => T): T[] {
  if (raw === null) return []
  if (!Array.isArray(raw)) throw new Error('Die Liste des Dokumentdienstes ist ungültig.')
  return raw.map(parse)
}

const documentPath = (id: string) => `/api/v1/documents/${encodeURIComponent(id)}`

export const documentApi = {
  list: async () => parseList((await api.get('/api/v1/documents')).data, parseDocument),
  getById: async (id: string) => parseDocument((await api.get(documentPath(id))).data),
  create: async (data: DocumentInput) => parseDocument((await api.post('/api/v1/documents', data)).data),
  update: async (id: string, data: DocumentInput) => parseDocument((await api.put(documentPath(id), data)).data),
  changeStatus: async (id: string, status: DocumentStatus) => parseDocument((await api.post(`${documentPath(id)}/status`, { status })).data),
  download: async (id: string, fallbackName: string) =>
    saveBlobResponse(await api.get<Blob>(`${documentPath(id)}/download`, { responseType: 'blob' }), fallbackName),
}

export const attachmentApi = {
  list: async (referenceType: string, referenceId: string) =>
    parseList((await api.get('/api/v1/attachments', { params: { reference_type: referenceType, reference_id: referenceId } })).data, parseAttachment),
  upload: async (referenceType: string, referenceId: string, file: File, label = '') => {
    if (file.size === 0) throw new Error('Die Datei ist leer.')
    if (file.size > MAX_ATTACHMENT_BYTES) throw new Error('Die Datei ist größer als 10 MB.')
    const form = new FormData()
    form.append('reference_id', referenceId)
    form.append('reference_type', referenceType)
    if (label.trim()) form.append('label', label.trim())
    form.append('file', file)
    return parseAttachment((await api.post('/api/v1/attachments', form, { headers: { 'Content-Type': 'multipart/form-data' } })).data)
  },
  download: async (attachment: Attachment) =>
    saveBlobResponse(await api.get<Blob>(`/api/v1/attachments/${encodeURIComponent(attachment.id)}/download`, { responseType: 'blob' }), attachment.file_name),
  remove: async (id: string) => { await api.delete(`/api/v1/attachments/${encodeURIComponent(id)}`) },
}

export function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} Byte`
  const kilobytes = bytes / 1024
  return kilobytes < 1024
    ? `${kilobytes.toLocaleString('de-DE', { maximumFractionDigits: 0 })} KB`
    : `${(kilobytes / 1024).toLocaleString('de-DE', { maximumFractionDigits: 1 })} MB`
}
