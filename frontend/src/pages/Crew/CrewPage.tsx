import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { crewApi, dayState, roleLabel, type DayStatus } from '../../services/crew'
import { wireError } from '../../services/moduleWire'
import { localCalendarDate } from '../../services/projectReads'
import { usePermissions } from '../../services/roles'
import { useMembers } from '../TimeTracking/useTimes'
import './Crew.scss'

const STATUS: Record<DayStatus, { label: string; color: string }> = {
  available: { label: 'Verfügbar', color: 'var(--color-success-text)' },
  busy: { label: 'Im Einsatz', color: 'var(--color-primary-text)' },
  planned: { label: 'Eingeplant', color: 'var(--color-warning-text)' },
  absent: { label: 'Abwesend', color: 'var(--color-danger-text)' },
  inactive: { label: 'Stillgelegt', color: 'var(--color-text-secondary)' },
}

function CrewPage() {
  const navigate = useNavigate()
  const { manage } = usePermissions()
  const [role, setRole] = useState('')
  const [status, setStatus] = useState<DayStatus | ''>('')
  const [search, setSearch] = useState('')
  const today = localCalendarDate(new Date())

  const members = useMembers()
  const absences = useQuery({ queryKey: ['crew', 'absences', { start: today, end: today }], queryFn: () => crewApi.listAbsences({ start: today, end: today }) })
  const assignments = useQuery({ queryKey: ['crew', 'assignments', { from: today, to: today }], queryFn: () => crewApi.listAssignments({ from: today, to: today }) })
  const error = members.error ?? absences.error ?? assignments.error
  const ready = !!members.data && !!absences.data && !!assignments.data
  const rows = ready ? members.data.map(member => ({ member, state: dayState(member, today, absences.data, assignments.data) })) : []
  const count = (wanted: DayStatus) => rows.filter(row => row.state.status === wanted).length
  const term = search.trim().toLocaleLowerCase()
  const visible = rows.filter(({ member, state }) =>
    (!role || roleLabel(member.role) === role) && (!status || state.status === status)
    && (!term || [member.name, member.email, member.phone, ...member.skills].some(text => text.toLocaleLowerCase().includes(term))))
  const roles = [...new Set(rows.map(({ member }) => roleLabel(member.role)))].sort((a, b) => a.localeCompare(b, 'de'))

  return (
    <div className="crew-page">
      <div className="page-header">
        <div>
          <h1 className="page-title">Crew</h1>
          <p className="page-subtitle">Mitarbeiter und Freelancer mit ihrer Verfügbarkeit heute</p>
        </div>
        <div className="crew-links">
          <Link className="btn btn--secondary" to="/my-assignments">Meine Einsätze</Link>
          <Link className="btn btn--secondary" to="/crew/availability">Verfügbarkeiten</Link>
          {manage && <Link className="btn btn--primary" to="/crew/new">Neuer Mitarbeiter</Link>}
        </div>
      </div>

      {error ? (
        <div className="empty-state" role="alert">
          <h3 className="empty-state__title">Daten konnten nicht geladen werden</h3>
          <p className="empty-state__description">{wireError(error)}</p>
          <button type="button" className="btn btn--secondary" onClick={() => { void members.refetch(); void absences.refetch(); void assignments.refetch() }}>Erneut laden</button>
        </div>
      ) : !ready ? <div role="status" aria-label="Crew wird geladen"><SkeletonTable rows={5} columns={5} /></div> : rows.length === 0 ? (
        <div className="empty-state">
          <h3 className="empty-state__title">Noch keine Mitarbeiter</h3>
          <p className="empty-state__description">{manage ? 'Lege das erste Crew-Mitglied an, zum Beispiel Techniker, Fahrer oder Freelancer.' : 'Administratoren und Manager können Crew-Mitglieder anlegen.'}</p>
        </div>
      ) : (
        <>
          <div className="stats-grid">
            {(['available', 'planned', 'busy', 'absent'] as const).map(key => (
              <div key={key} className="stat-card">
                <div className="stat-card__label">{STATUS[key].label}</div>
                <div className="stat-card__value" style={{ color: STATUS[key].color }}>{count(key)}</div>
              </div>
            ))}
          </div>

          <div className="filters">
            <div className="filter-group crew-search">
              <input type="search" className="filter-select" aria-label="Mitarbeiter suchen" placeholder="Name, Kontakt oder Fähigkeit suchen" value={search} onChange={event => setSearch(event.target.value)} />
            </div>
            <div className="filter-group">
              <label htmlFor="role-filter" className="filter-label">Rolle</label>
              <select id="role-filter" className="filter-select" value={role} onChange={event => setRole(event.target.value)}>
                <option value="">Alle Rollen</option>
                {roles.map(label => <option key={label} value={label}>{label}</option>)}
              </select>
            </div>
            <div className="filter-group">
              <label htmlFor="availability-filter" className="filter-label">Heute</label>
              <select id="availability-filter" className="filter-select" value={status} onChange={event => setStatus(event.target.value as DayStatus | '')}>
                <option value="">Alle</option>
                {(Object.keys(STATUS) as DayStatus[]).map(key => <option key={key} value={key}>{STATUS[key].label}</option>)}
              </select>
            </div>
          </div>

          {visible.length === 0 ? (
            <div className="empty-state">
              <h3 className="empty-state__title">Keine Mitarbeiter gefunden</h3>
              <p className="empty-state__description">Andere Filter oder Suchbegriffe versuchen.</p>
            </div>
          ) : (
            <div className="crew-table-wrapper">
              <table className="crew-table">
                <thead><tr><th>Name</th><th>Rolle</th><th>Heute</th><th>Telefon</th><th>E-Mail</th><th>Fähigkeiten</th></tr></thead>
                <tbody>
                  {visible.map(({ member, state }) => (
                    <tr key={member.id} className="crew-table__row" onClick={() => navigate(`/crew/${member.id}`)}>
                      <td>
                        <div className="crew-table__name-cell">
                          <div className="crew-table__avatar" aria-hidden="true">{`${member.first_name[0] ?? ''}${member.last_name[0] ?? ''}`.toUpperCase()}</div>
                          <Link className="crew-table__name" to={`/crew/${member.id}`} onClick={event => event.stopPropagation()}>{member.name}</Link>
                        </div>
                      </td>
                      <td><span className="role-tag">{roleLabel(member.role)}</span></td>
                      <td>
                        <span className="availability-badge-inline" style={{ '--badge-color': STATUS[state.status].color } as React.CSSProperties}>
                          <span className="availability-dot" />{state.label}
                        </span>
                      </td>
                      <td className="crew-table__contact">{member.phone || '–'}</td>
                      <td className="crew-table__contact">{member.email || '–'}</td>
                      <td>
                        <div className="skill-tags">
                          {member.skills.slice(0, 3).map(skill => <span key={skill} className="skill-tag">{skill}</span>)}
                          {member.skills.length > 3 && <span className="skill-tag skill-tag--more">+{member.skills.length - 3}</span>}
                          {member.skills.length === 0 && '–'}
                        </div>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </div>
  )
}

export default CrewPage
