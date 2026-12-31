import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { usePermissions } from '../../services/roles'
import { tasksApi } from '../../services/tasks'
import { TASK_VIEW_LABELS, type TaskView } from '../../types/task'
import { Loaded, Pager } from '../Invoices/financeViews'
import { TaskDialog } from './TaskDialog'
import { TaskList } from './TaskList'
import { TaskQuickForm } from './TaskQuickForm'
import './Tasks.scss'

const PER_PAGE = 25
const EMPTY: Record<TaskView, string> = { mine: 'Dir ist gerade nichts zugewiesen.', open: 'Keine offenen Aufgaben.', overdue: 'Nichts ist überfällig.', done: 'Noch nichts erledigt.' }

/** Aufgabenliste mit Ansichten, Suche und Dialog; mit Projekt nur dessen Aufgaben. */
export function TaskBoard({ project }: { project?: { id: string; name: string } }) {
  const { write } = usePermissions()
  const [params, setParams] = useSearchParams()
  // "Alle" und "Meine" sind für reine Leser dasselbe.
  const views = (Object.keys(TASK_VIEW_LABELS) as TaskView[]).filter(view => project ? view !== 'mine' : write || view !== 'open')
  const view = views.find(key => key === params.get('view')) ?? views[0]
  const [typed, setTyped] = useState(''), [term, setTerm] = useState(''), [page, setPage] = useState(1)
  useEffect(() => {
    const timer = setTimeout(() => { setTerm(typed.trim()); setPage(1) }, 300)
    return () => clearTimeout(timer)
  }, [typed])
  const filter = { view, project_id: project?.id, q: term, page, per_page: PER_PAGE }
  const query = useQuery({ queryKey: ['tasks', 'list', filter], queryFn: () => tasksApi.list(filter), placeholderData: keepPreviousData })
  const withParam = (key: string, value: string | null) => { const next = new URLSearchParams(params); if (value) next.set(key, value); else next.delete(key); return next }
  const opened = params.get('task')
  // Nach dem Erledigen des letzten Eintrags einer Seite nicht auf einer leeren Seite stehen bleiben.
  const pages = Math.max(1, Math.ceil((query.data?.total ?? 0) / PER_PAGE))
  useEffect(() => { if (query.data && !query.isPlaceholderData && page > pages) setPage(pages) }, [query.data, query.isPlaceholderData, page, pages])

  return (
    <>
      {write && <TaskQuickForm project={project} />}
      <nav className="module-tabs" aria-label="Aufgaben filtern">
        {views.map(key => <Link key={key} to={{ search: withParam('view', key).toString() }} replace aria-current={key === view ? 'page' : undefined} onClick={() => setPage(1)}>{TASK_VIEW_LABELS[key]}</Link>)}
      </nav>
      <div className="module-filters"><Input id="task-search" type="search" label="Aufgaben suchen" placeholder="Titel oder Beschreibung" maxLength={200} value={typed} onChange={event => setTyped(event.target.value)} /></div>
      <Loaded query={query} failed="Aufgaben konnten nicht geladen werden">
        {data => <>
          <TaskList tasks={data.items} withProject={!project} empty={term ? 'Keine Aufgabe passt zur Suche.' : EMPTY[view]} onOpen={task => setParams(withParam('task', task.id), { replace: true })} />
          <Pager page={page} perPage={PER_PAGE} total={data.total} onChange={setPage} />
        </>}
      </Loaded>
      {opened && <TaskDialog key={opened} id={opened} onClose={() => setParams(withParam('task', null), { replace: true })} />}
    </>
  )
}
