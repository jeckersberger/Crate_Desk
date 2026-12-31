import type { ChainCheck } from '../../services/audit'

export function ChainResult({ result, onClose }: { result: ChainCheck; onClose: () => void }) {
  return (
    <section className={result.valid ? 'module-card' : 'module-alert'} role="status" aria-label="Prüfergebnis">
      <h2>{result.total === 0 ? 'Noch keine Einträge zu prüfen' : result.valid ? 'Das Protokoll ist unverändert' : 'Das Protokoll wurde verändert'}</h2>
      {result.total > 0 && <p>{result.total.toLocaleString('de-DE')} Einträge geprüft, Nr. {result.from} bis {result.to}.</p>}
      {!result.valid && result.firstBroken !== null && <p>Der erste fehlerhafte oder fehlende Eintrag ist Nr. {result.firstBroken}. Bitte Zugriff auf Server und Datenbank prüfen.</p>}
      <div className="module-actions"><button type="button" className="btn btn--secondary btn--sm" onClick={onClose}>Schließen</button></div>
    </section>
  )
}
