import { Link } from 'react-router-dom'
import type { AuditEntry } from '../../services/audit'
import { auditActionLabel, auditDetailLabel, auditEntityLabel, auditLink, auditStepLabel } from '../../services/auditLabels'
import { getStatusLabel } from '../../utils/statusLabels'

const time = new Intl.DateTimeFormat('de-DE', { dateStyle: 'medium', timeStyle: 'medium' })
const detail = ([key, value]: [string, string]) => `${auditDetailLabel(key)}: ${key === 'status' ? getStatusLabel(value) : value}`

export function AuditTable({ entries, nameOf }: { entries: AuditEntry[]; nameOf: (id: string | null) => string }) {
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Zeitpunkt</th><th>Benutzer</th><th>Vorgang</th><th>Bereich</th><th>Einzelheiten</th></tr></thead>
        <tbody>
          {entries.map(entry => {
            const link = auditLink(entry)
            const step = auditStepLabel(entry.entityType, entry.step)
            return (
              <tr key={entry.id}>
                <td>{time.format(new Date(entry.createdAt))}<small title={`Prüfsumme: ${entry.checksum}`}>Nr. {entry.sequence}</small></td>
                <td>{nameOf(entry.userId)}</td>
                <td>{auditActionLabel(entry.action)}{step && <small>{step}</small>}</td>
                <td>{auditEntityLabel(entry.entityType, entry.step)}</td>
                <td>
                  {Object.entries(entry.details).map(row => <div key={row[0]}>{detail(row)}</div>)}
                  {link && <Link to={link}>Öffnen</Link>}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}
