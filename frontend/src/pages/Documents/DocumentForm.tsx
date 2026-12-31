import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { projectApi } from '../../services/api'
import { ProjectSelect, type ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { DOCUMENT_TYPE_LABELS, type BusinessDocument, type DocumentInput } from '../../services/document'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'

/** Quotes and invoices are created in their own modules with real numbers and amounts. */
const CREATABLE_TYPES = ['delivery_note', 'return_note', 'packing_list', 'contract', 'other']

interface DocumentFormProps {
  initial?: BusinessDocument
  initialType?: string
  submitLabel: string
  pending: boolean
  error?: string
  onSubmit: (data: DocumentInput) => void
  onCancel: () => void
}

export function DocumentForm({ initial, initialType, submitLabel, pending, error, onSubmit, onCancel }: DocumentFormProps) {
  const [title, setTitle] = useState(initial?.title ?? '')
  const [number, setNumber] = useState(initial?.document_number ?? '')
  const [type, setType] = useState(initial?.type ?? (CREATABLE_TYPES.includes(initialType ?? '') ? initialType! : 'other'))
  const initialProject = initial?.reference_type === 'project' ? initial.reference_id : undefined
  const [project, setProject] = useState<ProjectChoice | null>(initialProject ? { id: initialProject, name: '' } : null)
  const [content, setContent] = useState(initial?.content ?? '')
  const [errors, setErrors] = useState<Record<string, string>>({})
  const linked = useQuery({ queryKey: ['project', initialProject], queryFn: () => projectApi.getById(initialProject!), enabled: !!initialProject })

  const types = CREATABLE_TYPES.includes(type) ? CREATABLE_TYPES : [type, ...CREATABLE_TYPES]
  const foreignReference = initial?.reference_id && initial.reference_type !== 'project' && !project

  const submit = (event: FormEvent) => {
    event.preventDefault()
    const problems: Record<string, string> = {}
    if (!title.trim()) problems.title = 'Name ist erforderlich'
    else if (title.trim().length > 255) problems.title = 'Höchstens 255 Zeichen'
    if (!number.trim()) problems.number = 'Dokumentnummer ist erforderlich'
    else if (number.trim().length > 100) problems.number = 'Höchstens 100 Zeichen'
    setErrors(problems)
    if (Object.keys(problems).length) return
    const reference = project
      ? { reference_id: project.id, reference_type: 'project' }
      : foreignReference ? { reference_id: initial.reference_id, reference_type: initial.reference_type } : {}
    onSubmit({
      title: title.trim(), type, document_number: number.trim(), ...reference,
      ...(initial?.template_id ? { template_id: initial.template_id } : {}),
      content, mime_type: initial?.mime_type ?? 'text/plain; charset=utf-8',
    })
  }

  return (
    <form onSubmit={submit} className="form-section" noValidate>
      {error && <div className="error-message" role="alert">{error}</div>}
      <h2 className="form-section__title">Dokumentdaten</h2>
      <div className="form-section__grid">
        <Input id="document-title" label="Name *" value={title} onChange={event => setTitle(event.target.value)} placeholder="z. B. Lieferschein Stadtfest" error={errors.title} />
        <Input id="document-number" label="Dokumentnummer *" value={number} onChange={event => setNumber(event.target.value)} placeholder="z. B. LS-2026-001" error={errors.number} />
        <div className="form-group">
          <label className="form-label" htmlFor="document-type">Dokumenttyp</label>
          <select id="document-type" className="form-select" value={type} onChange={event => setType(event.target.value)}>
            {types.map(value => <option key={value} value={value}>{DOCUMENT_TYPE_LABELS[value] ?? value}</option>)}
          </select>
        </div>
        <ProjectSelect id="document-project" label="Projekt" value={project && { ...project, name: project.name || linked.data?.name || 'Bisheriges Projekt' }} onChange={setProject} />
      </div>
      <TextArea id="document-content" label="Inhalt" value={content} onChange={event => setContent(event.target.value)} placeholder="Text des Dokuments" rows={10} />
      {!initial && <p className="page-subtitle">Angebote und Rechnungen entstehen unter <Link to="/quotes">Angebote</Link> und <Link to="/invoices">Rechnungen</Link>. PDF- oder Bilddateien können Sie nach dem Speichern anhängen.</p>}
      <div className="form-section__footer">
        <button type="button" className="btn btn--secondary" onClick={onCancel}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={pending}>{pending ? 'Wird gespeichert …' : submitLabel}</button>
      </div>
    </form>
  )
}
