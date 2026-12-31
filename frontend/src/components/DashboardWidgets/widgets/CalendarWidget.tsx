import { useQuery } from '@tanstack/react-query'
import { useNavigate } from 'react-router-dom'
import { localCalendarDate } from '../../../services/projectReads'
import { projectApi } from '../../../services/api'
import { projectPeriodText } from '../../../utils/berlinTime'
import { dateWords } from '../../../i18n/runtime'

export function CalendarWidget() {
  const navigate = useNavigate()

  // Generate this week's days
  const today = new Date()
  const startOfWeek = new Date(today)
  const dayOfWeek = today.getDay()
  const diff = dayOfWeek === 0 ? -6 : 1 - dayOfWeek // Monday start
  startOfWeek.setDate(today.getDate() + diff)

  const weekDays = Array.from({ length: 7 }, (_, i) => {
    const date = new Date(startOfWeek)
    date.setDate(startOfWeek.getDate() + i)
    return date
  })

  const dayNames = ['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So']

  const from = localCalendarDate(weekDays[0]), to = localCalendarDate(weekDays[6])
  const { data: projects, isFetching, error, refetch } = useQuery({
    queryKey: ['dashboard-upcoming-projects', from, to],
    queryFn: ({ signal }) => projectApi.getCalendar(from, to, signal),
    retry: false,
    staleTime: 1000 * 60 * 10,
  })
  const getProjectsForDay = (date: Date) => (projects || []).filter(p => p.start_date <= localCalendarDate(date) && p.end_date >= localCalendarDate(date))
  const isToday = (date: Date) => localCalendarDate(date) === localCalendarDate(today)

  return (
    <div className="calendar-widget">
      <div className="calendar-widget__week-header">
        <span className="calendar-widget__week-label">
          KW {getWeekNumber(today)} &middot; {startOfWeek.toLocaleDateString(dateWords(), { month: 'long', year: 'numeric' })}
        </span>
      </div>

      {error ? <div role="alert">Kalender nicht geladen. <button onClick={() => void refetch()}>Erneut laden</button></div> : isFetching ? <p role="status">Kalender wird geladen…</p> : <div className="calendar-widget__grid">
        {weekDays.map((date, index) => {
          const dayProjects = getProjectsForDay(date)

          return (
            <div
              key={index}
              className={`calendar-widget__day ${isToday(date) ? 'calendar-widget__day--today' : ''} ${index >= 5 ? 'calendar-widget__day--weekend' : ''}`}
            >
              <div className="calendar-widget__day-header">
                <span className="calendar-widget__day-name">{dayNames[index]}</span>
                <span className="calendar-widget__day-number">{date.getDate()}</span>
              </div>
              <div className="calendar-widget__day-events">
                {dayProjects.slice(0, 2).map((project, pi) => (
                  <div
                    key={pi}
                    className="calendar-widget__event"
                    onClick={() => project.id && navigate(`/projects/${project.id}`)}
                    title={`${project.title}, ${projectPeriodText(project)}`}
                  >
                    {project.title}
                  </div>
                ))}
                {dayProjects.length > 2 && <button onClick={() => navigate('/calendar')}>+{dayProjects.length - 2} weitere</button>}
              </div>
            </div>
          )
        })}
      </div>}

      <button className="widget-link" onClick={() => navigate('/calendar')}>
        Zum Kalender
      </button>
    </div>
  )
}

function getWeekNumber(date: Date): number {
  const d = new Date(Date.UTC(date.getFullYear(), date.getMonth(), date.getDate()))
  const dayNum = d.getUTCDay() || 7
  d.setUTCDate(d.getUTCDate() + 4 - dayNum)
  const yearStart = new Date(Date.UTC(d.getUTCFullYear(), 0, 1))
  return Math.ceil(((d.getTime() - yearStart.getTime()) / 86400000 + 1) / 7)
}
