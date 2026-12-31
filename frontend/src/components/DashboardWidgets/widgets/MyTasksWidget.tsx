import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, ListTodo } from 'lucide-react'
import { Link } from 'react-router-dom'
import { dueText } from '../../../pages/Tasks/useTasks'
import { tasksApi } from '../../../services/tasks'
import { WidgetData } from '../WidgetData'

const filter = { view: 'mine', page: 1, per_page: 5 } as const

export function MyTasksWidget() {
  const query = useQuery({ queryKey: ['tasks', 'list', filter], queryFn: () => tasksApi.list(filter), staleTime: 60_000 })
  return (
    <WidgetData query={query} failed="Aufgaben konnten nicht geladen werden" empty={data => data.items.length === 0 && 'Dir ist gerade nichts zugewiesen.'}>
      {data => (
        <div className="widget-list">
          {data.items.map(task => (
            <div key={task.id} className="widget-list__item">
              {task.overdue ? <AlertTriangle size={18} color="var(--color-danger)" aria-hidden="true" /> : <ListTodo size={18} aria-hidden="true" />}
              <div className="widget-list__content">
                <Link className="widget-link" to={`/tasks?task=${task.id}`}>{task.title}</Link>
                <p className="widget-list__meta">{task.overdue && <strong>Überfällig · </strong>}{dueText(task)}{task.project_name && ` · ${task.project_name}`}</p>
              </div>
            </div>
          ))}
          <Link className="widget-link" to="/tasks">{data.total > data.items.length ? `Alle ${data.total} Aufgaben` : 'Zu den Aufgaben'}</Link>
        </div>
      )}
    </WidgetData>
  )
}
