import axios from 'axios'
import { api, configApi, contactApi } from './api'
import { useAuthStore } from '../stores/authStore'
import { object } from './equipmentWire'
import { wireError, wireReader } from './moduleWire'
import {
  MAILBOX_TYPE_LABELS, MAIL_STATUS_LABELS, MAIL_TLS_LABELS,
  type ComposeMail, type ConnectionResult, type Mailbox, type MailboxConnection, type MailboxInput, type MailboxTestResult, type MailAttachment,
  type MailContact, type MailDirection, type MailListFilter, type MailMessage, type MailPage, type MailUnreadCounts,
} from '../types/mail'

export const MAX_ATTACHMENTS = 10
export const MAX_ATTACHMENT_BYTES = 10 * 1024 * 1024

const DIRECTIONS: Record<MailDirection, string> = { inbound: '', outbound: '' }
const text = (raw: unknown): string => {
  if (typeof raw !== 'string') throw new Error('E-Mail: Die Antwort des Servers ist unvollständig. Bitte neu laden.')
  return raw
}

function parseMailbox(raw: unknown): Mailbox {
  const read = wireReader(raw, 'Postfach')
  const canManage = read.flag('can_manage')
  const connection: MailboxConnection | null = canManage ? {
    imap_host: read.text('imap_host'), imap_port: read.number('imap_port'), imap_tls_mode: read.oneOf('imap_tls_mode', MAIL_TLS_LABELS),
    smtp_host: read.text('smtp_host'), smtp_port: read.number('smtp_port'), smtp_tls_mode: read.oneOf('smtp_tls_mode', MAIL_TLS_LABELS),
    username: read.text('username'),
  } : null
  return {
    id: read.id('id'), type: read.oneOf('type', MAILBOX_TYPE_LABELS), label: read.text('label'), email: read.text('email'), sender_name: read.text('sender_name'),
    can_manage: canManage, last_sync_at: read.optional('last_sync_at', read.time), sync_error: read.text('sync_error'), sync_error_text: read.text('sync_error_text'), connection,
  }
}

function parseAttachment(raw: unknown): MailAttachment {
  const read = wireReader(raw, 'Anhang')
  return { id: read.id('id'), filename: read.text('filename'), mime_type: read.text('mime_type'), size_bytes: read.number('size_bytes') }
}

function parseMessage(raw: unknown): MailMessage {
  const read = wireReader(raw, 'E-Mail')
  return {
    id: read.id('id'), mailbox_id: read.optional('mailbox_id', read.id), mailbox_label: read.text('mailbox_label'), author_user_id: read.optional('author_user_id', read.id),
    direction: read.oneOf('direction', DIRECTIONS), status: read.oneOf('status', MAIL_STATUS_LABELS), status_text: read.text('status_text'), revision: read.number('revision'),
    from_address: read.text('from_address'), from_name: read.text('from_name'), to: read.list('to', text), cc: read.list('cc', text), reply_to: read.text('reply_to'),
    subject: read.text('subject'), preview: read.text('preview'), body_text: read.text('body_text'), body_html: read.text('body_html'), is_truncated: read.flag('is_truncated'),
    is_read: read.flag('is_read'), is_archived: read.flag('is_archived'), project_id: read.optional('project_id', read.id), project_name: read.text('project_name'),
    received_at: read.optional('received_at', read.time), sent_at: read.optional('sent_at', read.time), created_at: read.time('created_at'), updated_at: read.time('updated_at'),
    attachments: read.list('attachments', parseAttachment),
  }
}

function parseConnection(raw: unknown): ConnectionResult {
  const read = wireReader(raw, 'Verbindungstest')
  return { ok: read.flag('ok'), message: read.text('message') }
}

function parseTest(raw: unknown): MailboxTestResult {
  if (!object(raw)) throw new Error('Verbindungstest: Die Antwort des Servers ist unvollständig.')
  return { imap: parseConnection(raw.imap), smtp: parseConnection(raw.smtp) }
}

function parseCounts(raw: unknown): MailUnreadCounts {
  const read = wireReader(raw, 'Ungelesene E-Mails')
  return { total: read.number('total'), general: read.number('general'), invoices: read.number('invoices'), personal: read.number('personal') }
}

// Der gemeinsame Client entfernt mit dem Umschlag auch die Seitenangaben. Go lässt total=0 weg.
const defaultTransforms = axios.defaults.transformResponse
const keepPage = [
  ...(Array.isArray(defaultTransforms) ? defaultTransforms : defaultTransforms ? [defaultTransforms] : []),
  (value: unknown) => object(value) && !value.error ? { rows: value.data, meta: value.meta } : value,
]

async function page(url: string, params: object): Promise<MailPage> {
  const { data } = await api.get<unknown>(url, { params, transformResponse: keepPage })
  if (!object(data) || !Array.isArray(data.rows) || !object(data.meta)) throw new Error('E-Mail-Liste: Die Antwort des Servers ist unvollständig. Bitte neu laden.')
  const total = data.meta.total ?? 0
  if (!Number.isSafeInteger(total)) throw new Error('E-Mail-Liste: Die Antwort des Servers ist unvollständig. Bitte neu laden.')
  return { items: data.rows.map(parseMessage), total: Number(total) }
}

const get = async <T>(url: string, parse: (raw: unknown) => T) => parse((await api.get<unknown>(url)).data)
const put = async <T>(url: string, body: object, parse: (raw: unknown) => T) => parse((await api.put<unknown>(url, body)).data)
const post = async <T>(url: string, body: object, parse: (raw: unknown) => T) => parse((await api.post<unknown>(url, body)).data)

function base64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(new Error(`„${file.name}“ konnte nicht gelesen werden.`))
    reader.onload = () => resolve(String(reader.result).split(',')[1] ?? '')
    reader.readAsDataURL(file)
  })
}

async function withFiles(mail: ComposeMail, files: File[]) {
  return { ...mail, attachments: await Promise.all(files.map(async file => ({ filename: file.name, mime_type: file.type || 'application/octet-stream', data: await base64(file) }))) }
}

export const mailApi = {
  mailboxes: () => get('/api/v1/mail/mailboxes', raw => {
    if (!Array.isArray(raw)) throw new Error('Postfächer: Die Antwort des Servers ist unvollständig. Bitte neu laden.')
    return raw.map(parseMailbox)
  }),
  createMailbox: (input: MailboxInput) => post('/api/v1/mail/mailboxes', input, parseMailbox),
  updateMailbox: (id: string, input: MailboxInput) => put(`/api/v1/mail/mailboxes/${id}`, input, parseMailbox),
  removeMailbox: async (id: string) => { await api.delete(`/api/v1/mail/mailboxes/${id}`) },
  testMailbox: (id: string) => post(`/api/v1/mail/mailboxes/${id}/test`, {}, parseTest),
  syncMailbox: (id: string) => post(`/api/v1/mail/mailboxes/${id}/sync`, {}, raw => wireReader(raw, 'Abruf').number('new_messages')),

  list: (filter: MailListFilter, pageNumber: number, perPage: number) => page('/api/v1/mail', { ...filter, page: pageNumber, per_page: perPage }),
  drafts: (pageNumber: number, perPage: number) => page('/api/v1/mail/drafts', { page: pageNumber, per_page: perPage }),
  unreadCounts: () => get('/api/v1/mail/unread-count', parseCounts),
  message: (id: string) => get(`/api/v1/mail/messages/${id}`, parseMessage),
  setRead: (id: string, isRead: boolean) => put(`/api/v1/mail/messages/${id}/read`, { is_read: isRead }, parseMessage),
  setArchived: (id: string, archived: boolean) => put(`/api/v1/mail/messages/${id}/archived`, { archived }, parseMessage),
  setProject: (id: string, projectId: string | null) => put(`/api/v1/mail/messages/${id}/project`, { project_id: projectId }, parseMessage),
  attachment: (messageId: string, attachmentId: string) => api.get<Blob>(`/api/v1/mail/messages/${messageId}/attachments/${attachmentId}`, { responseType: 'blob' }),

  saveDraft: async (mail: ComposeMail, files: File[]) => put(`/api/v1/mail/drafts/${mail.id}`, await withFiles(mail, files), parseMessage),
  deleteDraft: async (id: string) => { await api.delete(`/api/v1/mail/drafts/${id}`) },
  /** Auch eine erfolgreiche Antwort kann "failed" oder "unknown" melden: immer den Status prüfen. */
  send: async (mail: ComposeMail, files: File[]) => post('/api/v1/mail/send', await withFiles(mail, files), parseMessage),
}

/** Sucht Kunden mit E-Mail-Adresse als Vorschläge für das Empfängerfeld. */
export async function findMailContacts(search: string): Promise<MailContact[]> {
  const raw: unknown = await contactApi.list({ search, limit: 20 })
  const rows: unknown = object(raw) && 'data' in raw ? raw.data : raw
  if (!Array.isArray(rows)) return []
  return rows.flatMap((row: unknown) => {
    if (!object(row) || typeof row.id !== 'string' || typeof row.email !== 'string' || !row.email) return []
    return [{ id: row.id, email: row.email, name: typeof row.company_name === 'string' ? row.company_name : '' }]
  }).slice(0, 6)
}

/** Die in den E-Mail-Einstellungen gespeicherte Signatur des Mandanten; leer, wenn keine hinterlegt ist. */
export async function mailSignature(): Promise<string> {
  const value: unknown = await configApi.get('email.signature')
  if (typeof value === 'string') return value
  return object(value) && typeof value.text === 'string' ? value.text : ''
}

/** Zeigt auch bei Mailserver-Fehlern den verständlichen Text des Dienstes. */
export function mailError(error: unknown): string {
  const body: unknown = axios.isAxiosError(error) ? error.response?.data : undefined
  const message = object(body) && object(body.error) ? body.error.message : undefined
  return typeof message === 'string' && message ? message : wireError(error)
}

function tokenPayload(): Record<string, unknown> {
  try {
    const payload: unknown = JSON.parse(atob((useAuthStore.getState().token ?? '').split('.')[1].replace(/-/g, '+').replace(/_/g, '/')))
    return object(payload) ? payload : {}
  } catch { return {} }
}

/** Nur zur Anzeige; der Dienst prüft Rolle und Verfasser selbst. */
export const managesSharedMailboxes = () => ['admin', 'manager'].includes(String(tokenPayload().role))
export const isOwnMail = (mail: MailMessage) => mail.author_user_id !== null && mail.author_user_id === (tokenPayload().user_id ?? tokenPayload().sub)

export function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`
  const value = bytes < 1024 * 1024 ? bytes / 1024 : bytes / (1024 * 1024)
  return `${value.toLocaleString('de-DE', { maximumFractionDigits: 1 })} ${bytes < 1024 * 1024 ? 'KB' : 'MB'}`
}
