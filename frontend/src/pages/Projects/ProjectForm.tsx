import { useRef, useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useParams } from 'react-router-dom'
import { projectApi } from '../../services/api'
import { centsToPrice, priceToCents } from '../../services/federation'
import { wireError } from '../../services/moduleWire'
import { loadCustomers, NO_CUSTOMER } from '../../services/projects'
import { periodConflicts, shiftedMaterial, type PeriodConflict } from '../../services/projectPeriod'
import { useAuthStore } from '../../stores/authStore'
import { berlinInstant, clockTime, endInstant, startInstant } from '../../utils/berlinTime'
import { DateTimeInput } from '../../components/Form/DateTimeInput'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import ErrorState from '../../components/ErrorState/ErrorState'
import { toast } from '../../utils/toasts'
import { nextProjectStatuses, PROJECT_STATUS_OPTIONS, type Project, type ProjectInput, type ProjectStatus } from '../../types/project'
import type { CustomerRef } from '../../types/projectCreation'
import { CustomerSelect } from './CustomerSelect'
import { PeriodConflicts } from './PeriodConflicts'
import { isNoteJournal } from './projectNotes'
import '../Equipment/Equipment.scss'

const defaultColor = '#00d4ff'
type TextField = 'name' | 'project_number' | 'description' | 'contact_name' | 'contact_email' | 'contact_phone' | 'venue_name' | 'venue_address'
  | 'start_date' | 'end_date' | 'setup_date' | 'teardown_date' | 'color' | 'notes' | 'budget'
type Moment = 'start' | 'end' | 'setup' | 'teardown'
type Draft = Record<TextField | `${Moment}_time`, string> & { status: ProjectStatus }

const draftFrom = (project?: Project): Draft => ({
  name: project?.name ?? '', project_number: project?.project_number ?? '', description: project?.description ?? '',
  contact_name: project?.contact_name ?? '', contact_email: project?.contact_email ?? '', contact_phone: project?.contact_phone ?? '',
  venue_name: project?.venue_name ?? '', venue_address: project?.venue_address ?? '',
  start_date: project?.start_date ?? '', end_date: project?.end_date ?? '', setup_date: project?.setup_date ?? '', teardown_date: project?.teardown_date ?? '',
  start_time: clockTime(project?.start_at), end_time: clockTime(project?.end_at), setup_time: clockTime(project?.setup_at), teardown_time: clockTime(project?.teardown_at),
  color: project?.color || defaultColor, notes: project?.notes ?? '',
  budget: project?.budget ? centsToPrice(Math.round(project.budget * 100)) : '', status: project?.status ?? 'inquiry',
})

const isEnd = (name: Moment) => name === 'end' || name === 'teardown'
/** Zeitpunkt eines Felds mit Uhrzeit; leer heißt ganzer Tag. */
const exact = (draft: Draft, name: Moment) => {
  const date = draft[`${name}_date`], time = draft[`${name}_time`]
  return date && time ? berlinInstant(date, time, isEnd(name)) : ''
}

function problems(draft: Draft): Partial<Record<TextField, string>> {
  const found: Partial<Record<TextField, string>> = {}
  if (!draft.name.trim()) found.name = 'Bitte einen Projektnamen angeben.'
  if (!draft.start_date) found.start_date = 'Bitte ein Startdatum angeben.'
  for (const name of ['start', 'end', 'setup', 'teardown'] as const) {
    try { exact(draft, name) } catch (error) { found[`${name}_date`] = wireError(error) }
  }
  const at = (name: Moment) => {
    const bound = found[`${name}_date`] ? '' : exact(draft, name) || draft[`${name}_date`]
    return bound ? Date.parse(isEnd(name) ? endInstant(bound) : startInstant(bound)) : null
  }
  const start = at('start'), end = at('end'), setup = at('setup'), teardown = at('teardown')
  if (draft.start_date && draft.end_date && draft.end_date < draft.start_date) found.end_date = 'Das Enddatum darf nicht vor dem Startdatum liegen.'
  else if (start !== null && end !== null && end <= start) found.end_date = 'Das Ende muss nach dem Beginn liegen.'
  if (setup !== null && teardown !== null && teardown <= setup) found.teardown_date = 'Der Abbau muss nach dem Aufbau enden.'
  if (!/^#[0-9a-f]{6}$/i.test(draft.color)) found.color = 'Bitte eine Farbe wie #00d4ff angeben.'
  try { priceToCents(draft.budget) } catch (error) { found.budget = wireError(error) }
  return found
}

function ProjectFormFields({ project, initialCustomer }: { project?: Project; initialCustomer: CustomerRef | null }) {
  const navigate = useNavigate()
  const client = useQueryClient()
  const [draft, setDraft] = useState(() => draftFrom(project))
  const [customer, setCustomer] = useState(initialCustomer)
  const [errors, setErrors] = useState<Partial<Record<TextField, string>>>({})
  const [problem, setProblem] = useState('')
  const [conflicts, setConflicts] = useState<PeriodConflict[]>([])
  const operation = useRef({ payload: '', id: crypto.randomUUID() })
  const journal = isNoteJournal(project?.notes)

  const field = (name: TextField) => ({
    id: `project-${name}`, value: draft[name], error: errors[name],
    onChange: (event: { target: { value: string } }) => {
      const { value } = event.target
      setDraft(current => ({ ...current, [name]: value }))
      setErrors(current => ({ ...current, [name]: undefined }))
    },
  })
  const moment = (name: Moment) => ({
    id: `project-${name}_date`, date: draft[`${name}_date`], time: draft[`${name}_time`], error: errors[`${name}_date`],
    onDate: (value: string) => { setDraft(current => ({ ...current, [`${name}_date`]: value })); setErrors(current => ({ ...current, [`${name}_date`]: undefined })) },
    onTime: (value: string) => { setDraft(current => ({ ...current, [`${name}_time`]: value })); setErrors(current => ({ ...current, [`${name}_date`]: undefined })) },
  })
  const chooseCustomer = (next: CustomerRef | null) => {
    setCustomer(next)
    // Leere Kontaktfelder aus dem Kunden übernehmen; eigene Eingaben bleiben stehen.
    if (next) setDraft(current => ({ ...current, contact_email: current.contact_email || next.email, contact_phone: current.contact_phone || next.phone }))
  }

  const save = useMutation({
    mutationFn: async (input: ProjectInput) => {
      const payload = JSON.stringify(input)
      // Nach einer verlorenen Antwort muss derselbe Auftrag dieselbe Kennung behalten.
      if (operation.current.payload !== payload) operation.current = { payload, id: crypto.randomUUID() }
      const saved: unknown = project ? await projectApi.update(project.id, input, operation.current.id) : await projectApi.create(input)
      const id = saved && typeof saved === 'object' && 'id' in saved && typeof saved.id === 'string' ? saved.id : ''
      if (!id || project && id !== project.id) throw new Error('Das Speichern wurde nicht bestätigt. Bitte den Stand in der Projektliste prüfen.')
      return { id, material: shiftedMaterial(saved) }
    },
    onSuccess: async ({ id, material }) => {
      toast.success(project ? 'Projekt gespeichert' : 'Projekt erstellt', [draft.name.trim(), material].filter(Boolean).join(': '))
      await Promise.all(['project', 'project-list', 'projects-calendar', 'project-detail-notes', 'project-reservations', 'project-equipment', 'late-returns', 'equipment-availability', 'planning-availability', 'equipment-shortages'].map(key => client.invalidateQueries({ queryKey: [key] })))
      navigate(`/projects/${id}`)
    },
    onError: error => {
      const found = periodConflicts(error)
      setConflicts(found)
      setProblem(found.length ? 'Die neuen Zeiten wurden nicht gespeichert, weil Material fehlt.' : wireError(error))
    },
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    setConflicts([])
    const found = problems(draft)
    setErrors(found)
    if (Object.keys(found).length > 0) { setProblem('Bitte die markierten Felder prüfen.'); return }
    const text = (name: TextField) => draft[name].trim()
    save.mutate({
      name: text('name'), project_number: text('project_number'), description: text('description'), customer_id: customer?.id ?? (project ? NO_CUSTOMER : null),
      contact_name: text('contact_name'), contact_email: text('contact_email'), contact_phone: text('contact_phone'),
      venue_name: text('venue_name'), venue_address: text('venue_address'),
      start_date: draft.start_date, end_date: draft.end_date, setup_date: draft.setup_date, teardown_date: draft.teardown_date,
      start_at: exact(draft, 'start'), end_at: exact(draft, 'end'), setup_at: exact(draft, 'setup'), teardown_at: exact(draft, 'teardown'),
      color: draft.color, budget: priceToCents(draft.budget) ?? 0,
      ...(journal ? {} : { notes: text('notes') }),
      ...(!project || draft.status !== project.status ? { status: draft.status } : {}),
    })
  }

  return (
    <form onSubmit={submit} className="form-section" noValidate>
      {problem && <div className="error-message" role="alert">{problem}</div>}
      {conflicts.length > 0 && <PeriodConflicts conflicts={conflicts} />}
      <Input label="Projektname *" maxLength={255} placeholder="z. B. Firmenfeier Müller GmbH" {...field('name')} />
      <div className="form-moments">
        <DateTimeInput label="Startdatum *" timeLabel="Uhrzeit Mietbeginn" helperText="Beginn der Miete." {...moment('start')} />
        <DateTimeInput label="Enddatum" timeLabel="Uhrzeit Mietende" helperText="Ende der Miete. Ab dann ist das Material wieder frei." {...moment('end')} />
        <DateTimeInput label="Aufbau ab" timeLabel="Uhrzeit Aufbaubeginn" helperText="Nur wenn das Material schon vorher gebraucht wird." {...moment('setup')} />
        <DateTimeInput label="Abbau bis" timeLabel="Uhrzeit Abbauende" helperText="Nur wenn das Material erst später zurückkommt." {...moment('teardown')} />
      </div>
      <p className="form-helper">Uhrzeiten sind freiwillig, ohne Uhrzeit gilt der ganze Tag. Vom Aufbau bis zum Abbau ist das Material belegt, berechnet wird die Miete von Start bis Ende.</p>
      <CustomerSelect value={customer} onChange={chooseCustomer} />
      <div className="form-section__grid">
        <Input label="Ansprechpartner" {...field('contact_name')} />
        <Input type="email" label="E-Mail" {...field('contact_email')} />
        <Input type="tel" label="Telefon" {...field('contact_phone')} />
        <Select id="project-status" label="Status" value={draft.status} options={project ? nextProjectStatuses(project.status) : PROJECT_STATUS_OPTIONS}
          onChange={event => setDraft(current => ({ ...current, status: event.target.value as ProjectStatus }))} />
        <Input label="Projektnummer" maxLength={50} placeholder="Optional, eigene Zählung" {...field('project_number')} />
        <Input label="Veranstaltungsort" placeholder="z. B. Stadthalle" {...field('venue_name')} />
        <Input label="Adresse des Veranstaltungsorts" placeholder="Straße, PLZ Ort" {...field('venue_address')} />
        <Input label="Budget netto (€)" inputMode="decimal" placeholder="Leer = kein Budget" {...field('budget')} />
        <Input type="color" label="Farbe im Kalender" {...field('color')} />
      </div>
      <TextArea label="Beschreibung" rows={3} {...field('description')} />
      {journal
        ? <p className="form-helper">Die Notizen dieses Projekts werden im Reiter „Kommunikation“ geführt.</p>
        : <TextArea label="Notizen" rows={4} placeholder="Interne Notizen zum Projekt" {...field('notes')} />}
      <div className="form-section__footer">
        <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={() => navigate(-1)}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>
          {save.isPending ? 'Wird gespeichert…' : project ? 'Änderungen speichern' : 'Projekt erstellen'}
        </button>
      </div>
    </form>
  )
}

function ProjectFormPage() {
  const { id } = useParams<{ id: string }>()
  const session = useAuthStore(state => state.sessionId)
  // Erst mit Projekt und Kundenname anzeigen, damit nichts Unbekanntes überschrieben wird.
  const loaded = useQuery({
    queryKey: ['project', session, id, 'form'], enabled: !!id, gcTime: 0, refetchOnWindowFocus: false,
    queryFn: async () => {
      const project: Project = await projectApi.getById(id!)
      if (!project.customer_id) return { project, customer: null }
      const customer = (await loadCustomers([project.customer_id]))[project.customer_id]
      return { project, customer: customer ?? { id: project.customer_id, name: 'Gelöschter Kunde', email: '', phone: '' } }
    },
  })
  return (
    <div className="equipment-form-page">
      <div className="page-header"><h1 className="page-title">{id ? 'Projekt bearbeiten' : 'Neues Projekt'}</h1></div>
      {!id ? <ProjectFormFields initialCustomer={null} />
        : loaded.error ? <ErrorState title="Projekt konnte nicht geladen werden" description={wireError(loaded.error)} onRetry={() => void loaded.refetch()} />
        : loaded.data ? <ProjectFormFields key={loaded.data.project.id} project={loaded.data.project} initialCustomer={loaded.data.customer} />
        : <p role="status">Projekt wird geladen…</p>}
    </div>
  )
}

export default ProjectFormPage
