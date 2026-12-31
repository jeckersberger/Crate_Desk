import { Link } from 'react-router-dom'
import { StatusBadge } from '../../../components/StatusBadge/StatusBadge'
import { formatPrice } from '../../../services/federation'
import { usePermissions } from '../../../services/roles'
import type { LoanEntry } from '../../../types/loan'
import { spanText } from '../../../utils/berlinTime'
import { entryStanding, isLate, priceText } from './loanText'
import { loanWords } from './loanWords'

/** Leihen und von Hand geführte Zumietungen in einer Tabelle. */
export function LoanTable({ entries, showProject = true, onOpen }: { entries: LoanEntry[]; showProject?: boolean; onOpen: (entry: LoanEntry) => void }) {
  const { manage } = usePermissions()
  return (
    <div className="module-table-wrap">
      <table className="module-table loan-table">
        <thead><tr><th>Material oder Personal</th><th>Partnerfirma</th>{showProject && <th>Projekt</th>}<th>Zeitraum</th>{manage && <th className="is-number">Preis netto</th>}<th>Status</th><th>Aktion</th></tr></thead>
        <tbody>
          {entries.map(entry => {
            const state = entryStanding(entry)
            return (
              <tr key={entry.id}>
                <td>{entry.title || 'Ohne Bezeichnung'}<small>{entry.source === 'manual' ? 'von Hand geführt' : entry.staff ? 'Personal über CrateDesk' : 'über CrateDesk'}</small></td>
                <td data-label="Partner">{entry.partner_name || '—'}</td>
                {showProject && <td data-label="Projekt">{entry.project_id ? <Link to={`/projects/${entry.project_id}?tab=${loanWords(entry.staff).tab}`}>{entry.project_name || 'Projekt öffnen'}</Link> : '—'}</td>}
                <td data-label="Zeitraum">{entry.from && entry.until ? spanText(entry.from, entry.until) : 'Kein Zeitraum'}{isLate(entry) && <small className="is-warning">Rückgabe überfällig</small>}</td>
                {manage && <td className="is-number" data-label="Preis netto">{entry.source === 'manual' ? formatPrice(entry.total) : priceText(entry.total)}</td>}
                <td data-label="Status"><StatusBadge status={state.badge} label={state.label} size="sm" />
                  {entry.noted && <small className="is-warning">Bitte klären</small>}
                  {entry.undelivered && <small>Partner nicht erreichbar</small>}
                  {entry.brought_back && isLate(entry) && <small>als zurückgebracht gemeldet</small>}</td>
                <td><button type="button" className="btn btn--secondary btn--sm" aria-label={`${entry.title || 'Zumietung'} öffnen`} onClick={() => onOpen(entry)}>Öffnen</button></td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
