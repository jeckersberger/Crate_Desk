import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../../components/Form/Input'
import { TextArea } from '../../../components/Form/TextArea'
import { Modal } from '../../../components/Modal/Modal'
import { ProjectSelect, type ProjectChoice } from '../../../components/ProjectSelect/ProjectSelect'
import { counted } from '../../../services/finance'
import { linesTotal, loanService, refKey, sameItem } from '../../../services/loans'
import { wireError } from '../../../services/moduleWire'
import type { LoanLine, OfferedItem, OfferQuery, PartnerOffer } from '../../../types/loan'
import { spanText } from '../../../utils/berlinTime'
import { priceText } from './loanText'
import { periodInput, projectPeriodInput, readPeriod } from './period'
import { PeriodFields } from './PeriodFields'
import './loans.scss'

export interface PartnerSearchPreset { search?: string; quantity?: number; project?: ProjectChoice | null; /** Zeitpunkte, wenn der Bedarf nicht den ganzen Projektzeitraum umfasst. */ from?: string; until?: string }
interface Request { id: string; partner_id: string; partner_name: string; lines: LoanLine[]; sent: boolean; problem: string }

function Hit({ item, chosen, onAdd }: { item: OfferedItem; chosen?: LoanLine; onAdd: () => void }) {
  const none = item.available === 0
  return (
    <li>
      <div><strong>{item.name}</strong>
        <small className={item.available < item.quantity ? 'is-short' : undefined}>{none ? 'Im Zeitraum nicht frei' : item.available < item.quantity ? `Nur ${item.available} von ${item.quantity} ${item.unit} frei` : `${item.quantity} ${item.unit} frei`}</small>
        {item.contents.length > 0 && <small>Dazu gehört: {item.contents.map(content => `${content.quantity} × ${content.name}`).join(', ')}</small>}</div>
      <span>{item.price === null ? 'Preis auf Anfrage' : `${priceText(item.price)} je ${item.unit}`}<small>netto, ganzer Zeitraum</small></span>
      <button type="button" className="btn btn--secondary btn--sm" aria-label={`${item.name} ${chosen ? 'schon ausgewählt' : 'auswählen'}`} disabled={none || !!chosen} onClick={onAdd}>{chosen ? 'Ausgewählt' : 'Auswählen'}</button>
    </li>
  )
}

/** Fragt alle verbundenen Partner gleichzeitig und sammelt Positionen, bis je Partner eine Anfrage hinausgeht. */
export function PartnerSearch({ preset, onClose }: { preset?: PartnerSearchPreset; onClose: () => void }) {
  const client = useQueryClient()
  const [project, setProject] = useState<ProjectChoice | null>(preset?.project ?? null)
  const [period, setPeriod] = useState(() => preset?.from && preset.until ? periodInput(preset.from, preset.until) : projectPeriodInput(preset?.project))
  const [search, setSearch] = useState(preset?.search ?? ''), [quantity, setQuantity] = useState(String(preset?.quantity ?? 1))
  const [offers, setOffers] = useState<{ query: OfferQuery; partners: PartnerOffer[] } | null>(null)
  const [requests, setRequests] = useState<Request[]>([]), [note, setNote] = useState(''), [problem, setProblem] = useState('')
  const collected = requests.length > 0, sent = collected && requests.every(request => request.sent), begun = requests.some(request => request.sent)

  const ask = useMutation({
    mutationFn: async (query: OfferQuery) => ({ query, partners: await loanService.search(query) }),
    onMutate: () => { setProblem(''); setOffers(null) }, onSuccess: setOffers, onError: error => setProblem(wireError(error)),
  })
  const more = useMutation({
    mutationFn: async ({ query, partner, page }: { query: OfferQuery; partner: string; page: number }) => (await loanService.search({ ...query, page }, [partner]))[0],
    onSuccess: next => next && setOffers(current => current && { ...current, partners: current.partners.map(offer => offer.partner_id !== next.partner_id ? offer
      : next.error ? { ...offer, error: next.error } : { ...offer, total: next.total, items: [...offer.items, ...next.items.filter(item => !offer.items.some(sameItem(item)))] }) }),
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    try {
      const count = Number(quantity)
      if (!Number.isInteger(count) || count < 1 || count > 1000) throw new Error('Bitte eine ganze Menge von 1 bis 1000 angeben.')
      ask.mutate({ ...readPeriod(period), search: search.trim(), quantity: count, page: 1 })
    } catch (error) { setProblem(wireError(error)) }
  }
  const chooseProject = (next: ProjectChoice | null) => {
    setProject(next)
    // Eigene Eingaben bleiben stehen; schon Gesammeltes gilt für seinen Zeitraum.
    if (next && !collected && !period.from && !period.until) setPeriod(projectPeriodInput(next))
  }
  const add = (offer: PartnerOffer, item: OfferedItem) => {
    const line: LoanLine = { kind: item.kind, id: item.id, name: item.name, unit: item.unit, quantity: Math.min(item.quantity, item.available), pieces: item.pieces, price: item.price, seen: null }
    setRequests(current => current.some(request => request.partner_id === offer.partner_id)
      ? current.map(request => request.partner_id === offer.partner_id ? { ...request, lines: [...request.lines, line] } : request)
      : [...current, { id: crypto.randomUUID(), partner_id: offer.partner_id, partner_name: offer.partner_name, lines: [line], sent: false, problem: '' }])
  }
  const remove = (partner: string, line: LoanLine) => setRequests(current => current
    .map(request => request.partner_id === partner ? { ...request, lines: request.lines.filter(item => !sameItem(line)(item)) } : request).filter(request => request.lines.length > 0))

  const send = useMutation({
    mutationFn: async () => {
      const terms = readPeriod(period)
      // Die Kennung bleibt gleich: Noch einmal senden legt keine zweite Anfrage an.
      for (const request of requests.filter(entry => !entry.sent)) {
        let failed = ''
        try { await loanService.create({ id: request.id, partner_id: request.partner_id, project_id: project!.id, note: note.trim(), terms: { ...terms, lines: request.lines } }) }
        catch (error) { failed = wireError(error) }
        setRequests(current => current.map(entry => entry.id === request.id ? { ...entry, sent: !failed, problem: failed } : entry))
      }
    },
    onSettled: () => client.invalidateQueries({ queryKey: ['federation'] }),
    onError: error => setProblem(wireError(error)),
  })

  const found = offers?.partners.filter(offer => !offer.error) ?? [], silent = offers?.partners.filter(offer => offer.error) ?? []
  return (
    <Modal isOpen onClose={send.isPending ? () => undefined : onClose} title="Beim Partner suchen" size="lg">
      <div className="module-ui partner-search">
        {!sent && <form onSubmit={submit} noValidate>
          <fieldset className="module-group module-group--plain" disabled={send.isPending}>
            <div className="module-grid">
              <ProjectSelect id="loan-project" label="Für welches Projekt? *" value={project} onChange={chooseProject} />
              <Input id="loan-search" label="Was suchen Sie?" type="search" maxLength={100} value={search} placeholder="Leer = alles Freigegebene" onChange={event => setSearch(event.target.value)} />
              <PeriodFields id="loan-period" value={period} disabled={collected} onChange={setPeriod} />
              <Input id="loan-quantity" label="Menge" type="number" min={1} max={1000} value={quantity} onChange={event => setQuantity(event.target.value)} />
            </div>
            {collected && <p className="module-hint">Der Zeitraum gilt für alle ausgewählten Geräte. Um ihn zu ändern, nehmen Sie die Auswahl zuerst heraus.</p>}
            <div className="module-actions"><button type="submit" className={`btn btn--${collected ? 'secondary' : 'primary'}`} disabled={ask.isPending}>{ask.isPending ? 'Partner werden gefragt…' : 'Suchen'}</button></div>
          </fieldset>
        </form>}
        {problem && <p className="module-alert" role="alert">{problem}</p>}
        {!sent && offers && offers.partners.length === 0 && <p className="module-hint">Es ist noch kein Partner verbunden. Verbinden Sie eine Partnerfirma unter „Partner & Zumietung“, Reiter „Partnerfirmen“.</p>}
        {!sent && found.map(offer => (
          <section key={offer.partner_id} className="partner-hits" aria-label={offer.partner_name}>
            <h3>{offer.partner_name}</h3>
            {offer.items.length === 0 ? <p className="module-hint">Nichts Passendes freigegeben.</p> : <ul>{offer.items.map(item =>
              <Hit key={refKey(item)} item={item} chosen={requests.find(request => request.partner_id === offer.partner_id)?.lines.find(sameItem(item))} onAdd={() => add(offer, item)} />)}</ul>}
            {offers && offer.total > offer.items.length && offer.items.length > 0 && <button type="button" className="btn btn--secondary btn--sm" disabled={more.isPending}
              onClick={() => more.mutate({ query: offers.query, partner: offer.partner_id, page: Math.floor(offer.items.length / 25) + 1 })}>{`Weitere Treffer von ${offer.partner_name} (${offer.items.length} von ${offer.total})`}</button>}
          </section>
        ))}
        {!sent && silent.length > 0 && <div className="module-alert" role="status"><strong>Ohne Antwort</strong><ul>{silent.map(offer => <li key={offer.partner_id}>{offer.partner_name}: {offer.error}</li>)}</ul></div>}

        {collected && <section className="partner-basket" aria-label="Ihre Auswahl">
          <h3>{sent ? 'Angefragt' : 'Ihre Auswahl'}</h3>
          <p className="module-hint">{(() => { try { const { from, until } = readPeriod(period); return spanText(from, until) } catch { return '' } })()}{project && ` · ${project.name}`}</p>
          {requests.map(request => {
            const total = linesTotal({ from: '', until: '', lines: request.lines })
            return (
              <div key={request.id} className="module-card" role="group" aria-label={`Anfrage an ${request.partner_name}`}>
                <h3>{request.partner_name}</h3>
                <ul>{request.lines.map(line => <li key={refKey(line)}><span>{line.quantity} × {line.name}</span><span>{priceText(line.price === null ? null : line.price * line.quantity)}</span>
                  {!request.sent && <button type="button" className="btn btn--secondary btn--sm" aria-label={`${line.name} herausnehmen`} disabled={send.isPending} onClick={() => remove(request.partner_id, line)}>Entfernen</button>}</li>)}</ul>
                <p>{total === null ? 'Den Preis nennt der Partner.' : `Zusammen ${priceText(total)} netto`}</p>
                {request.sent && <p role="status">Anfrage ist verschickt.</p>}
                {request.problem && <p className="module-alert" role="alert">{request.problem}</p>}
              </div>
            )
          })}
          {sent ? <p className="module-hint">Sobald ein Partner antwortet, bekommen Sie eine Benachrichtigung. Nach seiner Zusage stehen die Geräte als Leihgeräte in Ihrem Bestand und im Projekt. War ein eigenes Gerät dafür zu viel eingeplant, verringern Sie dort dessen Menge.</p> : <>
            <TextArea id="loan-note" label="Nachricht an die Partner (freiwillig)" rows={2} maxLength={2000} value={note} disabled={send.isPending || begun} onChange={event => setNote(event.target.value)} />
            <p className="module-hint">Die Partner sehen Ihre Geräteauswahl, den Zeitraum und diese Nachricht, nicht den Namen des Projekts.</p>
          </>}
          <div className="module-actions">
            {sent ? <button type="button" className="btn btn--primary" onClick={onClose}>Fertig</button>
              : <button type="button" className="btn btn--primary" disabled={!project || send.isPending} onClick={() => send.mutate()}>{send.isPending ? 'Wird gesendet…' : requests.length === 1 ? 'Anfrage senden' : `${counted(requests.length, 'Anfrage', 'Anfragen')} senden`}</button>}
          </div>
          {!sent && !project && <p className="module-hint">Bitte oben das passende Projekt auswählen.</p>}
        </section>}
      </div>
    </Modal>
  )
}
