import type { ReactNode } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonCard } from '../../components/Skeleton/SkeletonLoader'
import { mailError } from '../../services/mail'
import { formatDateTime } from '../../services/moduleWire'
import { MAIL_STATUS_LABELS, type MailMessage, type MailPage } from '../../types/mail'

export const MAILS_PER_PAGE = 25

interface MailListProps {
  query: UseQueryResult<MailPage>
  page: number
  onPage: (page: number) => void
  selectedId: string | null
  onSelect: (mail: MailMessage) => void
  /** Wird gezeigt, wenn der Server bestätigt hat, dass es keine Einträge gibt. */
  empty: ReactNode
  onDelete?: (mail: MailMessage) => void
}

const people = (mail: MailMessage) => mail.direction === 'inbound'
  ? mail.from_name || mail.from_address || 'Unbekannter Absender'
  : `An: ${mail.to.join(', ') || 'kein Empfänger'}`

export const mailDate = (mail: MailMessage) => mail.received_at ?? mail.sent_at ?? mail.updated_at

export function MailStatusBadge({ mail }: { mail: MailMessage }) {
  if (mail.direction === 'inbound') return null
  return <span className={`mail-status mail-status--${mail.status}`}>{MAIL_STATUS_LABELS[mail.status]}</span>
}

export function MailList({ query, page, onPage, selectedId, onSelect, empty, onDelete }: MailListProps) {
  const { data, error, isPending, refetch } = query
  if (isPending) return <div className="mail-list" aria-busy="true" aria-label="E-Mails werden geladen"><SkeletonCard count={4} /></div>
  if (error && !data) return <div className="mail-list"><ErrorState compact title="E-Mails konnten nicht geladen werden" description={mailError(error)} onRetry={() => void refetch()} /></div>
  const pages = Math.max(1, Math.ceil(data.total / MAILS_PER_PAGE))
  return (
    <div className="mail-list">
      {error && <p className="module-alert" role="alert">Aktualisierung fehlgeschlagen: {mailError(error)}</p>}
      {data.items.length === 0 && page === 1 && empty}
      {data.items.length === 0 && page > 1 && <p className="mail-list__note">Auf dieser Seite gibt es keine E-Mails mehr.</p>}
      <ul aria-label="E-Mails">
        {data.items.map(mail => {
          const unread = mail.direction === 'inbound' && !mail.is_read
          return (
            <li key={mail.id}>
              <button type="button" aria-current={selectedId === mail.id || undefined} onClick={() => onSelect(mail)}
                className={`mail-item ${unread ? 'mail-item--unread' : ''} ${selectedId === mail.id ? 'mail-item--selected' : ''}`}>
                <span className="mail-item__head">
                  <span className="mail-item__people">{unread && <span className="mail-sr">Ungelesen: </span>}{people(mail)}</span>
                  <time dateTime={mailDate(mail)}>{formatDateTime(mailDate(mail))}</time>
                </span>
                <span className="mail-item__subject">{mail.subject || '(Kein Betreff)'}</span>
                {mail.preview && <span className="mail-item__preview">{mail.preview}</span>}
                <span className="mail-item__tags">
                  <MailStatusBadge mail={mail} />
                  {mail.mailbox_label && <span className="mail-tag">{mail.mailbox_label}</span>}
                  {mail.project_id && <span className="mail-tag mail-tag--project">{mail.project_name || 'Projekt'}</span>}
                </span>
              </button>
              {onDelete && <button type="button" className="btn btn--secondary btn--sm" aria-label={`Entwurf „${mail.subject || '(Kein Betreff)'}“ löschen`} onClick={() => onDelete(mail)}>Löschen</button>}
            </li>
          )
        })}
      </ul>
      {(pages > 1 || page > 1) && (
        <div className="mail-list__pages">
          <button type="button" className="btn btn--secondary btn--sm" disabled={page <= 1} onClick={() => onPage(page - 1)}>Zurück</button>
          <span>Seite {page} von {pages}</span>
          <button type="button" className="btn btn--secondary btn--sm" disabled={page >= pages} onClick={() => onPage(page + 1)}>Weiter</button>
        </div>
      )}
    </div>
  )
}
