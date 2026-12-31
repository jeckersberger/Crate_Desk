import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../../components/Form/Input'
import { Select } from '../../../components/Form/Select'
import { TextArea } from '../../../components/Form/TextArea'
import { Modal } from '../../../components/Modal/Modal'
import { ProjectSelect, type ProjectChoice } from '../../../components/ProjectSelect/ProjectSelect'
import { POSITIONS } from '../../../services/crew'
import { federationService } from '../../../services/federation'
import { federationConnections } from '../../../services/federationConnections'
import { parseMoney } from '../../../services/finance'
import { loanService, type LoanRequest } from '../../../services/loans'
import { wireError } from '../../../services/moduleWire'
import type { Loan, LoanLine } from '../../../types/loan'
import { toast } from '../../../utils/toasts'
import { projectPeriodInput, readPeriod } from './period'
import { PeriodFields } from './PeriodFields'
import './loans.scss'

const MAX_ROWS = 20
interface Row { id: string; activity: string; count: string; price: string }
const emptyRow = (): Row => ({ id: crypto.randomUUID(), activity: '', count: '1', price: '' })
const venueOf = (project?: ProjectChoice | null) => [project?.venue_name, project?.venue_address].filter(Boolean).join(', ').slice(0, 300)

function readRow({ id, activity, count, price }: Row): LoanLine {
  const name = activity.trim(), quantity = /^\d{1,3}$/.test(count.trim()) ? Number(count) : 0, cents = price.trim() ? parseMoney(price) : null
  if (!name) throw new Error('Bitte für jede Zeile eine Tätigkeit angeben.')
  if (quantity < 1 || quantity > 100) throw new Error(`Bitte für „${name}“ eine Anzahl von 1 bis 100 angeben.`)
  if (price.trim() && (cents === null || cents < 0)) throw new Error(`Der Preis für „${name}“ ist ungültig.`)
  return { kind: 'staff', id, name, unit: 'Person', quantity, pieces: 1, price: cents, seen: null }
}

/** Partner, bei denen eine Anfrage ankommt. */
async function connectedPartners() {
  const [partners, connections] = await Promise.all([federationService.partners(), federationConnections.list()])
  const reachable = new Set(connections.filter(connection => connection.state === 'connected' || connection.state === 'unreachable').map(connection => connection.id))
  return partners.filter(partner => reachable.has(partner.id))
}

/** Fragt bei einem verbundenen Partner Leute für eine Tätigkeit an, auf die Minute genau. */
export function StaffRequest({ project: preset, onClose, onSent }: { project?: ProjectChoice | null; onClose: () => void; onSent?: (loan: Loan) => void }) {
  const client = useQueryClient()
  const partners = useQuery({ queryKey: ['federation', 'connected-partners'], queryFn: connectedPartners, staleTime: 0 })
  // Bleibt gleich: Noch einmal senden legt keine zweite Anfrage an.
  const [id] = useState(() => crypto.randomUUID())
  const [partner, setPartner] = useState(''), [project, setProject] = useState<ProjectChoice | null>(preset ?? null)
  const [period, setPeriod] = useState(() => projectPeriodInput(preset)), [place, setPlace] = useState(() => venueOf(preset))
  const [rows, setRows] = useState<Row[]>(() => [emptyRow()]), [note, setNote] = useState(''), [problem, setProblem] = useState('')
  const only = partners.data?.length === 1 ? partners.data[0].id : '', chosen = partner || only
  const edit = (row: string, change: Partial<Row>) => setRows(rows.map(entry => entry.id === row ? { ...entry, ...change } : entry))
  const chooseProject = (next: ProjectChoice | null) => {
    setProject(next)
    if (next && !period.from && !period.until) setPeriod(projectPeriodInput(next))
    if (next && !place.trim()) setPlace(venueOf(next))
  }
  const send = useMutation({
    mutationFn: (request: LoanRequest) => loanService.create(request),
    onSuccess: loan => {
      void client.invalidateQueries({ queryKey: ['federation'] })
      toast.success('Personalanfrage verschickt', loan.partner_name)
      onClose()
      onSent?.(loan)
    },
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    try {
      if (!chosen) throw new Error('Bitte eine Partnerfirma auswählen.')
      if (!project) throw new Error('Bitte ein Projekt auswählen.')
      send.mutate({ id, partner_id: chosen, project_id: project.id, note: note.trim(), terms: { ...readPeriod(period), place: place.trim(), lines: rows.map(readRow) } })
    } catch (error) { setProblem(wireError(error)) }
  }
  return (
    <Modal isOpen onClose={send.isPending ? () => undefined : onClose} title="Personal anfragen" size="lg">
      <form className="module-ui staff-request" onSubmit={submit} noValidate>
        {partners.error && <p className="module-alert" role="alert">Die Partnerfirmen konnten nicht geladen werden. {wireError(partners.error)}</p>}
        {partners.data?.length === 0 && <p className="module-alert" role="status">Es ist noch kein Partner verbunden. Verbinden Sie eine Partnerfirma unter „Partner & Zumietung“, Reiter „Partnerfirmen“.</p>}
        <fieldset className="module-group module-group--plain" disabled={send.isPending}>
          <div className="module-grid">
            <Select id="staff-partner" label="Partnerfirma *" placeholder={partners.isPending ? 'Wird geladen…' : 'Bitte wählen'} value={chosen} onChange={event => setPartner(event.target.value)}
              options={(partners.data ?? []).map(entry => ({ value: entry.id, label: entry.partner_name }))} />
            <ProjectSelect id="staff-project" label="Für welches Projekt? *" value={project} onChange={chooseProject} />
            <PeriodFields id="staff-period" value={period} onChange={setPeriod} />
            <div className="staff-place"><Input id="staff-place" label="Einsatzort" maxLength={300} value={place} onChange={event => setPlace(event.target.value)} /></div>
          </div>
          {rows.map((row, index) => (
            <div key={row.id} className="loan-edit staff-row" role="group" aria-label={`Tätigkeit ${index + 1}`}>
              <Input label="Tätigkeit *" list="staff-activities" maxLength={100} placeholder="z. B. Lichttechniker" value={row.activity} onChange={event => edit(row.id, { activity: event.target.value })} />
              <Input label="Anzahl" inputMode="numeric" value={row.count} onChange={event => edit(row.id, { count: event.target.value })} />
              <Input label="Preis je Person netto (€)" inputMode="decimal" placeholder="offen" value={row.price} onChange={event => edit(row.id, { price: event.target.value })} />
              {rows.length > 1 && <button type="button" className="btn btn--secondary btn--sm" aria-label={`Tätigkeit ${index + 1} entfernen`} onClick={() => setRows(rows.filter(entry => entry.id !== row.id))}>Entfernen</button>}
            </div>
          ))}
          <datalist id="staff-activities">{POSITIONS.map(name => <option key={name} value={name} />)}</datalist>
          <div className="module-actions"><button type="button" className="btn btn--secondary" disabled={rows.length >= MAX_ROWS} onClick={() => setRows([...rows, emptyRow()])}>Weitere Tätigkeit</button></div>
          <p className="module-hint">Der Preis gilt je Person für den ganzen Einsatz. Bleibt er offen, nennt ihn der Partner.</p>
          <TextArea id="staff-note" label="Nachricht an den Partner (freiwillig)" rows={2} maxLength={2000} value={note} onChange={event => setNote(event.target.value)} />
          <p className="module-hint">Der Partner sieht Tätigkeit, Anzahl, Zeitraum, Ort, Preis und diese Nachricht, nicht den Namen des Projekts. Schreiben Sie bitte keine Namen von Mitarbeitern hinein. Wen der Partner schickt, erfahren Sie nur, wenn er es Ihnen selbst sagt.</p>
        </fieldset>
        {problem && <p className="module-alert" role="alert">{problem}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={send.isPending} onClick={onClose}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={send.isPending || !partners.data?.length}>{send.isPending ? 'Wird gesendet…' : 'Anfrage senden'}</button>
        </div>
      </form>
    </Modal>
  )
}
