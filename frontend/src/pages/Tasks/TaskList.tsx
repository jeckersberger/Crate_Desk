import type { ReactNode } from 'react'
import { AlertTriangle, CalendarClock, CheckCircle2, Circle, User } from 'lucide-react'
import { Link } from 'react-router-dom'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { formatDateTime } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { TASK_STATUS_LABELS, type Task } from '../../types/task'
import { dueText, useTaskChanges } from './useTasks'

/** Kunden und Geräte sind für reine Leser nicht verlinkt, weil sie dort nichts öffnen dürfen. */
function Related({ task, withProject }: { task: Task; withProject: boolean }) {
  const { write } = usePermissions()
  const links: [string, string, string | null, string, boolean][] = [
    ['Projekt', task.project_name, withProject ? task.project_id : null, `/projects/${task.project_id}`, true],
    ['Kunde', task.customer_name, task.customer_id, `/contacts/${task.customer_id}`, write],
    ['Gerät', task.equipment_name, task.equipment_id, `/equipment/${task.equipment_id}`, write],
  ]
  return <>{links.filter(([, , id]) => id).map(([label, name, , path, open]) => <span key={label}>{label}: {open ? <Link to={path}>{name || 'öffnen'}</Link> : name}</span>)}</>
}

export function TaskList({ tasks, onOpen, withProject = true, empty }: { tasks: Task[]; onOpen: (task: Task) => void; withProject?: boolean; empty: ReactNode }) {
  const { status } = useTaskChanges()
  if (tasks.length === 0) return <p className="module-hint" role="status">{empty}</p>
  return (
    <ul className="task-list" aria-label="Aufgaben">
      {tasks.map(task => {
        const done = task.status === 'done'
        const busy = status.isPending && status.variables.task.id === task.id
        return (
          <li key={task.id} className={`task-list__item${task.overdue ? ' task-list__item--overdue' : ''}`}>
            <button type="button" className="task-list__check" disabled={busy || (done && !task.can_edit)} aria-label={done ? `${task.title} wieder öffnen` : `${task.title} erledigen`} title={done ? 'Wieder öffnen' : 'Erledigt'}
              onClick={() => status.mutate({ task, next: done ? 'open' : 'done' })}>
              {done ? <CheckCircle2 size={22} aria-hidden="true" /> : <Circle size={22} aria-hidden="true" />}
            </button>
            <div className="task-list__body">
              <button type="button" className={`task-list__title${done ? ' task-list__title--done' : ''}`} onClick={() => onOpen(task)}>{task.title}</button>
              <div className="task-list__meta">
                <span><CalendarClock size={14} aria-hidden="true" /> {task.completed_at ? `Erledigt ${formatDateTime(task.completed_at)}${task.completed_by_name ? ` von ${task.completed_by_name}` : ''}` : dueText(task)}</span>
                <span><User size={14} aria-hidden="true" /> {task.assignee_name || 'Noch niemand zuständig'}</span>
                <Related task={task} withProject={withProject} />
              </div>
            </div>
            <div className="task-list__badges">
              {task.overdue && <span className="task-list__overdue"><AlertTriangle size={14} aria-hidden="true" /> Überfällig</span>}
              {task.priority === 'high' && !done && <span className="task-list__priority">Wichtig</span>}
              <StatusBadge status={task.status} label={TASK_STATUS_LABELS[task.status]} size="sm" />
            </div>
          </li>
        )
      })}
    </ul>
  )
}
