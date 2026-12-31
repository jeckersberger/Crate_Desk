import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import '../../styles/modulePage.scss'
import './Mail.scss'

export type MailView = 'inbox' | 'sent' | 'drafts' | 'compose'

const VIEWS: { key: MailView; label: string; path: string }[] = [
  { key: 'inbox', label: 'Posteingang', path: '/mail/inbox' },
  { key: 'sent', label: 'Gesendet', path: '/mail/sent' },
  { key: 'drafts', label: 'Entwürfe', path: '/mail/sent?view=drafts' },
]

interface MailNavProps {
  view: MailView
  title: string
  hint: string
  unread?: number
  actions?: ReactNode
  /** Liefert false, wenn die Seite wegen ungespeicherter Eingaben nicht verlassen werden soll. */
  mayLeave?: () => boolean
}

/** Kopfzeile und Bereichswechsel aller E-Mail-Seiten. */
export function MailNav({ view, title, hint, unread, actions, mayLeave }: MailNavProps) {
  const guard = (event: React.MouseEvent) => { if (mayLeave && !mayLeave()) event.preventDefault() }
  return (
    <>
      <header className="module-head">
        <div>
          <h1>{title}</h1>
          <p className="module-hint">{hint}</p>
        </div>
        <div className="module-actions">
          {actions}
          {view !== 'compose' && <Link className="btn btn--primary" to="/mail/compose">Verfassen</Link>}
        </div>
      </header>
      <nav className="module-tabs" aria-label="E-Mail-Bereiche">
        {VIEWS.map(item => (
          <Link key={item.key} to={item.path} onClick={guard} aria-current={view === item.key ? 'page' : undefined}
            className={`mail-tab ${view === item.key ? 'mail-tab--active' : ''}`}>
            {item.label}
            {item.key === 'inbox' && !!unread && <span className="mail-count">{unread}</span>}
          </Link>
        ))}
      </nav>
    </>
  )
}
