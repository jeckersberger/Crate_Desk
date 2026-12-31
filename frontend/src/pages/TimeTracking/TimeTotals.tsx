import { formatMinutes } from '../../services/timeTracking'
import { displayCalendarDate } from '../../services/projectReads'
import type { TimeSummary, TimeTotal } from '../../types/crew'
import { useProjectNames } from './useTimes'

function TotalTable({ title, rows, label }: { title: string; rows: TimeTotal[]; label: (row: TimeTotal) => string }) {
  const most = Math.max(...rows.map(row => row.minutes), 1)
  return (
    <section className="module-card" aria-label={title}>
      <h2>{title}</h2>
      <table className="module-table time-totals">
        <thead><tr><th>Name</th><th className="is-number">Einträge</th><th className="is-number">Arbeitszeit</th></tr></thead>
        <tbody>
          {rows.map(row => (
            <tr key={row.id ?? row.name}>
              <td>{label(row)}<span className="time-bar" aria-hidden="true"><span style={{ width: `${row.minutes / most * 100}%` }} /></span></td>
              <td className="is-number">{row.entries}</td>
              <td className="is-number">{formatMinutes(row.minutes)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </section>
  )
}

/** Summen des Dienstes über den gewählten Zeitraum; laufende und stornierte Einträge zählen nicht. */
export function TimeTotals({ summary }: { summary: TimeSummary }) {
  const projectName = useProjectNames(summary.by_project.map(row => row.id))
  if (summary.entries === 0) return <p className="module-card">Im gewählten Zeitraum gibt es noch keine abgeschlossene Arbeitszeit.</p>
  return (
    <div className="module-cards">
      <TotalTable title="Je Person" rows={summary.by_member} label={row => row.name} />
      <TotalTable title="Je Projekt" rows={summary.by_project} label={row => projectName(row.id)} />
      <TotalTable title="Je Tätigkeit" rows={summary.by_activity} label={row => row.name || 'Ohne Angabe'} />
      <TotalTable title="Je Tag" rows={summary.by_day} label={row => displayCalendarDate(row.name)} />
    </div>
  )
}
