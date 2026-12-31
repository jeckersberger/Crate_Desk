import { roleLabel } from '../../services/crew'
import { localCalendarDate, type ProjectCalendarEvent } from '../../services/projectReads'
import type { CrewAssignment } from '../../types/crew'
import type { Task } from '../../types/task'
import { clockTime, projectPeriodText } from '../../utils/berlinTime'
import { PROJECT_COLORS } from '../Disposition/disposition-utils'

export type Layer = 'projects' | 'crew' | 'tasks'
export interface CalendarItem { key: string; layer: Layer; text: string; title: string; to: string; color?: string; from: string; until: string }

export const projectColor = (index: number) => PROJECT_COLORS[index % PROJECT_COLORS.length]

/** Uhrzeit am ersten und letzten Tag, wo eine eingetragen ist. */
function dayTime(day: string, first: string, last: string, start?: string | null, end?: string | null): string {
  const from = day === first ? clockTime(start) : '', until = day === last ? clockTime(end) : ''
  return from && until ? `${from}–${until} ` : from ? `${from} ` : until ? `bis ${until} ` : ''
}

/** Einträge eines Tages: Projekte, darunter Einsätze und Aufgaben nach Uhrzeit. */
export function dayItems(day: string, sources: { projects: ProjectCalendarEvent[]; assignments: CrewAssignment[]; tasks: Task[] }, names: { customer: (project: ProjectCalendarEvent) => string; member: (id: string) => string; project: (id: string) => string }): CalendarItem[] {
  const inside = (first: string, last: string) => !!first && first <= day && (last || first) >= day
  const projects = sources.projects.flatMap((project, index): CalendarItem[] => {
    if (!inside(project.start_date, project.end_date)) return []
    const customer = names.customer(project)
    return [{
      key: `projects-${project.id}`, layer: 'projects', color: projectColor(index), to: `/projects/${project.id}`, from: project.start_date, until: project.end_date,
      text: dayTime(day, project.start_date, project.end_date, project.start_at, project.end_at) + project.title,
      title: `${customer ? `${project.title} (${customer})` : project.title}, ${projectPeriodText(project)}`,
    }]
  })
  const crew = sources.assignments.filter(entry => entry.status !== 'cancelled' && inside(entry.start_date, entry.end_date)).map((entry): CalendarItem => {
    const who = [names.member(entry.crew_member_id), entry.role && roleLabel(entry.role)].filter(Boolean).join(', ')
    return {
      key: `crew-${entry.id}`, layer: 'crew', to: `/projects/${entry.project_id}?tab=crew`, from: entry.start_date, until: entry.end_date,
      text: dayTime(day, entry.start_date, entry.end_date || entry.start_date, entry.starts_at, entry.ends_at) + who,
      title: [`Einsatz: ${who}`, names.project(entry.project_id), entry.place].filter(Boolean).join(', '),
    }
  })
  const tasks = sources.tasks.filter(task => task.due_date === day && !isCrewTask(task, sources.assignments, names.member)).map((task): CalendarItem => ({
    key: `tasks-${task.id}`, layer: 'tasks', to: '/tasks', from: day, until: day, text: `${task.due_time ? `${task.due_time} ` : ''}${task.title}`,
    title: [`Aufgabe: ${task.title}`, task.assignee_name, task.project_name].filter(Boolean).join(', '),
  }))
  return [...projects, ...[...crew, ...tasks].sort((a, b) => a.text.localeCompare(b.text, 'de'))]
}

/** Zu einem Einsatz für einen Partner gehört eine gleichnamige Aufgabe; im Kalender reicht der Einsatz. */
function isCrewTask(task: Task, assignments: CrewAssignment[], member: (id: string) => string): boolean {
  return assignments.some(entry => entry.status !== 'cancelled' && !!entry.starts_at && entry.project_id === task.project_id && entry.start_date === task.due_date
    && task.title === `${entry.role}: ${member(entry.crew_member_id)}`)
}

/** Kalendertage eines Monats, mit Lücken bis zum Montag davor und Sonntag danach. */
export function monthDays(year: number, month: number): (string | null)[] {
  const offset = (new Date(year, month, 1).getDay() + 6) % 7, count = new Date(year, month + 1, 0).getDate()
  const days: (string | null)[] = [...Array<null>(offset).fill(null), ...Array.from({ length: count }, (_, index) => localCalendarDate(new Date(year, month, index + 1)))]
  while (days.length % 7) days.push(null)
  return days
}
