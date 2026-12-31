import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { crewApi, dayState, formatCents, roleLabel, type DayStatus } from '../../services/crew'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { localCalendarDate } from '../../services/projectReads'
import { usePermissions } from '../../services/roles'
import { formatDay, formatMinutes, formatSpan, timeApi } from '../../services/timeTracking'
import { useAuthStore } from '../../stores/authStore'
import type { CrewAssignment, CrewMember, CrewMemberInput } from '../../types/crew'
import { TimerCard } from '../TimeTracking/TimerCard'
import { useProjectNames } from '../TimeTracking/useTimes'
import { assignmentPeriod } from '../TimeTracking/WorkFields'
import { AssignmentStatusControl } from './AssignmentStatusControl'
import { weekOf } from './availabilityDates'
import { CrewAccount } from './CrewAccount'
import { MemberForm } from './MemberForm'
import { Qualifications } from './Qualifications'
import { useCrewMutation } from './useCrew'
import { dateWords } from '../../i18n/runtime'
import './Crew.scss'

const COLORS: Record<DayStatus, string> = {
  available: 'var(--color-success-text)', busy: 'var(--color-primary-text)', planned: 'var(--color-warning-text)', absent: 'var(--color-danger-text)', inactive: 'var(--color-text-secondary)',
}
const weekday = new Intl.DateTimeFormat(dateWords(), { weekday: 'short' })

function Week({ member, assignments }: { member: CrewMember; assignments: CrewAssignment[] }) {
  const days = weekOf(new Date()), range = { start: localCalendarDate(days[0]), end: localCalendarDate(days[6]), crew_member_id: member.id }
  const absences = useQuery({ queryKey: ['crew', 'absences', range], queryFn: () => crewApi.listAbsences(range) })
  return (
    <section className="detail-card" aria-label="Diese Woche">
      <h2 className="detail-card__title">Diese Woche</h2>
      {absences.error ? <p role="alert" className="form-error">{wireError(absences.error)}</p> : !absences.data ? <p role="status">Verfügbarkeit wird geladen…</p> : (
        <div className="week-calendar">
          {days.map(date => {
            const state = dayState(member, localCalendarDate(date), absences.data, assignments)
            return (
              <div key={date.getTime()} className="week-calendar__day" style={{ color: COLORS[state.status], borderColor: 'var(--color-border)' }}>
                <span className="week-calendar__day-name">{weekday.format(date)} {date.getDate()}.</span>
                <span className="week-calendar__day-status">{state.label}</span>
              </div>
            )
          })}
        </div>
      )}
    </section>
  )
}

function Assignments({ query }: { query: { data?: CrewAssignment[]; error: Error | null } }) {
  const open = (query.data ?? []).filter(entry => ['planned', 'confirmed', 'active'].includes(entry.status)).sort((a, b) => a.start_date.localeCompare(b.start_date))
  const projectName = useProjectNames(open.map(entry => entry.project_id))
  return (
    <section className="detail-card" aria-label="Aktuelle und kommende Einsätze">
      <h2 className="detail-card__title">Aktuelle und kommende Einsätze</h2>
      {query.error ? <p role="alert" className="form-error">{wireError(query.error)}</p> : !query.data ? <p role="status">Einsätze werden geladen…</p> : (
        <div className="assignments-list">
          {open.length === 0 && <p className="assignments-list__empty">Keine offenen Einsätze</p>}
          {open.map(entry => (
            <div key={entry.id} className="assignment-item">
              <h4 className="assignment-item__title">{projectName(entry.project_id)}</h4>
              <p className="assignment-item__dates">{[assignmentPeriod(entry), entry.role, entry.place].filter(Boolean).join(' · ')}</p>
              <AssignmentStatusControl assignment={entry} label={projectName(entry.project_id)} />
              {entry.responded_at && <p className="assignment-item__dates">Antwort vom {formatDateTime(entry.responded_at)}{entry.response_message && `: ${entry.response_message}`}</p>}
            </div>
          ))}
        </div>
      )}
    </section>
  )
}

function RecentTimes({ memberId }: { memberId: string }) {
  const from = new Date()
  from.setDate(from.getDate() - 30)
  const filter = { member_id: memberId, from: localCalendarDate(from), to: localCalendarDate(new Date()) }
  const entries = useQuery({ queryKey: ['time', 'entries', filter], queryFn: () => timeApi.list(filter), staleTime: 0 })
  const shown = (entries.data ?? []).filter(entry => entry.status !== 'cancelled').slice(0, 8)
  const projectName = useProjectNames(shown.map(entry => entry.project_id))
  return (
    <section className="detail-card" aria-label="Zeiten der letzten 30 Tage">
      <h2 className="detail-card__title">Zeiten der letzten 30 Tage</h2>
      {entries.error ? <p role="alert" className="form-error">{wireError(entries.error)}</p> : !entries.data ? <p role="status">Zeiten werden geladen…</p> : (
        <ul className="crew-times">
          {shown.length === 0 && <li>Keine Zeiten erfasst</li>}
          {shown.map(entry => (
            <li key={entry.id}>
              <strong>{entry.duration_minutes === null ? 'Läuft' : formatMinutes(entry.duration_minutes)}</strong>
              <span>{[projectName(entry.project_id), entry.activity].filter(Boolean).join(' · ')}</span>
              <small>{formatDay(entry.check_in_time)}, {formatSpan(entry)}</small>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function CrewDetail() {
  const { id = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const { admin, manage, write } = usePermissions()
  const userId = useAuthStore(state => state.user?.id)
  const [editing, setEditing] = useState(false)
  const [deleting, setDeleting] = useState(false)
  const query = useQuery({ queryKey: ['crew', 'member', id], queryFn: () => crewApi.getMember(id) })
  const assignments = useQuery({ queryKey: ['crew', 'assignments', { member: id }], queryFn: () => crewApi.listAssignments({ crew_member_id: id }) })
  const save = useCrewMutation((input: CrewMemberInput & { is_active: boolean }) => crewApi.updateMember(id, input), 'Crew-Mitglied gespeichert', () => setEditing(false))
  const remove = useCrewMutation(() => crewApi.deleteMember(id), 'Crew-Mitglied gelöscht', () => navigate('/crew'))
  const back = <button type="button" className="btn btn--sm btn--secondary crew-back" onClick={() => navigate('/crew')}>Zurück zur Crew</button>

  const member = query.data
  if (!member) {
    return (
      <div className="crew-detail-page">
        <div>{back}</div>
        {query.error ? (
          <div className="empty-state" role="alert">
            <h1 className="empty-state__title">Crew-Mitglied konnte nicht geladen werden</h1>
            <p className="empty-state__description">{wireError(query.error)}</p>
            <button type="button" className="btn btn--secondary" onClick={() => { void query.refetch() }}>Erneut laden</button>
          </div>
        ) : <p role="status">Crew-Mitglied wird geladen…</p>}
      </div>
    )
  }

  // Fremde Arbeitszeiten zeigt der Dienst nur Administratoren und Managern.
  const own = !!member.user_id && member.user_id === userId
  const facts: [string, React.ReactNode][] = [
    ['E-Mail', member.email ? <a href={`mailto:${member.email}`}>{member.email}</a> : '–'],
    ['Telefon', member.phone ? <a href={`tel:${member.phone}`}>{member.phone}</a> : '–'],
    ['Rolle', <span className="role-tag" key="role">{roleLabel(member.role)}</span>],
    ...(manage ? [['Stundensatz', member.hourly_rate_cents ? `${formatCents(member.hourly_rate_cents)} je Stunde` : 'Nicht erfasst'] as [string, React.ReactNode]] : []),
    ['Fähigkeiten', member.skills.length ? <span className="skill-tags" key="skills">{member.skills.map(skill => <span key={skill} className="skill-tag">{skill}</span>)}</span> : '–'],
    ['Angelegt am', formatDateTime(member.created_at)],
    ...(manage && member.notes ? [['Notizen', member.notes] as [string, React.ReactNode]] : []),
  ]
  return (
    <div className="crew-detail-page">
      <div className="page-header">
        <div>
          {back}
          <h1 className="page-title">{member.name}</h1>
          <p className="page-subtitle">{roleLabel(member.role)}{!member.is_active && ' · Stillgelegt'}</p>
        </div>
        <div className="crew-links">
          {manage && <button type="button" className="btn btn--primary" onClick={() => { save.reset(); setEditing(true) }}>Bearbeiten</button>}
          {admin && <button type="button" className="btn btn--secondary" onClick={() => { remove.reset(); setDeleting(true) }}>Löschen</button>}
        </div>
      </div>
      {remove.error && <p role="alert" className="form-error">{wireError(remove.error)}</p>}

      <div className="detail-grid">
        <div className="detail-column">
          <section className="detail-card" aria-label="Persönliche Informationen">
            <h2 className="detail-card__title">Persönliche Informationen</h2>
            <dl className="detail-card__content">
              {facts.map(([label, value]) => (
                <div key={label} className="detail-card__row"><dt className="detail-card__row-label">{label}</dt><dd className="detail-card__row-value">{value}</dd></div>
              ))}
            </dl>
          </section>
          <Qualifications memberId={member.id} canManage={manage} />
          <Assignments query={assignments} />
          {assignments.data && <Week member={member} assignments={assignments.data} />}
        </div>
        <div className="detail-sidebar">
          <CrewAccount memberId={member.id} />
          {(manage || own) && (
            <>
              <TimerCard memberId={member.id} canWrite={manage || write} inactive={!member.is_active} />
              <RecentTimes memberId={member.id} />
            </>
          )}
        </div>
      </div>

      <Modal isOpen={editing} onClose={() => setEditing(false)} title={`${member.name} bearbeiten`} size="lg">
        <MemberForm member={member} busy={save.isPending} error={save.error} submitLabel="Speichern" onSubmit={input => save.mutate(input)} onCancel={() => setEditing(false)} />
      </Modal>
      <ConfirmationDialog isOpen={deleting} title="Crew-Mitglied löschen" confirmLabel="Endgültig löschen" danger busy={remove.isPending} onClose={() => setDeleting(false)}
        onConfirm={() => remove.mutate(undefined, { onSettled: () => setDeleting(false) })}>
        {member.name} wird endgültig gelöscht. Wer schon Einsätze oder Arbeitszeiten hat, lässt sich nur stilllegen: „Bearbeiten“, dann „Aktiv und einplanbar“ abwählen.
      </ConfirmationDialog>
    </div>
  )
}

export default CrewDetail
