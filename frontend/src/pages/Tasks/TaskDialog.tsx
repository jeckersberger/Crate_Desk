import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { EquipmentThumb } from '../../components/Photos/EquipmentThumb'
import { ProjectSelect } from '../../components/ProjectSelect/ProjectSelect'
import { SearchPicker, type PickerItem } from '../../components/SearchPicker/SearchPicker'
import { searchEquipment } from '../../services/maintenance'
import { formatDateTime, isConflict, wireError } from '../../services/moduleWire'
import { searchCustomers } from '../../services/projects'
import { tasksApi } from '../../services/tasks'
import { TASK_PRIORITY_LABELS, TASK_STATUS_LABELS, type Task, type TaskInput, type TaskPriority, type TaskStatus } from '../../types/task'
import { Fact, Loaded } from '../Invoices/financeViews'
import { dueText, usePeople, useTaskChanges } from './useTasks'

export type TaskDraft = Partial<TaskInput> & { project_name?: string }

const FORM = 'task-form'
const options = <T extends string>(labels: Record<T, string>) => (Object.keys(labels) as T[]).map(value => ({ value, label: labels[value] }))
const choice = (id?: string | null, name?: string): PickerItem | null => id ? { id, name: name || 'Unbekannt' } : null

/** Bearbeitet eine vorhandene Aufgabe oder legt mit den Vorgaben eine neue an. */
function TaskForm({ task, draft = {}, onClose, onReload }: { task?: Task; draft?: TaskDraft; onClose: () => void; onReload?: () => void }) {
  const { save, remove } = useTaskChanges()
  const people = usePeople(task)
  const start = task ?? draft
  const [title, setTitle] = useState(start.title ?? ''), [description, setDescription] = useState(start.description ?? '')
  const [status, setStatus] = useState<TaskStatus>(start.status ?? 'open'), [priority, setPriority] = useState<TaskPriority>(start.priority ?? 'normal')
  const [assignee, setAssignee] = useState(start.assignee_id ?? '')
  const [date, setDate] = useState(start.due_date ?? ''), [time, setTime] = useState(start.due_time ?? '')
  const [project, setProject] = useState(choice(start.project_id, start.project_name))
  const [customer, setCustomer] = useState(choice(task?.customer_id, task?.customer_name))
  const [equipment, setEquipment] = useState(choice(task?.equipment_id, task?.equipment_name))
  const [deleting, setDeleting] = useState(false), [problem, setProblem] = useState('')

  const submit = () => {
    if (!title.trim()) return setProblem('Bitte einen Titel angeben.')
    if (time && !date) return setProblem('Bitte zur Uhrzeit auch ein Datum angeben.')
    setProblem('')
    save.mutate({
      task,
      input: {
        title: title.trim(), description, status, priority, assignee_id: assignee || null, due_date: date, due_time: time,
        project_id: project?.id ?? null, customer_id: customer?.id ?? null, equipment_id: equipment?.id ?? null,
      },
    }, { onSuccess: onClose })
  }

  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={task ? 'Aufgabe bearbeiten' : 'Neue Aufgabe'} size="lg" footer={<div className="module-actions">
      {task?.can_delete && <button type="button" className="btn btn--secondary" onClick={() => setDeleting(true)}>Löschen</button>}
      <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onClose}>Abbrechen</button>
      <button type="submit" form={FORM} className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
    </div>}>
      <form id={FORM} noValidate onSubmit={event => { event.preventDefault(); submit() }}>
        {(problem || save.error) && <div className="module-alert task-form__problem" role="alert">
          {problem || wireError(save.error)}
          {!problem && isConflict(save.error) && onReload && <> <button type="button" className="btn btn--secondary btn--sm" onClick={onReload}>Aktuellen Stand laden</button></>}
        </div>}
        <Input id="task-title" label="Titel" value={title} maxLength={200} required onChange={event => setTitle(event.target.value)} />
        <TextArea id="task-description" label="Beschreibung" rows={3} value={description} maxLength={5000} onChange={event => setDescription(event.target.value)} />
        <div className="module-grid">
          <Select id="task-assignee" label="Zuständig" placeholder="Noch niemand" value={assignee} options={people.options} error={people.problem} onChange={event => setAssignee(event.target.value)} />
          <Select id="task-priority" label="Wichtigkeit" value={priority} options={options(TASK_PRIORITY_LABELS)} onChange={event => setPriority(event.target.value as TaskPriority)} />
          {task && <Select id="task-status" label="Status" value={status} options={options(TASK_STATUS_LABELS)} onChange={event => setStatus(event.target.value as TaskStatus)} />}
          <Input id="task-date" type="date" label="Fällig am" value={date} onChange={event => setDate(event.target.value)} />
          <Input id="task-time" type="time" label="Uhrzeit (wenn nötig)" value={time} onChange={event => setTime(event.target.value)} />
        </div>
        <fieldset className="module-group">
          <legend>Gehört zu</legend>
          <div className="module-grid">
            <ProjectSelect id="task-project" label="Projekt" value={project} onChange={setProject} />
            <SearchPicker id="task-customer" label="Kunde" value={customer} onChange={setCustomer} source={['task-customer']} search={searchCustomers} placeholder="Kein Kunde – tippen zum Suchen" />
            <SearchPicker<PickerItem & { typeId?: string }> picture={item => <EquipmentThumb equipmentId={item.id} typeId={item.typeId} />} id="task-equipment" label="Gerät" value={equipment} onChange={setEquipment} source={['task-equipment']} search={searchEquipment} placeholder="Kein Gerät – tippen zum Suchen" />
          </div>
        </fieldset>
        {task && <p className="module-hint">Angelegt am {formatDateTime(task.created_at)}{task.created_by_name && ` von ${task.created_by_name}`}{task.completed_at && <>, erledigt am {formatDateTime(task.completed_at)}{task.completed_by_name && ` von ${task.completed_by_name}`}</>}.</p>}
      </form>
      {task && <ConfirmationDialog isOpen={deleting} danger title="Aufgabe löschen?" confirmLabel="Endgültig löschen" busy={remove.isPending} onClose={() => { remove.reset(); setDeleting(false) }} onConfirm={() => remove.mutate(task.id, { onSuccess: onClose })}>
        <p>„{task.title}“ wird gelöscht. Das lässt sich nicht rückgängig machen.</p>
        {remove.error && <p role="alert">{wireError(remove.error)}</p>}
      </ConfirmationDialog>}
    </Modal>
  )
}

/** Ansicht für Personen, die ihre Aufgabe nur lesen und erledigen dürfen. */
function TaskDetails({ task, onClose }: { task: Task; onClose: () => void }) {
  const { status } = useTaskChanges()
  return (
    <Modal isOpen onClose={onClose} title={task.title} footer={<div className="module-actions">
      <button type="button" className="btn btn--secondary" onClick={onClose}>Schließen</button>
      {task.status !== 'done' && <button type="button" className="btn btn--primary" disabled={status.isPending} onClick={() => status.mutate({ task, next: 'done' }, { onSuccess: onClose })}>Als erledigt melden</button>}
    </div>}>
      {task.description && <p className="module-text">{task.description}</p>}
      <dl className="module-facts">
        <Fact label="Status">{TASK_STATUS_LABELS[task.status]}</Fact>
        <Fact label="Fällig">{dueText(task)}{task.overdue && ' (überfällig)'}</Fact>
        <Fact label="Wichtigkeit">{TASK_PRIORITY_LABELS[task.priority]}</Fact>
        {task.project_name && <Fact label="Projekt">{task.project_name}</Fact>}
        {task.customer_name && <Fact label="Kunde">{task.customer_name}</Fact>}
        {task.equipment_name && <Fact label="Gerät">{task.equipment_name}</Fact>}
        {task.created_by_name && <Fact label="Angelegt von">{task.created_by_name}</Fact>}
      </dl>
    </Modal>
  )
}

export const NewTaskDialog = ({ draft, onClose }: { draft: TaskDraft; onClose: () => void }) => <TaskForm draft={draft} onClose={onClose} />

/** Lädt die Aufgabe beim Öffnen frisch, damit niemand einen alten Stand überschreibt. */
export function TaskDialog({ id, onClose }: { id: string; onClose: () => void }) {
  const query = useQuery({ queryKey: ['tasks', 'one', id], queryFn: () => tasksApi.get(id), gcTime: 0, refetchOnWindowFocus: false })
  const [version, setVersion] = useState(0)
  if (!query.data) return <Modal isOpen onClose={onClose} title="Aufgabe"><Loaded query={query} failed="Die Aufgabe konnte nicht geladen werden">{() => null}</Loaded></Modal>
  if (!query.data.can_edit) return <TaskDetails task={query.data} onClose={onClose} />
  return <TaskForm key={version} task={query.data} onClose={onClose} onReload={() => void query.refetch().then(() => setVersion(current => current + 1))} />
}
