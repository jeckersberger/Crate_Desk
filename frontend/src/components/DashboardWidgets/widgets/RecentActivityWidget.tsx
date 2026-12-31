import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { useUserNames } from '../../../hooks/useUserNames'
import { auditLog } from '../../../services/audit'
import { auditLink, auditSummary } from '../../../services/auditLabels'
import { formatDateTime } from '../../../services/moduleWire'
import { WidgetData } from '../WidgetData'

export function RecentActivityWidget() {
  const { nameOf } = useUserNames()
  const query = useQuery({ queryKey: ['audit', 'recent'], queryFn: () => auditLog.list({}, 1, 10), staleTime: 60_000 })
  return (
    <WidgetData query={query} failed="Aktivitäten konnten nicht geladen werden" empty={data => data.items.length === 0 && 'Noch keine Aktivitäten vorhanden.'}>
      {data => (
        <div className="widget-list">
          {data.items.map(entry => {
            const link = auditLink(entry), summary = auditSummary(entry)
            return (
              <div key={entry.id} className="widget-list__item">
                <div className="widget-list__content">
                  <p className="widget-list__title">{link ? <Link to={link}>{summary}</Link> : summary}</p>
                  <p className="widget-list__meta">{nameOf(entry.userId)} · {formatDateTime(entry.createdAt)}</p>
                </div>
              </div>
            )
          })}
          <Link className="widget-link" to="/audit">Ganzes Protokoll</Link>
        </div>
      )}
    </WidgetData>
  )
}
