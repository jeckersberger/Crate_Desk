import { useId, useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { maintenanceApi, PRIORITY_LABELS, TASK_TYPE_LABELS } from '../../services/maintenance'
import { wireError } from '../../services/moduleWire'
import type { ChecklistItem, MaintenanceTask, TaskInput, TaskPriority, TaskType } from '../../types/maintenance'
import { EquipmentPicker } from './EquipmentPicker'
import { HoldQuantityField, useHoldQuantity } from './HoldQuantityField'
import { Alert } from './maintenanceViews'
import { useCrew, useSave } from './useMaintenance'

const options = <T extends string>(labels: Record<T, string>) => (Object.keys(labels) as T[]).map(value => ({ value, label: labels[value] }))
export const toLines = (value: string) => value.split('\n').map(line => line.trim()).filter(Boolean)

/** Übernimmt den Haken bestehender Punkte, wenn nur ergänzt oder umsortiert wurde. */
function mergeChecklist(lines: string[], previous: ChecklistItem[]): ChecklistItem[] {
  return lines.map(text => ({ text, done: previous.find(item => item.text === text)?.done ?? false }))
}

interface TaskFormProps {
  /** Vorhandene Aufgabe zum Bearbeiten. */
  task?: MaintenanceTask
  /** Feste Aufgabenart, zum Beispiel Reparatur in der Werkstatt. */
  type?: TaskType
  equipmentId?: string
  onSaved: (task: MaintenanceTask) => void
  onCancel: () => void
}

export function TaskForm({ task, type, equipmentId = '', onSaved, onCancel }: TaskFormProps) {
  const id = useId()
  // Der beim Öffnen geladene Stand bleibt maßgeblich, damit fremde Änderungen nicht überschrieben werden.
  const [base] = useState(task)
  const [form, setForm] = useState<TaskInput>({
    equipment_id: base?.equipment_id ?? equipmentId, task_type: base?.task_type ?? type ?? 'maintenance', title: base?.title ?? '',
    description: base?.description ?? '', priority: base?.priority ?? 'medium', due_date: base?.due_date ?? '',
    assigned_to: base?.assigned_to ?? '', checklist: base?.checklist ?? [],
  })
  const [steps, setSteps] = useState(form.checklist.map(item => item.text).join('\n'))
  const [errors, setErrors] = useState<Partial<Record<keyof TaskInput, string>>>({})
  // Bleibt bei jeder Wiederholung gleich, damit dieselbe Verleihsperre gilt.
  const [requestId, setRequestId] = useState(() => crypto.randomUUID())
  const crew = useCrew()
  const repair = form.task_type === 'repair'
  const hold = useHoldQuantity(base ? '' : form.equipment_id)
  const save = useSave(
    (input: TaskInput) => base ? maintenanceApi.updateTask(base, input) : maintenanceApi.createTask(input, { id: requestId, hold_quantity: repair ? hold.quantity : undefined }),
    base ? 'Aufgabe gespeichert' : repair ? 'Reparatur erstellt' : 'Aufgabe erstellt', onSaved,
  )
  const change = <K extends keyof TaskInput>(key: K, value: TaskInput[K]) => {
    setForm(current => ({ ...current, [key]: value }))
    setErrors(current => ({ ...current, [key]: undefined }))
  }

  const members = crew.data ?? []
  const unknownMember = form.assigned_to && !members.some(member => member.id === form.assigned_to)
  const crewOptions = [
    ...(unknownMember ? [{ value: form.assigned_to, label: crew.isLoading ? 'Wird geladen…' : 'Bisherige Person (nicht mehr aktiv)' }] : []),
    ...members.map(member => ({ value: member.id, label: member.name })),
  ]

  function submit(event: React.FormEvent) {
    event.preventDefault()
    const found: typeof errors = {}
    if (!form.equipment_id) found.equipment_id = 'Bitte ein Gerät auswählen.'
    if (!form.title.trim()) found.title = 'Bitte einen kurzen Titel eingeben.'
    if (repair && !form.description.trim()) found.description = 'Bitte den Defekt beschreiben.'
    setErrors(found)
    if (repair && hold.error) return
    if (!Object.keys(found).length) save.mutate({ ...form, checklist: mergeChecklist(toLines(steps), base?.checklist ?? []) })
  }

  return (
    <form onSubmit={submit} noValidate>
      {save.error ? <Alert>{wireError(save.error)}</Alert> : null}
      {!base && <EquipmentPicker value={form.equipment_id} onChange={value => { change('equipment_id', value); setRequestId(crypto.randomUUID()) }} error={errors.equipment_id} />}
      <div className="module-grid">
        <Input id={`${id}-title`} label="Titel *" value={form.title} maxLength={120} onChange={event => change('title', event.target.value)} error={errors.title} />
        {!type && <Select id={`${id}-type`} label="Aufgabenart" options={options(TASK_TYPE_LABELS)} value={form.task_type} onChange={event => change('task_type', event.target.value as TaskType)} />}
        <Select id={`${id}-priority`} label="Priorität" options={options(PRIORITY_LABELS)} value={form.priority} onChange={event => change('priority', event.target.value as TaskPriority)} />
        <Input id={`${id}-due`} type="date" label="Fällig am" value={form.due_date} onChange={event => change('due_date', event.target.value)} />
        <Select id={`${id}-crew`} label="Zugewiesen an" placeholder="Nicht zugewiesen" options={crewOptions} value={form.assigned_to}
          onChange={event => change('assigned_to', event.target.value)} error={crew.error ? `Crew nicht geladen. ${wireError(crew.error)}` : undefined} />
      </div>
      <TextArea id={`${id}-description`} label={repair ? 'Defektbeschreibung *' : 'Beschreibung'} rows={3} value={form.description}
        onChange={event => change('description', event.target.value)} error={errors.description} />
      {repair && base?.task_type !== 'repair' && <><p className="module-hint">Beim Speichern wird das Gerät für den Verleih gesperrt, bis die Reparatur beendet ist.</p><HoldQuantityField hold={hold} /></>}
      <TextArea id={`${id}-steps`} label="Checkliste" rows={3} value={steps} onChange={event => setSteps(event.target.value)} helperText="Ein Prüfpunkt je Zeile" />
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onCancel} disabled={save.isPending}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>
          {save.isPending ? 'Wird gespeichert…' : base ? 'Änderungen speichern' : repair ? 'Reparatur erstellen' : 'Aufgabe erstellen'}
        </button>
      </div>
    </form>
  )
}
