export type MailboxType = 'general' | 'invoices' | 'personal'
export type MailTlsMode = 'implicit' | 'starttls'

export interface MailboxConnection {
  imap_host: string
  imap_port: number
  imap_tls_mode: MailTlsMode
  smtp_host: string
  smtp_port: number
  smtp_tls_mode: MailTlsMode
  username: string
}

export interface MailboxInput extends MailboxConnection {
  type: MailboxType
  label: string
  email: string
  sender_name: string
  /** Leer lässt das gespeicherte Passwort unverändert. */
  password: string
}

export interface Mailbox {
  id: string
  type: MailboxType
  label: string
  email: string
  sender_name: string
  can_manage: boolean
  last_sync_at: string | null
  sync_error: string
  sync_error_text: string
  /** Nur für Personen, die das Postfach verwalten dürfen. */
  connection: MailboxConnection | null
}

export interface ConnectionResult { ok: boolean; message: string }
export interface MailboxTestResult { imap: ConnectionResult; smtp: ConnectionResult }

export type MailDirection = 'inbound' | 'outbound'
export type MailStatus = 'received' | 'draft' | 'sending' | 'accepted' | 'failed' | 'unknown'

export interface MailAttachment { id: string; filename: string; mime_type: string; size_bytes: number }

export interface MailMessage {
  id: string
  mailbox_id: string | null
  mailbox_label: string
  /** Nur bei ausgehenden Nachrichten gesetzt. */
  author_user_id: string | null
  direction: MailDirection
  status: MailStatus
  status_text: string
  revision: number
  from_address: string
  from_name: string
  to: string[]
  cc: string[]
  reply_to: string
  subject: string
  preview: string
  body_text: string
  body_html: string
  is_truncated: boolean
  is_read: boolean
  is_archived: boolean
  project_id: string | null
  project_name: string
  received_at: string | null
  sent_at: string | null
  created_at: string
  updated_at: string
  attachments: MailAttachment[]
}

export interface MailPage { items: MailMessage[]; total: number }

export interface MailListFilter {
  direction: MailDirection
  mailbox_type?: MailboxType
  mailbox_id?: string
  project_id?: string
  is_read?: boolean
  archived?: boolean
  q?: string
}

export interface MailUnreadCounts { total: number; general: number; invoices: number; personal: number }

export interface ComposeMail {
  /** Vom Browser vergeben; ein wiederholter Auftrag wird dadurch nie doppelt gesendet. */
  id: string
  expected_revision: number | null
  mailbox_id: string | null
  to: string[]
  cc: string[]
  subject: string
  body_text: string
  project_id: string | null
  reply_to_message_id: string | null
  attachment_ids: string[]
}

export interface MailContact { id: string; name: string; email: string }

export const MAILBOX_TYPE_LABELS: Record<MailboxType, string> = {
  general: 'Allgemein',
  invoices: 'Rechnungen',
  personal: 'Persönlich',
}

export const MAIL_TLS_LABELS: Record<MailTlsMode, string> = { implicit: 'TLS/SSL', starttls: 'STARTTLS' }

/** "Angenommen" bedeutet nicht "zugestellt": Das erfährt CrateDesk vom Mailserver nicht. */
export const MAIL_STATUS_LABELS: Record<MailStatus, string> = {
  received: 'Empfangen',
  draft: 'Entwurf',
  sending: 'Wird gesendet',
  accepted: 'An Mailserver übergeben',
  failed: 'Nicht gesendet',
  unknown: 'Versand ungeklärt',
}
