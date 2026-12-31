import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { DateTimeInput } from '../../components/Form/DateTimeInput'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { formatQuantity, quantityInput } from '../../services/finance'
import { quotesApi } from '../../services/invoices'
import { loadEquipment, searchEquipment } from '../../services/maintenance'
import { wireError } from '../../services/moduleWire'
import { createProjectFromQuote } from '../../services/projects'
import { ARTICLE_KINDS, type DocumentItem, type Quote } from '../../types/invoice'
import type { ProjectCreation, QuotePosition } from '../../types/projectCreation'
import { berlinInstant } from '../../utils/berlinTime'
import { Loaded } from '../Invoices/financeViews'
import { EquipmentPicker } from '../Maintenance/EquipmentPicker'
import { CreationResult } from '../Projects/CreationResult'
import { readPosition, rentalPeriod } from './quotePositions'
import '../../styles/modulePage.scss'

interface ProjectFromQuoteDialogProps { quote: Quote; onClose: () => void; onOpen: (projectId: string) => void }
/** automatic: Der Dienst teilt freie Geräte des Artikels zu. */
interface Assignment { equipmentId: string; pieces: string; automatic?: boolean }

// Darüber hinaus wird nicht mehr vorgeschlagen, damit das Öffnen nicht hunderte Suchen auslöst.
const maxSuggestions = 40

/** Nimmt das Gerät der Position. Ohne Verknüpfung gilt der Name, wenn genau ein Gerät so heißt. */
async function suggest(items: DocumentItem[]): Promise<Record<string, Assignment>> {
  const linked = await loadEquipment([...new Set(items.flatMap(item => item.equipment_id ?? []))])
  const rows = await Promise.all(items.map(async (item, index) => {
    const { name, pieces } = readPosition(item)
    if (item.article) return [item.id, { equipmentId: '', pieces: quantityInput(item.quantity), automatic: true }] as const
    if (item.equipment_id && item.equipment_id in linked) return [item.id, { equipmentId: item.equipment_id, pieces: String(pieces) }] as const
    const found = name && index < maxSuggestions ? (await searchEquipment(name)).items.filter(entry => entry.name.trim().toLowerCase() === name.toLowerCase()) : []
    return [item.id, { equipmentId: found.length === 1 ? found[0].id : '', pieces: String(pieces) }] as const
  }))
  return Object.fromEntries(rows)
}

export function ProjectFromQuoteDialog({ quote, onClose, onOpen }: ProjectFromQuoteDialogProps) {
  const [result, setResult] = useState<ProjectCreation | null>(null)
  const [busy, setBusy] = useState(false)
  const prepared = useQuery({
    queryKey: ['quote-project', quote.id], gcTime: 0, staleTime: Infinity, refetchOnWindowFocus: false,
    queryFn: async () => { const items = await quotesApi.items(quote.id); return { items, assignments: await suggest(items) } },
  })
  const close = busy ? () => undefined : onClose
  if (result) {
    return (
      <Modal isOpen onClose={onClose} title="Projekt aus Angebot" size="lg">
        <CreationResult result={result} />
        <div className="module-ui"><div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose}>Schließen</button>
          <button type="button" className="btn btn--primary" onClick={() => onOpen(result.project.id)}>Projekt öffnen</button>
        </div></div>
      </Modal>
    )
  }
  return (
    <Modal isOpen onClose={close} title={`Projekt aus ${quote.quote_number}`} size="lg">
      <Loaded query={prepared} failed="Positionen konnten nicht geladen werden">
        {data => <ProjectForm quote={quote} items={data.items} suggested={data.assignments} onBusy={setBusy} onClose={onClose} onDone={setResult} />}
      </Loaded>
    </Modal>
  )
}

interface ProjectFormProps {
  quote: Quote; items: DocumentItem[]; suggested: Record<string, Assignment>
  onBusy: (busy: boolean) => void; onClose: () => void; onDone: (result: ProjectCreation) => void
}

function ProjectForm({ quote, items, suggested, onBusy, onClose, onDone }: ProjectFormProps) {
  const client = useQueryClient()
  const [fields, setFields] = useState({ name: quote.subject || quote.customer_name, ...rentalPeriod(items), contact: '', email: quote.customer_email, venue: '', address: '' })
  const [assignments, setAssignments] = useState(suggested)
  const [problem, setProblem] = useState('')
  const field = (name: keyof typeof fields) => ({ id: `quote-project-${name}`, value: fields[name], onChange: (event: { target: { value: string } }) => { const { value } = event.target; setFields(current => ({ ...current, [name]: value })) } })
  const moment = (name: 'start' | 'end') => ({
    id: `quote-project-${name}`, date: fields[name], time: fields[`${name}Time`],
    onDate: (value: string) => setFields(current => ({ ...current, [name]: value })), onTime: (value: string) => setFields(current => ({ ...current, [`${name}Time`]: value })),
  })
  const assign = (id: string, change: Partial<Assignment>) => setAssignments(current => ({ ...current, [id]: { ...current[id], ...change } }))

  const create = useMutation({
    mutationFn: async (positions: QuotePosition[]) => {
      onBusy(true)
      const created = await createProjectFromQuote({
        quote_id: quote.id, quote_number: quote.quote_number, ...(quote.customer_id ? { customer_id: quote.customer_id } : {}),
        name: fields.name.trim(), start_date: fields.start, end_date: fields.end, ...(fields.startTime ? { start_at: berlinInstant(fields.start, fields.startTime) } : {}), ...(fields.endTime ? { end_at: berlinInstant(fields.end, fields.endTime, true) } : {}), contact_name: fields.contact.trim(), contact_email: fields.email.trim(),
        venue_name: fields.venue.trim(), venue_address: fields.address.trim(), positions,
      })
      await quotesApi.linkProject(quote.id, created.project.id)
      return created
    },
    // Erneutes Senden ist gefahrlos: Der Dienst legt je Angebot nur ein Projekt an.
    onError: error => setProblem(`${wireError(error)} Erneut senden legt kein zweites Projekt an.`),
    onSuccess: async created => {
      onDone(created)
      await Promise.all(['finance', 'project-list', 'projects-calendar'].map(key => client.invalidateQueries({ queryKey: [key] })))
    },
    onSettled: () => onBusy(false),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    if (!fields.name.trim()) { setProblem('Bitte einen Projektnamen angeben.'); return }
    if (!fields.start || !fields.end) { setProblem('Bitte Beginn und Ende angeben.'); return }
    if (fields.end < fields.start || fields.end === fields.start && fields.startTime && fields.endTime && fields.endTime <= fields.startTime) { setProblem('Das Ende liegt vor dem Beginn.'); return }
    const positions: QuotePosition[] = []
    for (const [index, item] of items.entries()) {
      const { equipmentId, pieces, automatic } = assignments[item.id]
      if (!equipmentId && !automatic) { positions.push({ description: item.description, quantity: item.quantity, unit: item.unit }); continue }
      if (!/^[1-9]\d{0,5}$/.test(pieces.trim())) { setProblem(`Position ${index + 1}: Bitte eine ganze Stückzahl ab 1 angeben.`); return }
      positions.push({ description: item.description, ...(automatic ? { article: item.article } : { equipment_id: equipmentId }), quantity: Number(pieces), unit: 'Stück' })
    }
    create.mutate(positions)
  }

  return (
    <form className="module-ui" onSubmit={submit} noValidate>
      <fieldset className="module-group module-group--plain" disabled={create.isPending}>
        <Input label="Projektname *" maxLength={255} {...field('name')} />
        <div className="form-moments">
          <DateTimeInput label="Beginn *" timeLabel="Uhrzeit Mietbeginn" {...moment('start')} />
          <DateTimeInput label="Ende *" timeLabel="Uhrzeit Mietende" {...moment('end')} />
        </div>
        <div className="module-grid">
          <Input label="Ansprechpartner" maxLength={255} {...field('contact')} />
          <Input type="email" label="E-Mail" maxLength={254} {...field('email')} />
          <Input label="Veranstaltungsort" maxLength={255} {...field('venue')} />
        </div>
        <TextArea label="Adresse des Veranstaltungsorts" rows={2} maxLength={500} {...field('address')} />
        <h3>Material reservieren</h3>
        <p className="module-hint">Je Position das passende Gerät wählen. Positionen ohne Gerät, etwa Anfahrt oder Personal, stehen danach in den Projektnotizen.</p>
        {items.map((item, index) => {
          const { equipmentId, pieces, automatic } = assignments[item.id]
          return (
            <fieldset key={item.id} className="module-group">
              <legend>Position {index + 1}: {item.description.split('\n')[0]} ({formatQuantity(item.quantity)} {item.unit})</legend>
              {automatic && item.article ? <p className="module-hint">{ARTICLE_KINDS[item.article.kind]}: Freie Geräte werden beim Anlegen automatisch zugeteilt. <button type="button" className="btn btn--secondary btn--sm" onClick={() => assign(item.id, { automatic: false })}>Gerät selbst wählen</button></p>
              : <EquipmentPicker value={equipmentId} label={`Gerät für Position ${index + 1}`} placeholder="Kein Gerät, nur Notiz" onChange={id => assign(item.id, { equipmentId: id })} />}
              {(equipmentId || automatic) && <Input id={`quote-project-pieces-${index}`} label="Stückzahl" inputMode="numeric" value={pieces} onChange={event => assign(item.id, { pieces: event.target.value })} />}
            </fieldset>
          )
        })}
      </fieldset>
      {problem && <div className="module-alert" role="alert">{problem}</div>}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" disabled={create.isPending} onClick={onClose}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={create.isPending}>{create.isPending ? 'Verfügbarkeit wird geprüft…' : 'Projekt anlegen'}</button>
      </div>
    </form>
  )
}
