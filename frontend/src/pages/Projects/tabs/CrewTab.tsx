import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { crewApi, formatCents } from '../../../services/crew'
import { bookingApi, type CrewBookingRequest } from '../../../services/crewBookings'
import { formatDateTime, wireError } from '../../../services/moduleWire'
import { usePermissions } from '../../../services/roles'
import type { Project } from '../../../types/project'
import { useModuleVisible } from '../../../stores/moduleStore'
import { toast } from '../../../utils/toasts'
import { AssignmentStatusControl } from '../../Crew/AssignmentStatusControl'
import { useMembers } from '../../TimeTracking/useTimes'
import { assignmentPeriod } from '../../TimeTracking/WorkFields'
import { CrewAssignmentDialog } from './CrewAssignmentDialog'
import { ProjectSubRentals } from './ProjectSubRentals'
import { CrewBookingCell, type BookingNotice } from './CrewBookingCell'
import '../ProjectDetail.scss'
import './CrewTab.scss'

/** Neueste Anfrage je Einsatz. */
function latestBookings(bookings: CrewBookingRequest[]): Map<string, CrewBookingRequest> {
  const latest = new Map<string, CrewBookingRequest>()
  for (const booking of bookings) {
    const known = latest.get(booking.assignment_id)
    if (!known || Date.parse(booking.created_at) > Date.parse(known.created_at)) latest.set(booking.assignment_id, booking)
  }
  return latest
}

const copyLink = (link: string) => navigator.clipboard.writeText(link).then(
  () => toast.success('Antwortlink kopiert'), () => toast.error('Antwortlink konnte nicht kopiert werden'))

export function CrewTab({ project }: { project: Project }) {
  const { manage } = usePermissions(), moduleVisible = useModuleVisible()
  const [adding, setAdding] = useState(false)
  const [notice, setNotice] = useState<BookingNotice | null>(null)
  const assignments = useQuery({ queryKey: ['crew', 'assignments', { project: project.id }], queryFn: () => crewApi.listAssignments({ project_id: project.id }), staleTime: 0 })
  const bookings = useQuery({ queryKey: ['booking-requests'], queryFn: bookingApi.list, staleTime: 0 })
  const members = useMembers()
  const queries = [assignments, bookings, members]
  const error = queries.find(query => query.error)?.error

  const byAssignment = latestBookings(bookings.data ?? [])
  const byId = new Map((members.data ?? []).map(member => [member.id, member]))
  const rows = (assignments.data ?? []).map(assignment => {
    const member = byId.get(assignment.crew_member_id), rate = member?.hourly_rate_cents ?? 0
    return { assignment, name: member?.name ?? 'Nicht mehr vorhandene Person', rate, cost: Math.round(assignment.hours_planned * rate) }
  })
  // Den Stundensatz liefert der Dienst nur an Administratoren und Manager.
  const counted = rows.filter(row => row.assignment.status !== 'cancelled'), total = counted.reduce((sum, row) => sum + row.cost, 0)
  const incomplete = counted.filter(row => row.cost === 0).length
  const ready = queries.every(query => query.data)
  return (
    <div className="crew-tab">
      <div className="sectionHeader">
        <h3 className="sectionTitle">Crew{ready && ` (${counted.length})`}</h3>
        {manage && <button type="button" className="btn btn--primary" disabled={!members.data} onClick={() => setAdding(true)}>+ Position hinzufügen</button>}
      </div>

      {notice && (
        <div role="status" className={`crew-notice crew-notice--${notice.kind}`}>
          {notice.text}
          {notice.link && <button type="button" className="btn btn--secondary btn--sm" onClick={() => { void copyLink(notice.link!) }}>Antwortlink kopieren</button>}
        </div>
      )}

      {error ? (
        <div className="emptyState" role="alert">
          <h4 className="emptyStateTitle">Crew-Daten konnten nicht geladen werden</h4>
          <p className="emptyStateText">{wireError(error)}</p>
          <button type="button" className="btn btn--secondary" onClick={() => { for (const query of queries) if (query.error) void query.refetch() }}>Erneut laden</button>
        </div>
      ) : !ready ? <div className="emptyState"><p className="emptyStateText">Crew-Daten werden geladen…</p></div> : rows.length === 0 ? (
        <div className="emptyState">
          <h4 className="emptyStateTitle">Keine Crew-Positionen</h4>
          <p className="emptyStateText">{manage ? 'Crew-Mitglieder mit Position, Zeitraum und geplanten Stunden einteilen.' : 'Für dieses Projekt ist noch niemand eingeteilt.'}</p>
        </div>
      ) : (
        <div style={{ overflowX: 'auto' }}>
          <table className="dataTable">
            <thead>
              <tr>
                <th>Person</th><th>Zeitraum</th><th className="is-number">Stunden</th>{manage && <th className="is-number">Geplante Kosten</th>}<th>Status</th><th>Buchungsanfrage</th>
              </tr>
            </thead>
            <tbody>
              {rows.map(({ assignment, name, rate, cost }) => (
                <tr key={assignment.id}>
                  <td><Link to={`/crew/${assignment.crew_member_id}`}>{name}</Link><small>{assignment.role || 'Ohne Position'}</small></td>
                  <td>{assignmentPeriod(assignment)}{assignment.place && <small>{assignment.place}</small>}</td>
                  <td className="is-number">{assignment.hours_planned > 0 ? assignment.hours_planned.toLocaleString('de-DE') : '–'}</td>
                  {manage && <td className="is-number">{cost ? formatCents(cost) : '–'}{rate > 0 && <small>{formatCents(rate)} je Stunde</small>}</td>}
                  <td>
                    <AssignmentStatusControl assignment={assignment} label={name} />
                    {assignment.responded_at && <small>Antwort vom {formatDateTime(assignment.responded_at)}{assignment.response_message && `: ${assignment.response_message}`}</small>}
                  </td>
                  <td><CrewBookingCell project={project} assignment={assignment} memberName={name} booking={byAssignment.get(assignment.id)} canManage={manage} onNotice={setNotice} /></td>
                </tr>
              ))}
            </tbody>
            {manage && total > 0 && (
              <tfoot>
                <tr>
                  <td colSpan={3}>Geplante Crew-Kosten{incomplete > 0 && <small>Ohne {incomplete === 1 ? 'eine Position' : `${incomplete} Positionen`}, bei denen Stunden oder Stundensatz fehlen</small>}</td>
                  <td className="is-number">{formatCents(total)}</td>
                  <td colSpan={2} />
                </tr>
              </tfoot>
            )}
          </table>
        </div>
      )}
      {moduleVisible('federation') && <ProjectSubRentals project={project} staff />}
      {adding && <CrewAssignmentDialog project={project} members={members.data ?? []} onClose={() => setAdding(false)} />}
    </div>
  )
}
