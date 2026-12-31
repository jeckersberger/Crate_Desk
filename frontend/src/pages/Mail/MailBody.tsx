import { useMemo, useState } from 'react'
import type { MailMessage } from '../../types/mail'
import { hasRemoteContent, mailDocument } from './mailContent'

/** Zeigt den Inhalt; HTML nur bereinigt und in einem Rahmen ohne Skripte und ohne Zugriff auf CrateDesk. */
export function MailBody({ mail }: { mail: MailMessage }) {
  const [remoteImages, setRemoteImages] = useState(false)
  const html = mail.body_html
  const documentText = useMemo(() => html ? mailDocument(html, remoteImages) : '', [html, remoteImages])
  return (
    <div className="mail-body">
      {mail.is_truncated && <p className="module-hint">Diese Nachricht ist zu groß und wird hier nur gekürzt angezeigt. Vollständig ist sie im Postfach beim Anbieter zu finden.</p>}
      {html && !remoteImages && hasRemoteContent(html) && (
        <div className="mail-body__remote">
          <span>Externe Bilder sind blockiert. Beim Laden erfährt der Absender, dass die E-Mail geöffnet wurde.</span>
          <button type="button" className="btn btn--secondary btn--sm" onClick={() => setRemoteImages(true)}>Externe Bilder laden</button>
        </div>
      )}
      {html
        ? <iframe title="Inhalt der E-Mail" className="mail-body__frame" sandbox="allow-popups allow-popups-to-escape-sandbox" referrerPolicy="no-referrer" srcDoc={documentText} />
        : <div className="mail-body__text">{mail.body_text || 'Diese E-Mail enthält keinen Text.'}</div>}
    </div>
  )
}
