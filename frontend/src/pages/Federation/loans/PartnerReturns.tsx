import { useQuery } from '@tanstack/react-query'
import { Undo2 } from 'lucide-react'
import { Link } from 'react-router-dom'
import { loanKeys, loanService } from '../../../services/loans'
import { useModuleVisible } from '../../../stores/moduleStore'
import type { LoanEntry } from '../../../types/loan'
import { endText } from '../../../utils/berlinTime'
import { isLate, isOut } from './loanText'
import '../../../styles/modulePage.scss'
import './loans.scss'

const SOON = 2 * 24 * 3_600_000
const SHOWN = 3
const target = (entry: LoanEntry) => entry.source === 'loan' ? `/federation?leihe=${entry.id}` : '/federation?bereich=rentals'
const due = (entry: LoanEntry) => !entry.until ? '' : isLate(entry) ? `überfällig seit ${endText(entry.until)}` : `bis ${endText(entry.until)}`

/** Geräte von Partnern, die zurückmüssen: überfällig oder in den nächsten zwei Tagen. */
function useDueReturns() {
  const visible = useModuleVisible()('federation')
  const { data = [] } = useQuery({ queryKey: loanKeys.open('borrower'), queryFn: () => loanService.open('borrower'), enabled: visible, staleTime: 5 * 60_000, retry: false })
  return data.filter(entry => isOut(entry) && !entry.brought_back && !!entry.until && Date.parse(entry.until) < Date.now() + SOON)
    .sort((a, b) => Date.parse(a.until!) - Date.parse(b.until!))
}

/** Erinnerung auf der Startseite; ohne fällige Rückgaben erscheint nichts. */
export function PartnerReturnNotice() {
  const entries = useDueReturns(), late = entries.some(isLate)
  if (!entries.length) return null
  return <section className={`module-ui partner-returns${late ? ' is-late' : ''}`} aria-label="Rückgabe an Partner">
    <Undo2 size={20} aria-hidden="true" />
    <div>
      <strong>{late ? 'Rückgabe an Partner überfällig' : 'Bald an Partner zurückgeben'}</strong>
      <ul>
        {entries.slice(0, SHOWN).map(entry => <li key={entry.id}><Link to={target(entry)}>{entry.title}</Link> {`an ${entry.partner_name}, ${due(entry)}`}</li>)}
      </ul>
      {entries.length > SHOWN && <Link to="/federation?bereich=rentals">{`Alle ${entries.length} Rückgaben ansehen`}</Link>}
    </div>
  </section>
}

/** Ergänzung zu den überfälligen Rückgaben der eigenen Kunden. */
export function PartnerReturnList() {
  const entries = useDueReturns()
  if (!entries.length) return null
  return <section className="module-card partner-return-list">
    <h2>Rückgabe an Partner</h2>
    <p className="module-hint">Geliehene Geräte, die überfällig sind oder in den nächsten zwei Tagen zurückmüssen.</p>
    <div className="module-table-wrap"><table className="module-table loan-table">
      <thead><tr><th>Material</th><th>Partner</th><th>Projekt</th><th>Rückgabe</th></tr></thead>
      <tbody>{entries.map(entry => <tr key={entry.id}>
        <td data-label="Material"><Link to={target(entry)}>{entry.title}</Link></td>
        <td data-label="Partner">{entry.partner_name}</td>
        <td data-label="Projekt">{entry.project_id ? <Link to={`/projects/${entry.project_id}`}>{entry.project_name || 'Projekt öffnen'}</Link> : '—'}</td>
        <td data-label="Rückgabe"><span className={isLate(entry) ? 'is-warning' : undefined}>{due(entry)}</span></td>
      </tr>)}</tbody>
    </table></div>
  </section>
}
