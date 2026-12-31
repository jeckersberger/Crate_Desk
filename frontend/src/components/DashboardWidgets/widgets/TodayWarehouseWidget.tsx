import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { projectApi } from '../../../services/api'
import { localCalendarDate } from '../../../services/projectReads'
import { projectPeriodText } from '../../../utils/berlinTime'
import { projectStatusLabel } from '../../../utils/statusLabels'
import { WidgetData } from '../WidgetData'

const INACTIVE = ['cancelled', 'archived']

export function TodayWarehouseWidget() {
  const today = localCalendarDate(new Date())
  const query = useQuery({
    queryKey: ['overview', 'today', today],
    queryFn: async ({ signal }) => (await projectApi.getCalendar(today, today, signal))
      .filter(project => !INACTIVE.includes(project.status) && (project.start_date === today || project.end_date === today)),
    staleTime: 5 * 60_000,
  })
  const kind = (project: { start_date: string; end_date: string }) => project.start_date === project.end_date ? 'Ausgabe und Rücknahme' : project.start_date === today ? 'Ausgabe' : 'Rücknahme'
  return (
    <WidgetData query={query} failed="Heutige Projekte konnten nicht geladen werden" empty={projects => projects.length === 0 && 'Heute beginnt oder endet kein Projekt.'}>
      {projects => (
        <div className="widget-list">
          {projects.map(project => (
            <Link key={project.id} to={`/projects/${project.id}`} className="widget-list__item widget-list__item--clickable">
              <div className="widget-list__content">
                <p className="widget-list__title">{project.title}</p>
                <p className="widget-list__meta">{kind(project)} · {projectPeriodText(project, ' bis ')}</p>
              </div>
              <span className={`widget-list__badge widget-list__badge--${project.status}`}>{projectStatusLabel(project.status)}</span>
            </Link>
          ))}
          <Link className="widget-link" to="/warehouse">Zum Lager</Link>
        </div>
      )}
    </WidgetData>
  )
}
