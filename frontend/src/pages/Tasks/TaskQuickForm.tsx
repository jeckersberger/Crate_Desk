import { useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { wireError } from '../../services/moduleWire'
import { useAuthStore } from '../../stores/authStore'
import { NewTaskDialog, type TaskDraft } from './TaskDialog'
import { usePeople, useTaskChanges } from './useTasks'

/** Schnelles Anlegen mit Titel, Person und Tag; alles Weitere steht im Dialog. */
export function TaskQuickForm({ project }: { project?: { id: string; name: string } }) {
  const me = useAuthStore(state => state.user?.id) ?? ''
  const people = usePeople()
  const { save } = useTaskChanges()
  const [title, setTitle] = useState(''), [assignee, setAssignee] = useState(me), [date, setDate] = useState('')
  const [missing, setMissing] = useState(false), [detailed, setDetailed] = useState(false)
  // Solange die Namen laden, darf die Vorauswahl nicht ins Leere zeigen.
  const chosen = people.options.some(option => option.value === assignee) ? assignee : ''
  const draft: TaskDraft = { title: title.trim(), assignee_id: chosen || null, due_date: date, project_id: project?.id ?? null, project_name: project?.name }
  const reset = () => { setTitle(''); setDate(''); setMissing(false) }
  const submit = () => {
    if (!title.trim()) return setMissing(true)
    save.mutate({
      input: { title: title.trim(), description: '', status: 'open', priority: 'normal', assignee_id: chosen || null, due_date: date, due_time: '', project_id: project?.id ?? null, customer_id: null, equipment_id: null },
    }, { onSuccess: reset })
  }
  return (
    <section className="module-card" aria-label="Neue Aufgabe">
      <form className="task-quick" noValidate onSubmit={event => { event.preventDefault(); submit() }}>
        <Input id="quick-title" label="Was ist zu tun?" placeholder="Zum Beispiel: Kabel nachbestellen" maxLength={200} value={title} error={missing && !title.trim() ? 'Bitte kurz beschreiben, was zu tun ist.' : undefined} onChange={event => setTitle(event.target.value)} />
        <Select id="quick-assignee" label="Zuständig" placeholder="Noch niemand" value={chosen} options={people.options} error={people.problem} onChange={event => setAssignee(event.target.value)} />
        <Input id="quick-date" type="date" label="Fällig am" value={date} onChange={event => setDate(event.target.value)} />
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={() => setDetailed(true)}>Mehr Angaben</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird angelegt…' : 'Aufgabe anlegen'}</button>
        </div>
      </form>
      {save.error && <p role="alert" className="module-alert">{wireError(save.error)}</p>}
      {detailed && <NewTaskDialog draft={draft} onClose={() => { setDetailed(false); reset() }} />}
    </section>
  )
}
