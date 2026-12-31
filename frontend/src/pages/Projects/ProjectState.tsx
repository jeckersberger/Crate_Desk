import { useQuery } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { Link } from 'react-router-dom'
import type { ModuleId } from '../../config/modules'
import { crewApi } from '../../services/crew'
import { depositsApi } from '../../services/deposits'
import { formatMoney } from '../../services/finance'
import { invoicesApi, quotesApi } from '../../services/invoices'
import { projectPacking } from '../../services/projectPacking'
import { projectRental } from '../../services/projectRental'
import { projectReservations } from '../../services/projectReservations'
import { usePermissions } from '../../services/roles'
import { tasksApi } from '../../services/tasks'
import { useModuleVisible } from '../../stores/moduleStore'
import { projectTours } from '../Invoices/tripLines'
import { formatDateTime } from '../Transport/transportFormat'

type Tone = 'good' | 'warn' | 'bad'
interface Fact { text: string; tone?: Tone }
interface State { value: string; facts: Fact[] }
interface Tile { id: string; title: string; tab: string; module: ModuleId; manage?: boolean; load: (projectId: string) => Promise<State> }

const count = (amount: number, one: string, many: string) => `${amount} ${amount === 1 ? one : many}`
const sum = <T,>(rows: T[], amount: (row: T) => number) => rows.reduce((total, row) => total + amount(row), 0)

async function material(projectId: string): Promise<State> {
  const [allocations, reservations, lists] = await Promise.all([projectRental.list(projectId), projectReservations.list(projectId), projectPacking.list(projectId)])
  const items = (await Promise.all(lists.map(list => projectPacking.items(projectId, list.id)))).flat().filter(item => item.status !== 'removed' && item.status !== 'cancelled')
  const active = allocations.filter(row => row.status !== 'released')
  const total = sum(active, row => row.quantity), out = sum(active, row => row.outstanding), issued = sum(active, row => row.checked_out)
  const open = reservations.filter(row => row.status === 'pending').length
  const planned = sum(items, item => item.quantity_planned), packed = sum(items, item => item.quantity_packed)
  const facts: Fact[] = []
  if (open) facts.push({ text: count(open, 'Vormerkung offen', 'Vormerkungen offen'), tone: 'warn' })
  if (planned && !issued) facts.push({ text: `${packed} von ${planned} gepackt`, tone: packed >= planned ? 'good' : undefined })
  if (out) facts.push({ text: `${out} beim Kunden` })
  else if (issued) facts.push({ text: 'Alles zurück', tone: 'good' })
  return { value: total ? `${total} Stück` : 'Noch kein Material', facts }
}

async function crew(projectId: string): Promise<State> {
  const rows = (await crewApi.listAssignments({ project_id: projectId })).filter(row => row.status !== 'cancelled')
  const people = new Set(rows.map(row => row.crew_member_id)).size, open = rows.filter(row => row.status === 'planned').length
  return { value: people ? count(people, 'Person', 'Personen') : 'Noch niemand', facts: !people ? [] : [open ? { text: `${open} noch nicht bestätigt`, tone: 'warn' } : { text: 'Alle bestätigt', tone: 'good' }] }
}

async function trips(projectId: string): Promise<State> {
  const tours = (await projectTours(projectId)).filter(tour => tour.status !== 'cancelled')
  const open = tours.filter(tour => tour.status !== 'delivered' && tour.status !== 'completed'), next = open.find(tour => tour.departure_at)
  return { value: tours.length ? count(tours.length, 'Tour', 'Touren') : 'Noch keine Tour', facts: !tours.length ? [] : next ? [{ text: `Nächste: ${formatDateTime(next.departure_at)}` }] : open.length ? [{ text: 'Abfahrt fehlt', tone: 'warn' }] : [{ text: 'Alle gefahren', tone: 'good' }] }
}

async function tasks(projectId: string): Promise<State> {
  const total = async (view: 'open' | 'overdue' | 'done') => (await tasksApi.list({ view, project_id: projectId, page: 1, per_page: 1 })).total
  const [open, overdue, done] = await Promise.all([total('open'), total('overdue'), total('done')])
  return { value: open ? `${open} offen` : done ? 'Alles erledigt' : 'Keine Aufgaben', facts: [...(overdue ? [{ text: `${overdue} überfällig`, tone: 'bad' as const }] : []), ...(done ? [{ text: `${done} erledigt` }] : [])] }
}

async function money(projectId: string): Promise<State> {
  const [stats, quotes, deposit] = await Promise.all([invoicesApi.stats({ project_id: projectId }), quotesApi.list({ project_id: projectId }, 1, 1), depositsApi.ofProject(projectId)])
  const missing = deposit && deposit.status !== 'settled' ? deposit.amount - deposit.received : 0
  const security: Fact[] = missing > 0 ? [{ text: `Kaution: ${formatMoney(missing)} fehlen`, tone: 'warn' }] : deposit && deposit.held > 0 ? [{ text: `Kaution: ${formatMoney(deposit.held)} verwahrt` }] : []
  if (!stats.invoiced_gross) return { value: 'Noch keine Rechnung', facts: [...(quotes.total ? [{ text: count(quotes.total, 'Angebot', 'Angebote') }] : []), ...security] }
  const facts: Fact[] = stats.overdue_amount ? [{ text: `${formatMoney(stats.overdue_amount)} überfällig`, tone: 'bad' }] : stats.open_amount ? [{ text: `${formatMoney(stats.open_amount)} offen`, tone: 'warn' }] : [{ text: 'Alles bezahlt', tone: 'good' }]
  return { value: formatMoney(stats.invoiced_gross), facts: [...facts, ...security] }
}

const TILES: Tile[] = [
  { id: 'material', title: 'Material', tab: 'equipment', module: 'warehouse', load: material },
  { id: 'crew', title: 'Crew', tab: 'crew', module: 'team', load: crew },
  { id: 'trips', title: 'Touren', tab: 'transport', module: 'team', load: trips },
  { id: 'tasks', title: 'Aufgaben', tab: 'tasks', module: 'projects', load: tasks },
  { id: 'money', title: 'Rechnungen', tab: 'finance', module: 'finance', manage: true, load: money },
]

function StateTile({ tile, projectId }: { tile: Tile; projectId: string }) {
  const state = useQuery({ queryKey: ['project-state', projectId, tile.id], queryFn: () => tile.load(projectId), staleTime: 0, retry: false })
  let content: ReactNode = <strong aria-busy="true">…</strong>
  // Ein Bereich, der nicht antwortet, darf nicht wie „nichts da“ aussehen.
  if (state.data) content = <><strong>{state.data.value}</strong>{state.data.facts.map(fact => <span key={fact.text} className={fact.tone ? `stateFact stateFact--${fact.tone}` : 'stateFact'}>{fact.text}</span>)}</>
  else if (state.error) content = <><strong>—</strong><span className="stateFact">Gerade nicht abrufbar</span></>
  return <Link className="stateTile" to={`?tab=${tile.tab}`} replace><span className="stateTitle">{tile.title}</span>{content}</Link>
}

/** Stand der Bereiche auf einen Blick; jede Kachel führt in ihren Reiter. */
export function ProjectState({ projectId }: { projectId: string }) {
  const visible = useModuleVisible(), { manage } = usePermissions()
  return <nav className="stateTiles" aria-label="Stand des Projekts">{TILES.filter(tile => visible(tile.module) && (manage || !tile.manage)).map(tile => <StateTile key={tile.id} tile={tile} projectId={projectId} />)}</nav>
}
