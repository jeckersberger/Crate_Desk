import type { ComposeMail, MailAttachment, MailMessage } from '../../types/mail'
import type { ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { formatDateTime } from '../../services/moduleWire'
import { htmlAsText } from './mailContent'

export type ComposeSource = 'new' | 'draft' | 'reply' | 'forward' | 'copy'

/** Eingaben des Formulars; Empfänger bleiben Text, bis gesendet oder gespeichert wird. */
export interface ComposeFields {
  mailboxId: string
  to: string
  cc: string
  subject: string
  text: string
  project: ProjectChoice | null
  kept: MailAttachment[]
  files: File[]
}

export interface ComposeStart {
  id: string
  revision: number | null
  replyTo: string | null
  /** Zwischenzeitlich gesendete Entwürfe lassen sich nicht mehr bearbeiten. */
  locked?: boolean
  fields: ComposeFields
}

const prefixed = (prefix: string, subject: string) => new RegExp(`^${prefix}:`, 'i').test(subject) ? subject : `${prefix}: ${subject}`.trim()
const textOf = (mail: MailMessage) => mail.body_text || (mail.body_html ? htmlAsText(mail.body_html) : '')
const quoted = (value: string) => value.split('\n').map(line => `> ${line}`.trimEnd()).join('\n')
const withSignature = (signature: string) => signature.trim() ? `\n\n-- \n${signature.trim()}` : ''
const sentAt = (mail: MailMessage) => formatDateTime(mail.received_at ?? mail.sent_at ?? mail.created_at)

/** Zerlegt "Name <adresse>, adresse" in reine Adressen; Kommas in Anführungszeichen trennen nicht. */
export function parseRecipients(value: string): string[] {
  const parts = value.match(/(?:"[^"]*"|[^,;\n"])+/g) ?? []
  const addresses = parts.map(part => (/<([^<>]*)>\s*$/.exec(part)?.[1] ?? part).trim()).filter(Boolean)
  return [...new Set(addresses)]
}

export function invalidRecipients(addresses: string[]): string[] {
  return addresses.filter(address => !/^[^\s@<>"]+@[^\s@<>"]+$/.test(address))
}

export function startCompose(source: ComposeSource, mail: MailMessage | null, signature: string): ComposeStart {
  const id = crypto.randomUUID()
  const empty: ComposeFields = { mailboxId: '', to: '', cc: '', subject: '', text: withSignature(signature), project: null, kept: [], files: [] }
  if (!mail || source === 'new') return { id, revision: null, replyTo: null, fields: empty }

  const fields: ComposeFields = {
    ...empty, mailboxId: mail.mailbox_id ?? '', subject: mail.subject,
    project: mail.project_id ? { id: mail.project_id, name: mail.project_name || 'Zugeordnetes Projekt' } : null,
  }
  const content: Pick<ComposeFields, 'to' | 'cc' | 'text' | 'kept'> = { to: mail.to.join(', '), cc: mail.cc.join(', '), text: textOf(mail), kept: mail.attachments }
  if (source === 'draft') return { id: mail.id, revision: mail.revision, replyTo: null, locked: mail.status !== 'draft' && mail.status !== 'failed', fields: { ...fields, ...content } }
  if (source === 'copy') return { id, revision: null, replyTo: null, fields: { ...fields, ...content } }
  if (source === 'reply') return {
    id, revision: null, replyTo: mail.id,
    fields: {
      ...fields, to: mail.direction === 'inbound' ? mail.reply_to || mail.from_address : mail.to.join(', '), subject: prefixed('Re', mail.subject),
      text: `${withSignature(signature)}\n\nAm ${sentAt(mail)} schrieb ${mail.from_name || mail.from_address}:\n${quoted(textOf(mail))}`,
    },
  }
  const head = [`Von: ${mail.from_name ? `${mail.from_name} <${mail.from_address}>` : mail.from_address}`, `Datum: ${sentAt(mail)}`, `An: ${mail.to.join(', ')}`, `Betreff: ${mail.subject}`]
  return { id, revision: null, replyTo: null, fields: { ...fields, subject: prefixed('Fwd', mail.subject), text: `${withSignature(signature)}\n\n---------- Weitergeleitete Nachricht ----------\n${head.join('\n')}\n\n${textOf(mail)}`, kept: mail.attachments } }
}

export function toMail(start: Pick<ComposeStart, 'id' | 'revision' | 'replyTo'>, fields: ComposeFields): ComposeMail {
  return {
    id: start.id, expected_revision: start.revision, mailbox_id: fields.mailboxId || null, to: parseRecipients(fields.to), cc: parseRecipients(fields.cc),
    subject: fields.subject.trim(), body_text: fields.text, project_id: fields.project?.id ?? null, reply_to_message_id: start.replyTo, attachment_ids: fields.kept.map(file => file.id),
  }
}
