import { useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { LOG_LABELS, maintenanceApi, TASK_TYPE_LABELS } from '../../services/maintenance'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import type { ChecklistItem, MaintenanceTask, TaskStatus } from '../../types/maintenance'
import { Checklist } from './Checklist'
import { CompleteTaskForm } from './CompleteTaskForm'
import { EquipmentLockPanel } from './EquipmentLockPanel'
import { printTaskReport } from './maintenancePrint'
import { Alert, Card, DueDate, Facts, formatCents, PageHead, PriorityBadge, QueryNotice, TaskStatusBadge } from './maintenanceViews'
import { TaskForm } from './TaskForm'
import { useCrew, useDashboard, useEquipment, useSave } from './useMaintenance'
import '../../styles/modulePage.scss'
import './Maintenance.scss'

type StatusChange = { status: Exclude<TaskStatus, 'completed'>; reason?: string }

function History({ taskId }: { taskId: string }) {
  const logs = useQuery({ queryKey: ['maintenance', 'logs', taskId], queryFn: () => maintenanceApi.listTaskLogs(taskId), staleTime: 0 })
  return (
    <Card title="Verlauf">
      <QueryNotice query={logs} what="Einträge" />
      {logs.data && !logs.data.length && <p className="module-hint">Noch keine Einträge.</p>}
      <ul className="module-history">
        {logs.data?.map(log => <li key={log.id}><strong>{LOG_LABELS[log.action] ?? log.action}</strong><span>{formatDateTime(log.created_at)}</span>{log.notes}</li>)}
      </ul>
    </Card>
  )
}

function TaskDetail({ task }: { task: MaintenanceTask }) {
  const { manage } = usePermissions()
  const [dialog, setDialog] = useState<'edit' | 'complete' | 'cancel' | ''>('')
  const [reason, setReason] = useState('')
  const crew = useCrew()
  const equipment = useEquipment([task.equipment_id])
  const locks = useDashboard().data?.locks ?? []
  const close = () => { setDialog(''); setReason('') }
  const status = useSave((change: StatusChange) => maintenanceApi.changeStatus(task, change.status, change.reason), 'Status gespeichert', close)
  const checklist = useSave((items: ChecklistItem[]) => maintenanceApi.saveChecklist(task, items), 'Checkliste gespeichert')

  const isOpen = task.status === 'pending' || task.status === 'in_progress'
  const busy = status.isPending || checklist.isPending
  const assignee = !task.assigned_to ? 'Nicht zugewiesen' : crew.data?.find(member => member.id === task.assigned_to)?.name ?? (crew.isLoading ? 'Wird geladen…' : 'Name nicht verfügbar')
  const name = equipment.name(task.equipment_id)

  return (
    <>
      <PageHead title={task.title} back={task.task_type === 'repair' ? { to: '/workshop', label: 'Werkstatt' } : { to: '/maintenance', label: 'Wartung' }}>
        {manage && task.status === 'pending' && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => status.mutate({ status: 'in_progress' })}>Starten</button>}
        {manage && task.status === 'in_progress' && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => status.mutate({ status: 'pending' })}>Pausieren</button>}
        {manage && isOpen && <button type="button" className="btn btn--primary" disabled={busy} onClick={() => setDialog('complete')}>Abschließen</button>}
        {manage && isOpen && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => setDialog('edit')}>Bearbeiten</button>}
        {manage && isOpen && <button type="button" className="btn btn--danger" disabled={busy} onClick={() => setDialog('cancel')}>Abbrechen</button>}
        {manage && task.status === 'cancelled' && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => status.mutate({ status: 'pending' })}>Wieder öffnen</button>}
        <button type="button" className="btn btn--secondary" onClick={() => printTaskReport(task, name, assignee)}>Bericht drucken</button>
      </PageHead>
      {status.error || checklist.error ? <Alert>{wireError(status.error ?? checklist.error)}</Alert> : null}

      <Card title="Aufgabe">
        <Facts rows={[
          ['Gerät', <Link to={`/equipment/${task.equipment_id}`}>{name}</Link>], ['Art', TASK_TYPE_LABELS[task.task_type]],
          ['Status', <TaskStatusBadge status={task.status} />], ['Priorität', <PriorityBadge priority={task.priority} />],
          ['Zugewiesen an', assignee], ['Fällig am', <DueDate task={task} />],
          ...(task.schedule_id ? [['Wartungsplan', <Link to={`/maintenance/plans/${task.schedule_id}`}>Plan öffnen</Link>] as [string, React.ReactNode]] : []),
          ...(task.started_at ? [['Begonnen', formatDateTime(task.started_at)] as [string, string]] : []),
          ...(task.completed_at ? [['Abgeschlossen', formatDateTime(task.completed_at)], ['Kosten', formatCents(task.cost)]] as [string, string][] : []),
        ]} />
        {task.description && <p className="module-text">{task.description}</p>}
        {task.notes && <p className="module-text">{task.notes}</p>}
        {task.completion_notes && <><h3>Abschlussnotiz</h3><p className="module-text">{task.completion_notes}</p></>}
      </Card>

      {task.checklist.length > 0 && <Card title="Checkliste"><Checklist items={task.checklist} disabled={!manage || !isOpen || busy} onChange={items => checklist.mutate(items)} /></Card>}
      {(task.task_type === 'repair' || task.hold_active || locks.some(lock => lock.equipment_id === task.equipment_id)) && <EquipmentLockPanel equipmentId={task.equipment_id} />}
      {manage && task.task_type === 'repair' && task.status === 'completed' && (
        <p className="module-hint">Nach einer Reparatur kann eine elektrische Prüfung nötig sein. <Link to={`/maintenance/new-echeck?equipment=${task.equipment_id}`}>E-Check für dieses Gerät erfassen</Link></p>
      )}
      <History taskId={task.id} />

      <Modal isOpen={dialog === 'edit'} onClose={close} title="Aufgabe bearbeiten" size="lg"><TaskForm task={task} onSaved={close} onCancel={close} /></Modal>
      <Modal isOpen={dialog === 'complete'} onClose={close} title="Aufgabe abschließen"><CompleteTaskForm task={task} onSaved={close} onCancel={close} /></Modal>
      <ConfirmationDialog isOpen={dialog === 'cancel'} title="Aufgabe abbrechen?" confirmLabel="Aufgabe abbrechen" danger busy={status.isPending} onClose={close}
        onConfirm={() => status.mutate({ status: 'cancelled', reason })}>
        <p>{task.schedule_due_on ? 'Diese Fälligkeit des Wartungsplans entfällt. Der Plan läuft mit dem nächsten Termin weiter.' : 'Die Aufgabe bleibt im Verlauf erhalten und kann wieder geöffnet werden.'}</p>
        <Input id="task-cancel-reason" label="Grund" maxLength={300} value={reason} onChange={event => setReason(event.target.value)} />
      </ConfirmationDialog>
    </>
  )
}

export default function MaintenanceDetailPage() {
  const { id = '' } = useParams()
  const query = useQuery({ queryKey: ['maintenance', 'task', id], queryFn: () => maintenanceApi.getTask(id), enabled: !!id, staleTime: 0 })
  return (
    <div className="module-ui">
      {!query.data && <PageHead title="Aufgabe" back={{ to: '/maintenance', label: 'Wartung' }} />}
      <QueryNotice query={query} what="Aufgabendaten" />
      {query.data && <TaskDetail key={id} task={query.data} />}
    </div>
  )
}
