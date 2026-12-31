import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { CalendarDays, ChevronLeft, ChevronRight } from 'lucide-react'
import EmptyState from '../../components/EmptyState/EmptyState'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { projectApi } from '../../services/api'
import { crewApi } from '../../services/crew'
import { localCalendarDate, type ProjectCalendarEvent } from '../../services/projectReads'
import { usePermissions } from '../../services/roles'
import { tasksApi } from '../../services/tasks'
import { useModuleVisible } from '../../stores/moduleStore'
import type { CrewAssignment } from '../../types/crew'
import type { Task } from '../../types/task'
import { useCustomers } from '../Projects/useCustomers'
import { useMembers, useOwnMember, useProjectNames } from '../TimeTracking/useTimes'
import { projectPeriodText } from '../../utils/berlinTime'
import { useNarrow } from '../../utils/useNarrow'
import { dateWords } from '../../i18n/runtime'
import { dayItems, monthDays, projectColor, type CalendarItem, type Layer } from './calendarItems'
import '../../styles/modulePage.scss'
import './Calendar.scss'

const WEEKDAYS = ['Mo', 'Di', 'Mi', 'Do', 'Fr', 'Sa', 'So']
const LAYERS: Record<Layer, string> = { projects: 'Projekte', crew: 'Einsätze', tasks: 'Aufgaben' }
const SHOWN = 3
const longDay = new Intl.DateTimeFormat(dateWords(), { day: 'numeric', month: 'long' })

async function dueTasks(from: string, to: string): Promise<Task[]> {
  const tasks: Task[] = []
  for (let page = 1; ; page++) {
    const { items, total } = await tasksApi.list({ view: 'open', from, to, page, per_page: 100 })
    tasks.push(...items)
    if (tasks.length >= total || !items.length) return tasks
  }
}

/** Einsätze eines Monats: die Disposition sieht alle, alle anderen ihre eigenen. */
function useAssignments(from: string, to: string, enabled: boolean) {
  const { manage } = usePermissions()
  const own = useOwnMember(), members = useMembers(enabled && manage)
  const all = useQuery({ queryKey: ['crew', 'assignments', { from, to }], queryFn: () => crewApi.listAssignments({ from, to }), enabled: enabled && manage })
  const mine = useQuery({ queryKey: ['crew', 'my-assignments'], queryFn: crewApi.myAssignments, enabled: enabled && !manage && !!own.data })
  const inside = (entry: CrewAssignment) => !!entry.start_date && entry.start_date <= to && (entry.end_date || entry.start_date) >= from
  const names = new Map((manage ? members.data ?? [] : own.data ? [own.data] : []).map(member => [member.id, member.name]))
  return {
    rows: enabled ? (manage ? all.data ?? [] : mine.data ?? []).filter(inside) : [],
    memberName: (id: string) => names.get(id) ?? '', failed: enabled && !!(manage ? all.error ?? members.error : own.error ?? mine.error),
  }
}

function Entry({ item }: { item: CalendarItem }) {
  return <Link to={item.to} className={item.layer === 'projects' ? 'projectBar' : `projectBar projectBar--${item.layer}`} style={item.color ? { backgroundColor: item.color } : undefined} title={item.title}>{item.text}</Link>
}

/** Handy: ein Tag als antippbares Feld mit einem Punkt je Eintrag, höchstens vier. */
function DayPick({ day, items, picked, onPick }: { day: string; items: CalendarItem[]; picked: boolean; onPick: () => void }) {
  const label = longDay.format(new Date(`${day}T12:00`))
  return (
    <button type="button" className="dayPick" aria-pressed={picked} aria-label={items.length ? `${label}, ${items.length} Einträge` : label} onClick={onPick}>
      <span className="dayNumber">{Number(day.slice(8))}</span>
      <span className="dayDots">{items.slice(0, 4).map(item => <span key={item.key} className={`dayDot dayDot--${item.layer}`} style={item.color ? { backgroundColor: item.color } : undefined} />)}</span>
    </button>
  )
}

function Day({ day, items }: { day: string; items: CalendarItem[] }) {
  const [open, setOpen] = useState(false), rest = items.length - SHOWN
  return (
    <>
      <span className="dayNumber">{Number(day.slice(8))}</span>
      <div className="dayProjects">
        {(open ? items : items.slice(0, SHOWN)).map(item => <Entry key={item.key} item={item} />)}
        {rest > 0 && <button type="button" className="moreIndicator" aria-expanded={open} aria-label={open ? `Weniger am ${longDay.format(new Date(`${day}T12:00`))} zeigen` : `${rest} weitere am ${longDay.format(new Date(`${day}T12:00`))} zeigen`}
          onClick={() => setOpen(!open)}>{open ? 'weniger' : `+${rest} weitere`}</button>}
      </div>
    </>
  )
}

function CalendarPage() {
  const navigate = useNavigate(), visible = useModuleVisible()
  const [currentDate, setCurrentDate] = useState(new Date()), [hidden, setHidden] = useState<Layer[]>([])
  const narrow = useNarrow(), [picked, setPicked] = useState('')
  const year = currentDate.getFullYear(), month = currentDate.getMonth()
  const from = localCalendarDate(new Date(year, month, 1)), to = localCalendarDate(new Date(year, month + 1, 0))

  const { data, isFetching, error, refetch } = useQuery({
    queryKey: ['projects-calendar', from, to],
    queryFn: ({ signal }) => projectApi.getCalendar(from, to, signal),
    retry: false,
    staleTime: 1000 * 60 * 5,
  })
  const projects = error || isFetching ? [] : data || []
  const customers = useCustomers(projects)
  const customer = (project: ProjectCalendarEvent) => (project.customer_id && customers[project.customer_id]?.name) || project.customer

  const team = visible('team')
  const crew = useAssignments(from, to, team)
  const tasks = useQuery({ queryKey: ['tasks', 'list', 'due', from, to], queryFn: () => dueTasks(from, to) })
  const projectName = useProjectNames(crew.rows.map(entry => entry.project_id))
  const layers = (Object.keys(LAYERS) as Layer[]).filter(layer => layer !== 'crew' || team)
  const shows = (layer: Layer) => !hidden.includes(layer)
  const sources = { projects: shows('projects') ? projects : [], assignments: shows('crew') ? crew.rows : [], tasks: shows('tasks') ? tasks.data ?? [] : [] }
  const names = { customer, member: crew.memberName, project: projectName }
  const missing = [crew.failed && 'Einsätze', tasks.error && 'Aufgaben'].filter(Boolean)
  const today = localCalendarDate(new Date())
  const pickedDay = picked >= from && picked <= to ? picked : today >= from && today <= to ? today : from
  const pickedItems = narrow ? dayItems(pickedDay, sources, names) : []

  return (
    <div className="calendar-page module-ui">
      <header className="module-head">
        <div><h1 className="page-title">Kalender</h1><p className="module-hint">Projekte, Einsätze und fällige Aufgaben im Monat</p></div>
        <div className="module-actions"><button type="button" className="btn btn--primary" onClick={() => navigate('/projects/new')}>+ Projekt erstellen</button></div>
      </header>

      <div className="navigation">
        <div className="monthSteps">
          <button type="button" className="btn btn--secondary" aria-label="Voriger Monat" onClick={() => setCurrentDate(new Date(year, month - 1, 1))}><ChevronLeft size={16} aria-hidden="true" /></button>
          <button type="button" className="btn btn--secondary" onClick={() => { setCurrentDate(new Date()); setPicked('') }}>Heute</button>
          <button type="button" className="btn btn--secondary" aria-label="Nächster Monat" onClick={() => setCurrentDate(new Date(year, month + 1, 1))}><ChevronRight size={16} aria-hidden="true" /></button>
        </div>
        <h2 className="monthLabel">{currentDate.toLocaleDateString(dateWords(), { month: 'long', year: 'numeric' })}</h2>
        <div className="layers" role="group" aria-label="Im Kalender zeigen">
          {layers.map(layer => (
            <label key={layer} className={`layer layer--${layer}`}>
              <input type="checkbox" checked={shows(layer)} onChange={event => setHidden(event.target.checked ? hidden.filter(entry => entry !== layer) : [...hidden, layer])} />{LAYERS[layer]}
            </label>
          ))}
        </div>
      </div>
      {missing.length > 0 && <p className="calendarNote" role="status">Nicht geladen: {missing.join(', ')}. Die übrigen Einträge sind vollständig.</p>}

      {error ? <div role="alert" className="module-alert">Kalender konnte nicht geladen werden. <button type="button" className="btn btn--secondary btn--sm" onClick={() => void refetch()}>Erneut laden</button></div> : isFetching ? (
        <SkeletonTable rows={5} columns={7} />
      ) : (
        <div className="calendarCard">
          <div className="weekdayHeader">
            {WEEKDAYS.map(day => <div key={day} className="weekdayCell">{day}</div>)}
          </div>
          <div className="grid">
            {monthDays(year, month).map((day, index) => (
              <div key={day ?? index} className={`dayCell ${!day ? 'dayCellEmpty' : ''} ${day === today ? 'dayCellToday' : ''}`}>
                {day && (narrow ? <DayPick day={day} items={dayItems(day, sources, names)} picked={day === pickedDay} onPick={() => setPicked(day)} /> : <Day day={day} items={dayItems(day, sources, names)} />)}
              </div>
            ))}
          </div>
        </div>
      )}

      {narrow && !error && !isFetching && (
        <section className="dayList" aria-live="polite">
          <h3>{longDay.format(new Date(`${pickedDay}T12:00`))}</h3>
          {pickedItems.length ? pickedItems.map(item => <Entry key={item.key} item={item} />) : <p>Keine Einträge an diesem Tag.</p>}
        </section>
      )}

      {projects.length > 0 && shows('projects') && (
        <div className="legend">
          <h3 className="legendTitle">Projekte in diesem Monat</h3>
          <div className="legendItems">
            {projects.map((project, index) => (
              <Link key={project.id} className="legendItem" to={`/projects/${project.id}`}>
                <span className="legendDot" style={{ backgroundColor: projectColor(index) }} />
                <span className="legendName">{project.title}</span>
                <span className="legendDate">{projectPeriodText(project, ' - ')}</span>
              </Link>
            ))}
          </div>
        </div>
      )}

      {!isFetching && !error && projects.length === 0 && crew.rows.length === 0 && !tasks.data?.length && (
        <EmptyState compact icon={CalendarDays} title="Keine Projekte in diesem Monat" description="Erstellen Sie ein Projekt, um es im Kalender zu sehen." />
      )}
    </div>
  )
}

export default CalendarPage
