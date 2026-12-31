import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { ABSENCE_TYPES, covers, crewApi, dayState, roleLabel } from '../../services/crew'
import { wireError } from '../../services/moduleWire'
import { localCalendarDate } from '../../services/projectReads'
import { usePermissions } from '../../services/roles'
import type { Absence, CrewAssignment, CrewMember } from '../../types/crew'
import { useMembers } from '../TimeTracking/useTimes'
import { AbsenceRemoval, NewAbsenceDialog } from './AbsenceDialog'
import { monthGrid, weekOf } from './availabilityDates'
import { dateWords } from '../../i18n/runtime'
import '../../styles/modulePage.scss'
import './AvailabilityCalendar.scss'

type View = 'week' | 'month'
type Dialog = { kind: 'new'; memberId: string; day: string } | { kind: 'remove'; absence: Absence; name: string }

const weekday = new Intl.DateTimeFormat(dateWords(), { weekday: 'short' })
const longDay = new Intl.DateTimeFormat(dateWords(), { weekday: 'long', day: 'numeric', month: 'long', year: 'numeric' })
const shortDay = new Intl.DateTimeFormat('de-DE', { day: '2-digit', month: '2-digit', year: 'numeric' })
const monthName = new Intl.DateTimeFormat(dateWords(), { month: 'long', year: 'numeric' })

interface CellProps {
  member: CrewMember
  date: Date
  view: View
  outside: boolean
  absences: Absence[]
  assignments: CrewAssignment[]
  /** Nur Administratoren und Manager ändern Abwesenheiten. */
  onOpen?: (dialog: Dialog) => void
}

function Cell({ member, date, view, outside, absences, assignments, onOpen }: CellProps) {
  const day = localCalendarDate(date), state = dayState(member, day, absences, assignments)
  const absence = absences.find(entry => entry.crew_member_id === member.id && covers(entry, day))
  const booked = assignments.some(entry => entry.crew_member_id === member.id && entry.status !== 'cancelled' && covers(entry, day))
  const clash = !!absence && booked
  const label = clash ? `${state.label}, trotzdem eingeplant` : state.label
  const className = ['availability__cell', `availability__cell--${state.status}`, outside && 'availability__cell--other', clash && 'availability__cell--clash',
    day === localCalendarDate(new Date()) && 'availability__cell--today'].filter(Boolean).join(' ')
  const content = view === 'month' ? date.getDate() : state.status === 'available' ? '' : label
  const description = `${member.name}, ${longDay.format(date)}: ${label}`
  if (!onOpen || (!member.is_active && !absence)) return <div className={className} role="img" title={description} aria-label={description}>{content}</div>
  return (
    <button type="button" className={className} title={description} aria-label={description}
      onClick={() => onOpen(absence ? { kind: 'remove', absence, name: member.name } : { kind: 'new', memberId: member.id, day })}>
      {content}
    </button>
  )
}

function AvailabilityCalendarPage() {
  const { manage } = usePermissions()
  const [view, setView] = useState<View>('week')
  const [current, setCurrent] = useState(() => new Date())
  const [dialog, setDialog] = useState<Dialog | null>(null)

  const dates = view === 'week' ? weekOf(current) : monthGrid(current)
  const range = { start: localCalendarDate(dates[0]), end: localCalendarDate(dates[dates.length - 1]) }
  const members = useMembers()
  const absences = useQuery({ queryKey: ['crew', 'absences', range], queryFn: () => crewApi.listAbsences(range), staleTime: 0 })
  const assignments = useQuery({
    queryKey: ['crew', 'assignments', { from: range.start, to: range.end }], queryFn: () => crewApi.listAssignments({ from: range.start, to: range.end }), staleTime: 0,
  })
  const error = members.error ?? absences.error ?? assignments.error

  // Der erste Tag des Monats vermeidet Sprünge, etwa vom 31. Januar in den März.
  const move = (step: number) => setCurrent(view === 'week'
    ? new Date(current.getFullYear(), current.getMonth(), current.getDate() + 7 * step) : new Date(current.getFullYear(), current.getMonth() + step, 1))
  const cell = (member: CrewMember, date: Date) => (
    <Cell key={date.getTime()} member={member} date={date} view={view} outside={view === 'month' && date.getMonth() !== current.getMonth()}
      absences={absences.data ?? []} assignments={assignments.data ?? []} onOpen={manage ? setDialog : undefined} />
  )

  return (
    <div className="module-ui availability">
      <header className="module-head">
        <div>
          <h1>Verfügbarkeit der Crew</h1>
          <p className="module-hint">{manage ? 'Abwesenheiten eintragen und Einsätze im Blick behalten. Ein Klick auf einen Tag trägt eine Abwesenheit ein oder entfernt sie.' : 'Abwesenheiten und Einsätze der Crew'}</p>
        </div>
        {manage && !!members.data?.length && (
          <button type="button" className="btn btn--primary" onClick={() => setDialog({ kind: 'new', memberId: '', day: localCalendarDate(new Date()) })}>Abwesenheit eintragen</button>
        )}
      </header>

      <div className="availability__bar">
        <div className="availability__nav">
          <button type="button" className="btn btn--secondary btn--sm" aria-label={view === 'week' ? 'Vorige Woche' : 'Voriger Monat'} onClick={() => move(-1)}>‹</button>
          <button type="button" className="btn btn--secondary btn--sm" onClick={() => setCurrent(new Date())}>Heute</button>
          <button type="button" className="btn btn--secondary btn--sm" aria-label={view === 'week' ? 'Nächste Woche' : 'Nächster Monat'} onClick={() => move(1)}>›</button>
          <strong aria-live="polite">{view === 'week' ? `${shortDay.format(dates[0])} – ${shortDay.format(dates[6])}` : monthName.format(current)}</strong>
        </div>
        <div className="availability__nav" role="group" aria-label="Ansicht">
          {(['week', 'month'] as const).map(key => (
            <button key={key} type="button" aria-pressed={view === key} className={`btn btn--sm ${view === key ? 'btn--primary' : 'btn--secondary'}`} onClick={() => setView(key)}>{key === 'week' ? 'Woche' : 'Monat'}</button>
          ))}
        </div>
      </div>
      <div className="availability__legend" aria-label="Legende">
        <span style={{ '--tone': 'var(--absent)' } as React.CSSProperties}>{manage ? `Abwesend (${Object.values(ABSENCE_TYPES).join(', ')})` : 'Nicht verfügbar'}</span>
        <span style={{ '--tone': 'var(--busy)' } as React.CSSProperties}>Im Einsatz</span>
        <span style={{ '--tone': 'var(--planned)' } as React.CSSProperties}>Eingeplant, noch nicht bestätigt</span>
      </div>

      {error ? (
        <p role="alert" className="module-alert">{wireError(error)}{' '}
          <button type="button" className="btn btn--secondary btn--sm" onClick={() => { void members.refetch(); void absences.refetch(); void assignments.refetch() }}>Erneut laden</button>
        </p>
      ) : !members.data || !absences.data || !assignments.data ? <div role="status" aria-label="Verfügbarkeit wird geladen"><SkeletonTable rows={5} columns={8} /></div>
        : members.data.length === 0 ? <p className="module-card">Es gibt noch keine Crew-Mitglieder. {manage && <Link to="/crew/new">Mitarbeiter anlegen</Link>}</p>
          : view === 'week' ? (
            <div className="module-table-wrap">
              <table className="module-table availability__week">
                <thead><tr><th>Person</th>{dates.map(date => <th key={date.getTime()}>{weekday.format(date)} {date.getDate()}.</th>)}</tr></thead>
                <tbody>
                  {members.data.map(member => (
                    <tr key={member.id}>
                      <td><Link to={`/crew/${member.id}`}>{member.name}</Link><small>{roleLabel(member.role)}</small></td>
                      {dates.map(date => <td key={date.getTime()}>{cell(member, date)}</td>)}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          ) : (
            <div className="module-cards">
              {members.data.map(member => (
                <section key={member.id} className="module-card" aria-label={member.name}>
                  <h3><Link to={`/crew/${member.id}`}>{member.name}</Link></h3>
                  <div className="availability__month">
                    {dates.slice(0, 7).map(date => <strong key={date.getTime()}>{weekday.format(date)}</strong>)}
                    {dates.map(date => cell(member, date))}
                  </div>
                </section>
              ))}
            </div>
          )}

      {dialog?.kind === 'new' && <NewAbsenceDialog members={(members.data ?? []).filter(member => member.is_active)} memberId={dialog.memberId} day={dialog.day} onClose={() => setDialog(null)} />}
      {dialog?.kind === 'remove' && <AbsenceRemoval absence={dialog.absence} name={dialog.name} onClose={() => setDialog(null)} />}
    </div>
  )
}

export default AvailabilityCalendarPage
