import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Modal } from '../../components/Modal/Modal'
import { bucket, canMoveStock, type LocatedStock, type StockLocation } from '../../services/locationStock'
import { placeName } from '../../services/stockList'
import { warehousePlaces, type Place } from '../../services/warehousePlaces'
import { useAuthStore } from '../../stores/authStore'
import { useStockMove } from './useStockMove'

type StockClass = 'available' | 'blocked'
const NO_PLACE = 'none'
const placeId = (value: string) => value === NO_PLACE ? null : value
interface Choice { id: string; label: string; warehouse: string; disabled: boolean }

/** Lagernamen sind Zusatzinformation; ohne sie bleibt die Umlagerung über den Platzcode möglich. */
function choices(catalog: StockLocation[], places: Place[]): Choice[] {
  return catalog.map(row => {
    const place = places.find(entry => entry.id === row.id)
    return { id: row.id, label: place ? placeName(place) : row.code, warehouse: place?.warehouse_name || 'Ohne Lager', disabled: !row.is_active }
  })
}

function PlaceSelect({ label, value, rows, none, placeholder, onChange }: { label: string; value: string; rows: Choice[]; none: string; placeholder?: string; onChange: (id: string) => void }) {
  const id = `move-${label === 'Von' ? 'from' : 'to'}`
  return (
    <div className="form-group">
      <label className="form-label" htmlFor={id}>{label}</label>
      <select id={id} className="form-select" value={value} onChange={event => onChange(event.target.value)}>
        {placeholder && <option value="" disabled>{placeholder}</option>}
        <option value={NO_PLACE}>{none}</option>
        {[...new Set(rows.map(row => row.warehouse))].map(warehouse => (
          <optgroup key={warehouse} label={warehouse}>
            {rows.filter(row => row.warehouse === warehouse).map(row => <option key={row.id} value={row.id} disabled={row.disabled}>{row.label}{row.disabled && ' (deaktiviert)'}</option>)}
          </optgroup>
        ))}
      </select>
    </div>
  )
}

function MoveForm({ stock, places, unit, disabled, onMove, onClose }: { stock: LocatedStock; places: Choice[]; unit: string; disabled: boolean; onMove: ReturnType<typeof useStockMove>['move']; onClose: () => void }) {
  const [kind, setKind] = useState<StockClass>('available')
  const [from, setFrom] = useState(() => stock.locations.find(row => row.quantity_available > 0)?.location_id ?? NO_PLACE)
  const [to, setTo] = useState(''), [quantity, setQuantity] = useState('1'), [reason, setReason] = useState('')
  const [problem, setProblem] = useState('')
  const maximum = bucket(stock, placeId(from), kind)
  const sources = places.filter(row => bucket(stock, row.id, kind) > 0).map(row => ({ ...row, label: `${row.label}: ${bucket(stock, row.id, kind)}`, disabled: false }))
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const amount = Number(quantity)
    if (!to) return setProblem('Bitte wählen, wohin umgelagert wird.')
    if (from === to) return setProblem('Bitte zwei verschiedene Plätze wählen.')
    if (!/^\d+$/.test(quantity.trim()) || amount < 1) return setProblem('Bitte eine Menge ab 1 eingeben.')
    if (amount > maximum) return setProblem(`Am gewählten Platz liegen nur ${maximum} ${unit}. Bitte die Menge verringern.`)
    if (!reason.trim()) return setProblem('Bitte kurz angeben, warum umgelagert wird.')
    setProblem('')
    onMove(stock, { from_location_id: placeId(from), to_location_id: placeId(to), quantity: amount, stock_class: kind, reason: reason.trim() })
  }
  return (
    <form onSubmit={submit} noValidate>
      {problem && <p className="module-alert" role="alert">{problem}</p>}
      <fieldset className="module-group module-group--plain" disabled={disabled}>
        <legend className="sr-only">Umlagerung</legend>
        <PlaceSelect label="Von" value={from} rows={sources} none={`Ohne Platz: ${bucket(stock, null, kind)}`} onChange={setFrom} />
        <PlaceSelect label="Nach" value={to} rows={places.filter(row => row.id !== from)} none="Ohne Platz" placeholder="Bitte wählen" onChange={setTo} />
        <div className="module-grid">
          <Input label={`Menge (${unit})`} inputMode="numeric" value={quantity} onChange={event => setQuantity(event.target.value)} helperText={`Höchstens ${maximum}`} />
          <div className="form-group">
            <label className="form-label" htmlFor="move-kind">Bestandsart</label>
            <select id="move-kind" className="form-select" value={kind} onChange={event => setKind(event.target.value as StockClass)}>
              <option value="available">Einsatzbereit</option><option value="blocked">Gesperrt</option>
            </select>
          </div>
        </div>
        <Input label="Grund" maxLength={500} placeholder="z. B. Nachschub für das Außenlager" value={reason} onChange={event => setReason(event.target.value)} />
      </fieldset>
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onClose}>Schließen</button>
        <button type="submit" className="btn btn--primary" disabled={disabled}>Umlagern</button>
      </div>
    </form>
  )
}

/** Umlagern aus der Liste. Offene, unbestätigte Umlagerungen des Artikels werden hier zu Ende gebracht. */
export function MoveStockDialog({ equipmentId, name, unit, onClose }: { equipmentId: string; name: string; unit: string; onClose: () => void }) {
  const session = useAuthStore(state => state.sessionId)
  const state = useStockMove(equipmentId, session), { data, busy, pending } = state
  const places = useQuery({ queryKey: ['warehouse-places', session], queryFn: warehousePlaces.directory, retry: false })
  const stock = data.data?.stock
  const blocked = busy || pending || !!state.storageError || data.isFetching || !canMoveStock()
  const ready = stock && !data.error && !places.isLoading && !stock.reconciliation_required
  const close = busy ? () => undefined : onClose
  return (
    <Modal isOpen onClose={close} title={`${name} umlagern`}>
      <div className="module-ui">
        {state.error && <p className="module-alert" role="alert">{state.error}</p>}
        {state.success && <p role="status" className="stock-done">{state.success}</p>}
        {data.isLoading && <p role="status">Bestand wird geladen…</p>}
        {pending && <div className="module-alert" role="alert">
          <p>Eine Umlagerung wurde noch nicht bestätigt. Beim erneuten Senden wird dieselbe Buchung verwendet, es wird nichts doppelt gebucht.</p>
          <button type="button" className="btn btn--primary btn--sm" disabled={busy} onClick={state.retry}>Umlagerung erneut senden</button>
        </div>}
        {stock?.reconciliation_required && <p className="module-alert" role="alert">Der Bestand dieses Artikels muss zuerst abgeglichen werden. Öffnen Sie dazu den Artikel.</p>}
        {ready &&
          <MoveForm key={stock.stock_revision} stock={stock} places={choices(data.data?.catalog ?? [], places.data ?? [])} unit={unit} disabled={blocked} onMove={state.move} onClose={close} />}
        {!ready && <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={close}>Schließen</button>
          {data.error && <button type="button" className="btn btn--primary" onClick={state.refresh}>Erneut laden</button>}
        </div>}
      </div>
    </Modal>
  )
}
