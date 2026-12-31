import type { ReactNode } from 'react'
import { useQuery, type UseQueryResult } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { counted } from '../../../services/finance'
import { displayCalendarDate } from '../../../services/projectReads'
import { reportingApi } from '../../../services/reporting'
import { momentText } from '../../../utils/berlinTime'
import { WidgetData } from '../WidgetData'

/** Die ersten Einträge einer Auswertung mit Link auf die ganze Liste. */
function ReportWidget<T>({ query, empty, all, report, row }: { query: UseQueryResult<T[]>; empty: string; all: (count: number) => string; report: string; row: (entry: T) => { key: string; to: string; title: string; detail: ReactNode } }) {
  return (
    <WidgetData query={query} failed="Die Liste konnte nicht geladen werden" empty={rows => rows.length === 0 && empty}>
      {rows => (
        <div className="widget-list">
          {rows.slice(0, 5).map(row).map(entry => (
            <div key={entry.key} className="widget-list__item">
              <div className="widget-list__content">
                <Link className="widget-link" to={entry.to}>{entry.title}</Link>
                <p className="widget-list__meta">{entry.detail}</p>
              </div>
            </div>
          ))}
          <Link className="widget-link" to={`/reports?report=${report}`}>{all(rows.length)}</Link>
        </div>
      )}
    </WidgetData>
  )
}

export function UnbilledWidget() {
  const query = useQuery({ queryKey: ['finance', 'report-unbilled'], queryFn: reportingApi.unbilled, staleTime: 5 * 60_000 })
  return <ReportWidget query={query} empty="Alles abgerechnet." all={count => `${counted(count, 'Projekt', 'Projekte')} ansehen`} report="unbilled" row={project => {
    const last = project.end_date || project.start_date
    return { key: project.id, to: `/projects/${project.id}?tab=finance`, title: project.name, detail: [project.customer_name, last && `beendet ${displayCalendarDate(last)}`].filter(Boolean).join(' · ') || 'ohne Datum' }
  }} />
}

export function OverdueReturnsWidget() {
  const query = useQuery({ queryKey: ['overdue-returns'], queryFn: reportingApi.overdueReturns, staleTime: 5 * 60_000 })
  return <ReportWidget query={query} empty="Alles ist pünktlich zurück." all={count => `${counted(count, 'Eintrag', 'Einträge')} ansehen`} report="returns" row={entry => ({
    key: `${entry.project_id}:${entry.equipment_id}:${entry.due_date}`, to: `/projects/${entry.project_id}?tab=equipment`, title: `${entry.quantity} × ${entry.equipment_name}`,
    detail: `${entry.project_name || 'Projekt'} · ${entry.days_overdue ? `seit ${counted(entry.days_overdue, 'Tag', 'Tagen')} überfällig` : entry.due_at ? `fällig war ${momentText(entry.due_at)}` : 'Rückgabe fehlt'}`,
  })} />
}
