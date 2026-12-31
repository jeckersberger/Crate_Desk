import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { ProjectSelect, type ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { wireError } from '../../services/moduleWire'
import { workflowService } from '../../services/workflow'
import type { WorkflowInstance } from '../../types/workflow'
import { toast } from '../../utils/toasts'

interface StartFormProps {
  definitionId?: string
  onClose: () => void
  onStarted: (instance: WorkflowInstance) => void
}

export function StartForm({ definitionId = '', onClose, onStarted }: StartFormProps) {
  const client = useQueryClient()
  const definitions = useQuery({ queryKey: ['workflow', 'definitions'], queryFn: workflowService.definitions })
  const [definition, setDefinition] = useState(definitionId)
  const [project, setProject] = useState<ProjectChoice | null>(null)
  const [label, setLabel] = useState('')
  const [notes, setNotes] = useState('')
  const [problem, setProblem] = useState('')
  const start = useMutation({
    mutationFn: () => workflowService.start({
      definition_id: definition, reference_type: project ? 'project' : '', reference_id: project?.id ?? null,
      reference_label: project ? '' : label.trim(), notes: notes.trim(),
    }),
    onSuccess: async saved => {
      toast.success('Ablauf gestartet', saved.definition_name)
      await client.invalidateQueries({ queryKey: ['workflow'] })
      onClose()
      onStarted(saved)
    },
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!definition) return setProblem('Bitte eine Definition auswählen.')
    setProblem('')
    start.mutate()
  }
  const choices = (definitions.data ?? []).filter(item => item.is_active && item.steps.length > 0)
  return (
    <Modal isOpen onClose={start.isPending ? () => undefined : onClose} title="Ablauf starten">
      <form className="module-ui" onSubmit={submit} noValidate>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        <div>
          <Select id="start-definition" label="Definition *" placeholder={definitions.isPending ? 'Wird geladen…' : 'Bitte wählen'} value={definition}
            error={definitions.error ? wireError(definitions.error) : undefined} options={choices.map(item => ({ value: item.id, label: item.name }))} onChange={event => setDefinition(event.target.value)} />
          <ProjectSelect id="start-project" label="Projekt" value={project} onChange={setProject} />
          {!project && <Input id="start-label" label="Oder freie Bezeichnung" maxLength={255} placeholder="z. B. Lager Nord, Mai" value={label} onChange={event => setLabel(event.target.value)} />}
          <TextArea id="start-notes" label="Notizen" rows={2} maxLength={2000} value={notes} onChange={event => setNotes(event.target.value)} />
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={start.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={start.isPending}>{start.isPending ? 'Wird gestartet…' : 'Ablauf starten'}</button>
        </div>
      </form>
    </Modal>
  )
}
