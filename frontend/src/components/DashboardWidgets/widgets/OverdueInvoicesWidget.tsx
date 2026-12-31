import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { formatMoney } from '../../../services/finance'
import { invoicesApi } from '../../../services/invoices'
import { WidgetData } from '../WidgetData'

export function OverdueInvoicesWidget() {
  const query = useQuery({ queryKey: ['finance', 'stats', 'overview'], queryFn: () => invoicesApi.stats(), staleTime: 5 * 60_000 })
  return (
    <WidgetData query={query} failed="Rechnungen konnten nicht geladen werden" empty={stats => stats.overdue_count === 0 && 'Keine überfälligen Rechnungen.'}>
      {stats => (
        <div className="overdue-widget">
          <div className="overdue-widget__stats">
            <div className="overdue-widget__stat"><span className="overdue-widget__number overdue-widget__number--danger">{stats.overdue_count}</span><span className="overdue-widget__label">{stats.overdue_count === 1 ? 'Rechnung' : 'Rechnungen'}</span></div>
            <div className="overdue-widget__stat"><span className="overdue-widget__number">{formatMoney(stats.overdue_amount)}</span><span className="overdue-widget__label">noch offen</span></div>
          </div>
          <Link className="widget-link" to="/invoices/dunning">Zu den Mahnungen</Link>
        </div>
      )}
    </WidgetData>
  )
}
