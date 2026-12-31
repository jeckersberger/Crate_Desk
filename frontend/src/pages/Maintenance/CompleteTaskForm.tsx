import { useId, useState } from 'react'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'
import { maintenanceApi } from '../../services/maintenance'
import { wireError } from '../../services/moduleWire'
import type { MaintenanceTask, TaskCompletion } from '../../types/maintenance'
import { Checklist } from './Checklist'
import { Alert } from './maintenanceViews'
import { useSave } from './useMaintenance'

/** Eurobetrag in Cent ohne Gleitkommarechnung; null bei ungültiger Eingabe. */
function toCents(value: string): number | null {
  const match = /^(\d{1,9})(?:[.,](\d{1,2}))?$/.exec(value.trim() || '0')
  return match ? Number(match[1]) * 100 + Number((match[2] ?? '').padEnd(2, '0')) : null
}

export function CompleteTaskForm({ task, onSaved, onCancel }: { task: MaintenanceTask; onSaved: () => void; onCancel: () => void }) {
  const id = useId()
  const [base] = useState(task)
  const [checklist, setChecklist] = useState(base.checklist)
  const [notes, setNotes] = useState('')
  const [cost, setCost] = useState(base.cost ? (base.cost / 100).toFixed(2).replace('.', ',') : '')
  const [errors, setErrors] = useState<{ notes?: string; cost?: string }>({})
  const save = useSave((input: TaskCompletion) => maintenanceApi.completeTask(base, input), 'Aufgabe abgeschlossen', onSaved)
  const open = checklist.filter(item => !item.done).length

  function submit(event: React.FormEvent) {
    event.preventDefault()
    const cents = toCents(cost)
    const found: typeof errors = {}
    if (open && !notes.trim()) found.notes = 'Bitte begründen, warum Prüfpunkte offen bleiben.'
    if (cents === null) found.cost = 'Bitte einen Betrag wie 49,90 eingeben.'
    setErrors(found)
    if (cents !== null && !found.notes) save.mutate({ checklist, completion_notes: notes, cost: cents })
  }

  return (
    <form onSubmit={submit} noValidate>
      {save.error ? <Alert>{wireError(save.error)}</Alert> : null}
      {checklist.length > 0 && <Checklist items={checklist} onChange={setChecklist} />}
      <TextArea id={`${id}-notes`} label="Was wurde gemacht?" rows={4} value={notes} error={errors.notes} onChange={event => setNotes(event.target.value)} />
      <Input id={`${id}-cost`} inputMode="decimal" label="Kosten in Euro" value={cost} error={errors.cost} onChange={event => setCost(event.target.value)} />
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onCancel}>Zurück</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Aufgabe abschließen'}</button>
      </div>
    </form>
  )
}
