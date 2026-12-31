import { Link } from 'react-router-dom'
import type { PeriodBooking, PeriodConflict } from '../../services/projectPeriod'
import { counted } from '../../services/finance'
import { endText, momentText, spanText } from '../../utils/berlinTime'
import '../../styles/modulePage.scss'

function when({ starts_at: from, ends_at: until, overdue }: PeriodBooking): string {
  if (overdue && until) return `Rückgabe überfällig seit ${momentText(until)}`
  if (from && until) return spanText(from, until)
  return until ? `bis ${endText(until)}` : 'ohne festes Ende'
}

const shortage = ({ loan_from: from, loan_until: until }: PeriodConflict) => from && until ? `Leihgerät, nur ${spanText(from, until)}` : 'Bestand reicht nicht'

/** Welche Geräte fehlen und welches andere Projekt sie wann braucht. */
export function PeriodConflicts({ conflicts }: { conflicts: PeriodConflict[] }) {
  return (
    <div className="module-ui period-conflicts">
      <div className="module-table-wrap">
        <table className="module-table" aria-label="Terminkonflikte">
          <thead><tr><th>Gerät</th><th className="is-number">Es fehlen</th><th>Gebucht für</th><th>Wann</th></tr></thead>
          <tbody>{conflicts.map(item => (
            <tr key={item.equipment_id}>
              <td><Link to={`/equipment/${item.equipment_id}`}>{item.equipment_name}</Link></td>
              <td className="is-number" data-label="Es fehlen">{item.missing}</td>
              <td data-label="Gebucht für">{item.bookings.length ? item.bookings.map((booking, index) => <div key={index}><Link to={`/projects/${booking.project_id}`}>{booking.project_name || 'Anderes Projekt'}</Link> ({booking.quantity} Stück)</div>) : shortage(item)}</td>
              <td data-label="Wann">{item.bookings.map((booking, index) => <div key={index}>{when(booking)}</div>)}{item.buffer_hours > 0 && <small>danach {counted(item.buffer_hours, 'Stunde', 'Stunden')} Vorbereitung</small>}</td>
            </tr>
          ))}</tbody>
        </table>
      </div>
      <p className="module-hint">Alles bleibt, wie es war. Bitte andere Zeiten wählen oder die Menge der betroffenen Geräte ändern.</p>
    </div>
  )
}
