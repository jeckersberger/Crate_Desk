import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { userApi } from '../../services/auth'
import { wireError } from '../../services/moduleWire'
import { workflowService } from '../../services/workflow'
import type { WorkflowDefinition, WorkflowStep } from '../../types/workflow'
import { toast } from '../../utils/toasts'

type DraftStep = WorkflowStep & { key: string }
const draft = (step?: WorkflowStep): DraftStep => ({ name: '', description: '', notify_user_id: null, notify_user_name: '', ...step, key: crypto.randomUUID() })
const MAX_STEPS = 50

export function DefinitionForm({ definition, onClose }: { definition?: WorkflowDefinition; onClose: () => void }) {
  const client = useQueryClient()
  const users = useQuery({ queryKey: ['workflow', 'users'], queryFn: userApi.list })
  const [name, setName] = useState(definition?.name ?? '')
  const [description, setDescription] = useState(definition?.description ?? '')
  const [steps, setSteps] = useState(() => definition?.steps.length ? definition.steps.map(draft) : [draft()])
  const [problem, setProblem] = useState('')
  const patch = (key: string, change: Partial<WorkflowStep>) => setSteps(current => current.map(step => step.key === key ? { ...step, ...change } : step))
  const move = (index: number, offset: number) => setSteps(current => {
    const next = [...current]
    ;[next[index], next[index + offset]] = [next[index + offset], next[index]]
    return next
  })

  const save = useMutation({
    mutationFn: () => workflowService.saveDefinition({
      name: name.trim(), description: description.trim(),
      steps: steps.map(step => ({ name: step.name.trim(), description: step.description.trim(), notify_user_id: step.notify_user_id })),
    }, definition?.id),
    onSuccess: async saved => {
      toast.success(definition ? 'Definition gespeichert' : 'Definition angelegt', saved.name)
      await client.invalidateQueries({ queryKey: ['workflow'] })
      onClose()
    },
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!name.trim()) return setProblem('Bitte einen Namen angeben.')
    if (steps.some(step => !step.name.trim())) return setProblem('Jeder Schritt braucht eine Bezeichnung.')
    setProblem('')
    save.mutate()
  }

  const active = (users.data ?? []).filter(user => user.is_active).map(user => ({ value: user.id, label: `${user.first_name} ${user.last_name}`.trim() || user.email }))
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={definition ? 'Definition bearbeiten' : 'Definition anlegen'} size="lg">
      <form className="module-ui" onSubmit={submit} noValidate>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        <div>
          <Input id="workflow-name" label="Name *" maxLength={255} value={name} onChange={event => setName(event.target.value)} />
          <TextArea id="workflow-description" label="Beschreibung" rows={2} maxLength={2000} value={description} onChange={event => setDescription(event.target.value)} />
        </div>
        {users.error && <p className="module-hint">Die Benutzerliste konnte nicht geladen werden: {wireError(users.error)}</p>}
        {steps.map((step, index) => (
          <fieldset key={step.key} className="module-card" aria-label={`Schritt ${index + 1}`}>
            <div className="module-head">
              <h3>Schritt {index + 1}</h3>
              <div className="module-actions">
                <button type="button" className="btn btn--secondary btn--sm" disabled={index === 0} aria-label={`Schritt ${index + 1} nach oben`} onClick={() => move(index, -1)}>↑</button>
                <button type="button" className="btn btn--secondary btn--sm" disabled={index === steps.length - 1} aria-label={`Schritt ${index + 1} nach unten`} onClick={() => move(index, 1)}>↓</button>
                <button type="button" className="btn btn--secondary btn--sm" disabled={steps.length === 1} aria-label={`Schritt ${index + 1} entfernen`} onClick={() => setSteps(current => current.filter(item => item.key !== step.key))}>Entfernen</button>
              </div>
            </div>
            <div className="module-grid">
              <Input id={`step-name-${index}`} label="Bezeichnung *" maxLength={200} value={step.name} onChange={event => patch(step.key, { name: event.target.value })} />
              <Select id={`step-notify-${index}`} label="Zuständig (wird in CrateDesk benachrichtigt)" placeholder="Niemanden" value={step.notify_user_id ?? ''}
                options={step.notify_user_id && !active.some(user => user.value === step.notify_user_id) ? [{ value: step.notify_user_id, label: step.notify_user_name || 'Gespeicherte Person' }, ...active] : active}
                onChange={event => patch(step.key, { notify_user_id: event.target.value || null })} />
            </div>
            <TextArea id={`step-description-${index}`} label="Hinweis" rows={2} maxLength={1000} value={step.description} onChange={event => patch(step.key, { description: event.target.value })} />
          </fieldset>
        ))}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={steps.length >= MAX_STEPS} onClick={() => setSteps(current => [...current, draft()])}>Schritt hinzufügen</button>
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={save.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Definition speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
