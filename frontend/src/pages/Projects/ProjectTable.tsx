import { Link } from 'react-router-dom'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import type { ProjectView } from '../../services/projectReads'
import type { Project } from '../../types/project'
import { berlinToday, dateHint, firstDay, PROJECT_GROUP_LABELS, projectGroup, weekdayText } from './projectDates'

interface Props { projects: Project[]; view: ProjectView; clientName: (project: Project) => string }

const euro = (amount?: number | null) => amount ? amount.toLocaleString('de-DE', { style: 'currency', currency: 'EUR' }) : '—'

function ProjectRow({ project, view, today, client }: { project: Project; view: ProjectView; today: string; client: string }) {
  const hint = dateHint(project, view, today)
  const start = weekdayText(project.start_date, project.start_at), end = weekdayText(project.end_date, project.end_at)
  const details = [project.project_number, project.venue_name || project.venue_address].filter(Boolean).join(' · ')
  return (
    <tr className="projectRow">
      <td className={`projectRow__date ${start === '—' ? 'isEmpty' : ''}`}>
        {start}{end !== start && end !== '—' && <> – {end}</>}
        {hint && <small>{hint}</small>}
      </td>
      <td className="projectRow__name"><Link to={`/projects/${project.id}`}>{project.name}</Link>{details && <small>{details}</small>}</td>
      <td className={`projectRow__client ${client ? '' : 'isEmpty'}`}>{client || '—'}</td>
      <td className="projectRow__status"><StatusBadge status={project.status} /></td>
      <td className="projectRow__budget is-number">{euro(project.budget)}</td>
    </tr>
  )
}

/** Projekte einer Ansicht. Die aktuellen sind nach Nähe des Termins gegliedert. */
export function ProjectTable({ projects, view, clientName }: Props) {
  const today = berlinToday()
  const groups: { key: string; label: string; rows: Project[] }[] = []
  for (const project of projects) {
    const key = view === 'current' ? projectGroup(project, today) : view
    if (groups[groups.length - 1]?.key !== key) groups.push({ key, label: view === 'current' ? PROJECT_GROUP_LABELS[projectGroup(project, today)] : '', rows: [] })
    groups[groups.length - 1].rows.push(project)
  }
  return (
    <div className="module-table-wrap">
      <table className="module-table projectTable" aria-label="Projekte">
        <thead><tr><th>Zeitraum</th><th>Projekt</th><th>Kunde</th><th>Status</th><th className="is-number">Budget</th></tr></thead>
        {groups.map(group => (
          <tbody key={group.key + firstDay(group.rows[0]) + group.rows[0].id}>
            {group.label && <tr className="projectGroup"><th colSpan={5} scope="rowgroup">{group.label}</th></tr>}
            {group.rows.map(project => <ProjectRow key={project.id} project={project} view={view} today={today} client={clientName(project)} />)}
          </tbody>
        ))}
      </table>
    </div>
  )
}
