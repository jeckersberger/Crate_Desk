import { useState } from 'react'
import { Link } from 'react-router-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { maintenanceApi, TASK_TYPE_LABELS } from '../../services/maintenance'
import { formatDateTime } from '../../services/moduleWire'
import type { MaintenanceTask, TaskType } from '../../types/maintenance'
import { DueDate, Pager, PriorityBadge, QueryNotice, TaskStatusBadge } from './maintenanceViews'
import { useCrew, useEquipment, useOpenTasks } from './useMaintenance'

export function TaskTable({ tasks, name }: { tasks: MaintenanceTask[]; name: (equipmentId: string) => string }) {
  const crew = useCrew()
  const assignee = (task: MaintenanceTask) => !task.assigned_to ? 'Nicht zugewiesen'
    : crew.data?.find(member => member.id === task.assigned_to)?.name ?? (crew.isLoading ? 'Wird geladen…' : 'Name nicht verfügbar')
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Aufgabe</th><th>Gerät</th><th>Priorität</th><th>Status</th><th>Zugewiesen an</th><th>Fällig am</th></tr></thead>
        <tbody>
          {tasks.map(task => (
            <tr key={task.id}>
              <td><Link to={`/maintenance/tasks/${task.id}`}>{task.title}</Link><small>{TASK_TYPE_LABELS[task.task_type]}{task.schedule_due_on && ', aus Wartungsplan'}</small></td>
              <td><Link to={`/equipment/${task.equipment_id}`}>{name(task.equipment_id)}</Link></td>
              <td><PriorityBadge priority={task.priority} /></td>
              <td><TaskStatusBadge status={task.status} />{task.completed_at && <small>{formatDateTime(task.completed_at)}</small>}</td>
              <td>{assignee(task)}</td>
              <td><DueDate task={task} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** Offene Aufgaben mit Suche sowie die erledigten seitenweise. */
export function TaskSection({ type, searchLabel }: { type?: TaskType; searchLabel: string }) {
  const [term, setTerm] = useState('')
  const [showClosed, setShowClosed] = useState(false)
  const [page, setPage] = useState(1)
  const open = useOpenTasks()
  const closed = useQuery({
    queryKey: ['maintenance', 'closed-tasks', type, page], queryFn: ({ signal }) => maintenanceApi.listClosedTasks(page, { type }, signal),
    enabled: showClosed, placeholderData: keepPreviousData, staleTime: 30_000,
  })
  const query = showClosed ? closed : open
  const items = (showClosed ? closed.data?.items : open.data?.filter(task => !type || task.task_type === type)) ?? []
  const equipment = useEquipment(items.map(task => task.equipment_id))
  const needle = term.trim().toLocaleLowerCase('de')
  const visible = showClosed || !needle ? items : items.filter(task => `${task.title} ${task.description} ${equipment.find(task.equipment_id)?.name ?? ''}`.toLocaleLowerCase('de').includes(needle))
  return (
    <>
      <div className="module-head">
        {!showClosed && <Input id={`task-search-${type ?? 'all'}`} type="search" label={searchLabel} placeholder="Gerät oder Aufgabe" value={term} onChange={event => setTerm(event.target.value)} />}
        <label className="maintenance-check"><input type="checkbox" checked={showClosed} onChange={event => { setShowClosed(event.target.checked); setPage(1) }} />Erledigte und abgebrochene anzeigen</label>
      </div>
      <QueryNotice query={query} what="Aufgaben" />
      {query.data && !visible.length && <p className="module-hint">{showClosed ? 'Noch keine erledigten Einträge.' : needle ? 'Keine Treffer.' : 'Keine offenen Einträge.'}</p>}
      {visible.length > 0 && <TaskTable tasks={visible} name={equipment.name} />}
      {showClosed && closed.data && <Pager page={closed.data} onChange={setPage} />}
    </>
  )
}
