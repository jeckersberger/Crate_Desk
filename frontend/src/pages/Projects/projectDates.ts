import type { Project } from '../../types/project'
import type { ProjectView } from '../../services/projectReads'
import { dateWords } from '../../i18n/runtime'
import { berlinClock, clockTime } from '../../utils/berlinTime'

// Einordnung eines Projekts nach seinen Tagen. Aufbau und Abbau zählen mit,
// denn ab dann sind Material und Leute unterwegs.

type Dates = Pick<Project, 'start_date' | 'end_date' | 'setup_date' | 'teardown_date'>

const dayOf = (value?: string | null) => value?.slice(0, 10) ?? ''
const distance = (from: string, to: string) => Math.round((Date.parse(to) - Date.parse(from)) / 86_400_000)

export const berlinToday = () => berlinClock(Date.now()).date
export const firstDay = (project: Dates) => [dayOf(project.start_date), dayOf(project.setup_date)].filter(Boolean).sort()[0] ?? ''
export const lastDay = (project: Dates) => [dayOf(project.end_date), dayOf(project.teardown_date)].filter(Boolean).sort().pop() ?? firstDay(project)

export type ProjectGroup = 'running' | 'week' | 'soon' | 'later' | 'undated'
export const PROJECT_GROUP_LABELS: Record<ProjectGroup, string> = {
  running: 'Läuft gerade', week: 'Diese Woche', soon: 'Demnächst', later: 'Später', undated: 'Ohne Termin',
}

/** „Diese Woche“ reicht bis Sonntag, „Demnächst“ dreißig Tage weit. */
export function projectGroup(project: Dates, today: string): ProjectGroup {
  const first = firstDay(project)
  if (!first) return 'undated'
  const days = distance(today, first), weekday = new Date(`${today}T00:00:00Z`).getUTCDay() || 7
  return days <= 0 ? 'running' : days <= 7 - weekday ? 'week' : days <= 30 ? 'soon' : 'later'
}

/** Wie weit es noch hin ist oder wie lange es her ist. */
export function dateHint(project: Dates, view: ProjectView, today: string): string {
  const first = firstDay(project), last = lastDay(project)
  if (!first || view === 'done') return ''
  const until = distance(today, first), left = distance(today, last)
  if (until > 0) return until === 1 ? 'beginnt morgen' : `in ${until} Tagen`
  if (left >= 0) return left === 0 ? 'endet heute' : left === 1 ? 'endet morgen' : `noch ${left} Tage`
  return view !== 'due' ? '' : left === -1 ? 'seit gestern vorbei' : `seit ${-left} Tagen vorbei`
}

const short = new Intl.DateTimeFormat(dateWords(), { timeZone: 'UTC', weekday: 'short', day: '2-digit', month: '2-digit', year: 'numeric' })
/** „Fr., 24.06.2026, 12:30“ */
export function weekdayText(date?: string | null, at?: string | null): string {
  const day = at ? berlinClock(at).date : dayOf(date)
  if (!day) return '—'
  return at ? `${short.format(Date.parse(day))}, ${clockTime(at)}` : short.format(Date.parse(day))
}
