import { Link } from 'react-router-dom'
import { ABSENCE_TYPES } from '../../services/crew'
import { displayCalendarDate } from '../../services/projectReads'
import type { Absence } from '../../types/crew'

const dayCount = (absence: Absence) => Math.round((Date.parse(absence.end_date) - Date.parse(absence.start_date)) / 86_400_000) + 1

export function AbsenceTable({ absences, name }: { absences: Absence[]; name: (memberId: string) => string }) {
  return (
    <>
      <p className="module-hint">Abwesenheiten werden im <Link to="/crew/availability">Verfügbarkeitskalender</Link> gepflegt.</p>
      {absences.length === 0 ? <p className="module-card">Im gewählten Zeitraum sind keine Abwesenheiten eingetragen.</p> : (
        <div className="module-table-wrap">
          <table className="module-table">
            <thead><tr><th>Person</th><th>Art</th><th>Von</th><th>Bis</th><th className="is-number">Tage</th></tr></thead>
            <tbody>
              {absences.map(absence => (
                <tr key={absence.id}>
                  <td>{name(absence.crew_member_id)}</td>
                  <td>{ABSENCE_TYPES[absence.block_type]}{absence.notes && <small>{absence.notes}</small>}</td>
                  <td>{displayCalendarDate(absence.start_date)}</td>
                  <td>{displayCalendarDate(absence.end_date)}</td>
                  <td className="is-number">{dayCount(absence)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </>
  )
}
