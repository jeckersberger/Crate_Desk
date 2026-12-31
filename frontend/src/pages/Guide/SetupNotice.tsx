import { Link } from 'react-router-dom'
import { useSetupGuide } from './useSetupGuide'
import '../../styles/modulePage.scss'
import './Guide.scss'

/** Führt auf der Startseite zum nächsten offenen Schritt; ist alles erledigt oder ausgeblendet, erscheint nichts. */
export function SetupNotice() {
  const guide = useSetupGuide(true)
  if (!guide.ready || !guide.next) return null
  return (
    <section className="module-ui" aria-label="Einrichtung">
      <div className="module-card guideNotice">
        <div className="guideStep__text">
          <strong>{`Einrichtung: ${guide.done} von ${guide.total} erledigt`}</strong>
          <progress max={guide.total} value={guide.done} aria-label="Fortschritt der Einrichtung" />
          <span>Als Nächstes: {guide.next.title}. {guide.next.why}</span>
        </div>
        <div className="module-actions">
          <Link className="btn btn--primary" to={guide.next.href}>{guide.next.action}</Link>
          <Link className="btn btn--secondary" to="/setup-guide">Alle Schritte</Link>
          <button type="button" className="guideLink" disabled={guide.save.isPending} onClick={() => guide.save.mutate({ hidden: true })}>Ausblenden</button>
        </div>
      </div>
    </section>
  )
}
