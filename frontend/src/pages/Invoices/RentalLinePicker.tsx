import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { DateTimeInput } from '../../components/Form/DateTimeInput'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { SearchPicker, type PickerItem } from '../../components/SearchPicker/SearchPicker'
import { equipmentBundleApi } from '../../services/api'
import { counted, formatMoney, formatPercent, today } from '../../services/finance'
import { wireError } from '../../services/moduleWire'
import { freeRentals } from '../../services/rentalAvailability'
import { priceRentals, type RentalRequest } from '../../services/rentalPrices'
import { berlinInstant, clockTime, endInstant, startInstant } from '../../utils/berlinTime'
import { EquipmentPicker } from '../Projects/tabs/EquipmentPicker'
import { emptyLine, type DocumentDraft, type DraftLine } from './documentDraft'
import { rentalLine } from './rentalLines'

type Kind = RentalRequest['kind']
const KINDS = [{ value: 'equipment', label: 'Gerät' }, { value: 'bundle', label: 'Set' }]

/** Der Dienst kennt keine Suche nach Sets; die Liste ist kurz und wird hier gefiltert. */
const findBundles = async (term: string) => {
  const search = term.toLowerCase()
  const items = (await equipmentBundleApi.list()).filter(bundle => bundle.is_active && bundle.name.toLowerCase().includes(search))
    .map((bundle): PickerItem => ({ id: bundle.id, name: bundle.name, detail: bundle.description }))
  return { items, total: items.length }
}

function Availability({ request }: { request: RentalRequest }) {
  const { kind, id, start, end, quantity } = request
  const free = useQuery({ queryKey: ['rental-availability', kind, id, start, end], queryFn: () => freeRentals(request), retry: false })
  if (free.isPending) return <p role="status">Verfügbarkeit wird geprüft…</p>
  if (free.error) return <p role="alert">Verfügbarkeit unbekannt: {wireError(free.error)}</p>
  const text = `Im Zeitraum frei: ${kind === 'bundle' ? counted(free.data, 'Set', 'Sets') : `${free.data} Stück`}`
  return free.data >= quantity ? <p>{text}</p> : <p className="module-alert" role="alert">{text}. Für {quantity} reicht der Bestand nicht; die Position kann trotzdem hinzugefügt werden.</p>
}

interface PickerProps { draft: DocumentDraft; disabled: boolean; onAdd: (line: DraftLine) => void; onClose: () => void }

/** Wählt ein Gerät oder Set und schlägt den Mietpreis samt freier Menge für den Zeitraum vor. */
export function RentalLinePicker({ draft, disabled, onAdd, onClose }: PickerProps) {
  const [kind, setKind] = useState<Kind>('equipment')
  const [choice, setChoice] = useState<PickerItem | null>(null)
  const [start, setStart] = useState(draft.project?.start_date?.slice(0, 10) || today())
  const [end, setEnd] = useState(draft.project?.end_date?.slice(0, 10) || start)
  const [times, setTimes] = useState({ start: clockTime(draft.project?.start_at), end: clockTime(draft.project?.end_at) })
  const [quantity, setQuantity] = useState('1')
  const [added, setAdded] = useState('')

  const count = /^\d{1,6}$/.test(quantity.trim()) ? Number(quantity) : 0
  let period = { start, end }, wrong = !start || !end || end < start ? 'Das Mietende darf nicht vor dem Mietbeginn liegen.' : ''
  if (!wrong) try {
    period = { start: times.start ? berlinInstant(start, times.start) : start, end: times.end ? berlinInstant(end, times.end, true) : end }
    if (Date.parse(endInstant(period.end)) <= Date.parse(startInstant(period.start))) wrong = 'Das Mietende muss nach dem Mietbeginn liegen.'
  } catch (error) { wrong = wireError(error) }
  const problem = wrong || (count < 1 || count > 100_000 ? 'Bitte eine ganze Stückzahl ab 1 eingeben.' : '')
  const wanted: RentalRequest | null = choice && !problem ? { kind, id: choice.id, quantity: count, ...period } : null
  // Erst nach einer kurzen Pause rechnen, damit nicht jede Taste eine Anfrage auslöst.
  const [request, setRequest] = useState<RentalRequest | null>(null)
  const key = JSON.stringify(wanted)
  useEffect(() => {
    const timer = setTimeout(() => setRequest(JSON.parse(key) as RentalRequest | null), 250)
    return () => clearTimeout(timer)
  }, [key])
  const current = request && JSON.stringify(request) === key ? request : null
  const prices = useQuery({ queryKey: ['rental-price', current, draft.customer_id], queryFn: () => priceRentals([current!], draft.customer_id), enabled: !!current, retry: false })
  const priced = current ? prices.data?.lines[0] : undefined

  const add = () => {
    if (!current || !choice) return
    // Ohne Preis lässt sich die Position trotzdem anlegen; der Preis wird dann von Hand eingetragen.
    const result = priced ?? { name: choice.name, price: null, unit: '', category: '', contents: '', consumable: false, message: 'Der Preis konnte nicht berechnet werden. Bitte von Hand eintragen.' }
    onAdd(rentalLine(emptyLine(draft.vat), current, result, prices.data?.discount ?? 0, draft.language))
    setAdded(`„${choice.name}“ wurde als Position hinzugefügt.`)
    setChoice(null)
    setQuantity('1')
  }

  return (
    <fieldset className="module-group">
      <legend>Gerät oder Set hinzufügen</legend>
      <div className="module-grid">
        <Select id="rental-kind" label="Art" options={KINDS} value={kind} onChange={event => { setKind(event.target.value as Kind); setChoice(null) }} />
        {kind === 'bundle'
          ? <SearchPicker id="rental-choice" label="Set" value={choice} onChange={setChoice} source={['equipment-bundles']} search={findBundles} placeholder="Name eingeben" />
          : <EquipmentPicker id="rental-choice" label="Gerät" value={choice} onChange={setChoice} />}
        <DateTimeInput id="rental-start" label="Mietbeginn" timeLabel="Uhrzeit für den Beginn" date={start} time={times.start} onDate={value => { setStart(value); if (end < value) setEnd(value) }} onTime={value => setTimes({ ...times, start: value })} />
        <DateTimeInput id="rental-end" label="Mietende" timeLabel="Uhrzeit für das Ende" min={start} date={end} time={times.end} onDate={setEnd} onTime={value => setTimes({ ...times, end: value })} />
        <Input id="rental-quantity" label="Stückzahl" inputMode="numeric" value={quantity} onChange={event => setQuantity(event.target.value)} />
      </div>
      {problem && choice && <p role="alert">{problem}</p>}
      {wanted && (!current || prices.isPending) && <p role="status">Preis wird berechnet…</p>}
      {current && prices.error && <p role="alert">Der Preis konnte nicht berechnet werden. {wireError(prices.error)}</p>}
      {priced && !priced.price && <p role="alert">{priced.message}</p>}
      {priced?.price && <div role="group" aria-label="Berechneter Mietpreis">
        <p><strong>{formatMoney(priced.price.unit_price)} je {priced.unit || (kind === 'bundle' ? 'Set' : 'Stück')}</strong>{!priced.consumable && ` für ${counted(priced.price.days, 'Tag', 'Tage')}`}, zusammen {formatMoney(priced.price.total_net)} netto{priced.price.discount_bp > 0 && ` (mit ${formatPercent(priced.price.discount_bp)} Kundenrabatt)`}</p>
        <p className="module-hint">{priced.price.explanation.join(' · ')}</p>
      </div>}
      {current && <Availability request={current} />}
      {added && !choice && <p role="status">{added}</p>}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary btn--sm" onClick={onClose}>Fertig</button>
        <button type="button" className="btn btn--primary btn--sm" disabled={disabled || !current || prices.isPending} onClick={add}>Als Position hinzufügen</button>
      </div>
    </fieldset>
  )
}
