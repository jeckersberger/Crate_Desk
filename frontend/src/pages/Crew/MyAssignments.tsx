import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { ASSIGNMENT_STATUS, crewApi } from '../../services/crew'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { localCalendarDate } from '../../services/projectReads'
import { usePermissions } from '../../services/roles'
import { timeApi } from '../../services/timeTracking'
import type { CrewAssignment, CrewMember } from '../../types/crew'
import { EntryDialog } from '../TimeTracking/EntryDialog'
import { EntryTable } from '../TimeTracking/EntryTable'
import { TimerCard } from '../TimeTracking/TimerCard'
import { useOwnMember, useProjectNames } from '../TimeTracking/useTimes'
import { assignmentPeriod } from '../TimeTracking/WorkFields'
import { useCrewMutation } from './useCrew'
import '../../styles/modulePage.scss'
import './CrewParts.scss'

function Answer({ assignment }: { assignment: CrewAssignment }) {
  const [message, setMessage] = useState('')
  const answer = useCrewMutation((status: 'accepted' | 'declined') => crewApi.answer(assignment.id, status, message.trim()), 'Antwort gespeichert')
  return (
    <>
      <Input id={`answer-${assignment.id}`} label="Nachricht (optional)" maxLength={2000} value={message} onChange={event => setMessage(event.target.value)} />
      {answer.error && <p role="alert" className="module-alert">{wireError(answer.error)}</p>}
      <div className="module-actions">
        <button type="button" className="btn btn--primary" disabled={answer.isPending} onClick={() => answer.mutate('accepted')}>Zusagen</button>
        <button type="button" className="btn btn--secondary" disabled={answer.isPending} onClick={() => answer.mutate('declined')}>Absagen</button>
      </div>
    </>
  )
}

function AssignmentCard({ assignment, project, canAnswer }: { assignment: CrewAssignment; project: string; canAnswer: boolean }) {
  return (
    <article className="module-card" aria-label={`Einsatz ${project}`}>
      <div className="crew-card-head">
        <h3><Link to={`/projects/${assignment.project_id}`}>{project}</Link></h3>
        <span className={`assignment-status assignment-status--${assignment.status}`}>{ASSIGNMENT_STATUS[assignment.status]}</span>
      </div>
      <p>{assignmentPeriod(assignment)}</p>
      {assignment.place && <p>Ort: {assignment.place}</p>}
      <p className="module-hint">{[assignment.role, assignment.hours_planned > 0 && `${assignment.hours_planned.toLocaleString('de-DE')} Stunden geplant`].filter(Boolean).join(' · ')}</p>
      {assignment.notes && <p className="module-text">{assignment.notes}</p>}
      {assignment.responded_at && <p className="module-hint">Beantwortet am {formatDateTime(assignment.responded_at)}{assignment.response_message && `: ${assignment.response_message}`}</p>}
      {canAnswer && assignment.status === 'planned' && <Answer assignment={assignment} />}
    </article>
  )
}

function OwnTimes({ member, canWrite, canCancel }: { member: CrewMember; canWrite: boolean; canCancel: boolean }) {
  const [adding, setAdding] = useState(false)
  const from = new Date()
  from.setDate(from.getDate() - 30)
  const filter = { member_id: member.id, from: localCalendarDate(from), to: localCalendarDate(new Date()) }
  const entries = useQuery({ queryKey: ['time', 'entries', filter], queryFn: () => timeApi.list(filter), staleTime: 0 })
  return (
    <>
      <div className="module-head">
        <h2>Meine Zeiten der letzten 30 Tage</h2>
        {canWrite && <button type="button" className="btn btn--secondary" onClick={() => setAdding(true)}>Zeit nachtragen</button>}
      </div>
      {entries.error ? <p role="alert" className="module-alert">{wireError(entries.error)}</p> : !entries.data ? <p role="status">Zeiten werden geladen…</p>
        : entries.data.length === 0 ? <p className="module-card">Noch keine Zeiten erfasst.</p> : <EntryTable entries={entries.data} canWrite={canWrite} canCancel={canCancel} />}
      <p className="module-hint">Ältere Zeiten, Summen und den CSV-Export gibt es unter <Link to="/time-tracking">Zeiterfassung</Link>.</p>
      {adding && <EntryDialog memberId={member.id} onClose={() => setAdding(false)} />}
    </>
  )
}

function MyAssignments() {
  const { manage, write } = usePermissions()
  const own = useOwnMember()
  const assignments = useQuery({ queryKey: ['crew', 'my-assignments'], queryFn: crewApi.myAssignments, enabled: !!own.data, staleTime: 0 })
  const projectName = useProjectNames((assignments.data ?? []).map(entry => entry.project_id))
  const today = localCalendarDate(new Date())
  const rows = [...assignments.data ?? []].sort((a, b) => a.start_date.localeCompare(b.start_date))
  const upcoming = rows.filter(row => ['planned', 'confirmed', 'active'].includes(row.status) && (row.end_date || row.start_date || today) >= today)
  const past = rows.filter(row => !upcoming.includes(row)).reverse()
  const cards = (list: CrewAssignment[]) => (
    <div className="module-cards">
      {list.map(row => <AssignmentCard key={row.id} assignment={row} project={projectName(row.project_id)} canAnswer={write && own.data?.is_active === true} />)}
    </div>
  )
  return (
    <div className="module-ui">
      <header className="module-head">
        <div><h1>Meine Einsätze</h1><p className="module-hint">Eigene Einsätze beantworten und eigene Arbeitszeit erfassen</p></div>
      </header>
      {own.error ? (
        <p role="alert" className="module-alert">{wireError(own.error)} <button type="button" className="btn btn--secondary btn--sm" onClick={() => { void own.refetch() }}>Erneut laden</button></p>
      ) : own.data === undefined ? <p role="status">Einsätze werden geladen…</p> : own.data === null ? (
        <p className="module-card">Diesem Benutzerkonto ist kein Crew-Mitglied zugeordnet. Ein Administrator kann das Konto auf der Crew-Seite der Person verknüpfen.</p>
      ) : (
        <>
          <TimerCard memberId={own.data.id} title="Meine Zeiterfassung" canWrite={write} inactive={!own.data.is_active} />
          <h2>Anstehende Einsätze</h2>
          {assignments.error ? <p role="alert" className="module-alert">{wireError(assignments.error)}</p> : !assignments.data ? <p role="status">Einsätze werden geladen…</p>
            : upcoming.length === 0 ? <p className="module-card">Keine anstehenden Einsätze.</p> : cards(upcoming)}
          {past.length > 0 && <details className="crew-past"><summary>Vergangene und abgesagte Einsätze ({past.length})</summary>{cards(past)}</details>}
          <OwnTimes member={own.data} canWrite={write} canCancel={manage} />
        </>
      )}
    </div>
  )
}

export default MyAssignments
