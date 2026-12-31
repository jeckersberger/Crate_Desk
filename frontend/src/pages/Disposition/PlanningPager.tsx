import { planningPageSize } from './usePlanningRows'
import './PlanningPager.scss'

/** Blättern durch das Equipment der Zeitansichten. */
export function PlanningPager({ page, total, onPage }: { page: number; total: number; onPage: (page: number) => void }) {
  const pages = Math.max(1, Math.ceil(total / planningPageSize))
  if (pages === 1) return null
  return <nav className="planningPager" aria-label="Seiten der Zeitansicht">
    <button type="button" className="btn btn--secondary" disabled={page <= 1} onClick={() => onPage(page - 1)}>Vorherige Seite</button>
    <span role="status">Equipment {(page - 1) * planningPageSize + 1}–{Math.min(page * planningPageSize, total)} von {total}</span>
    <button type="button" className="btn btn--secondary" disabled={page >= pages} onClick={() => onPage(page + 1)}>Nächste Seite</button>
  </nav>
}
