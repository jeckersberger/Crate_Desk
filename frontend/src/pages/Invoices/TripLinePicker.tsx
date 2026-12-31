import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { formatMoney } from '../../services/finance'
import { transportError } from '../../services/transport'
import { TOUR_TYPE_LABELS, type TourType } from '../../types/transport'
import { oneLine, useTripAddresses } from '../Transport/tripAddresses'
import { TripPriceFields } from '../Transport/TripPriceFields'
import { formatDateTime, formatKm } from '../Transport/transportFormat'
import { useTripPrice } from '../Transport/useTripPrice'
import { useVehicles } from '../Transport/useTransport'
import { emptyLine, hasStreetAddress, type DocumentDraft, type DraftLine } from './documentDraft'
import { isBilled, projectTours, tripLine } from './tripLines'
import '../Transport/Transport.scss'

interface PickerProps { draft: DocumentDraft; disabled: boolean; onAdd: (line: DraftLine) => void; onClose: () => void }

/** Touren des Projekts, die einen Preis haben. */
function ProjectTours({ draft, disabled, onAdd }: Omit<PickerProps, 'onClose'>) {
  const project = draft.project!
  const tours = useQuery({ queryKey: ['transport', 'project-tours', project.id], queryFn: () => projectTours(project.id), retry: false })
  if (tours.isPending) return <p role="status">Touren werden geladen…</p>
  if (tours.error) return <p role="alert">{transportError(tours.error)}</p>
  const billed = tours.data.filter(isBilled)
  if (!billed.length) return <p className="module-hint">Das Projekt hat keine Tour mit Strecke und Preis je km.</p>
  return (
    <ul className="equipment-list" aria-label="Touren des Projekts">
      {billed.map(tour => {
        const line = tripLine(emptyLine(draft.vat), tour, draft.language)
        const present = draft.lines.some(entry => entry.description === line.description)
        return (
          <li key={tour.id} className="equipment-item">
            <span>{TOUR_TYPE_LABELS[tour.type]} am {formatDateTime(tour.departure_at)}: {formatKm(tour.billed_km)}, {formatMoney(tour.charge_cents!)} netto</span>
            {present ? <span>Schon enthalten</span> : <button type="button" className="btn btn--secondary btn--sm" disabled={disabled} onClick={() => onAdd(line)}>Übernehmen</button>}
          </li>
        )
      })}
    </ul>
  )
}

/** Berechnet eine Fahrt ohne Tour oder übernimmt die Touren des Projekts. */
export function TripLinePicker({ draft, disabled, onAdd, onClose }: PickerProps) {
  const vehicles = useVehicles()
  const { company, venue } = useTripAddresses(draft.project?.id)
  const { electronic } = draft
  const customer = hasStreetAddress(electronic) ? oneLine(`${electronic.customer_street}\n${electronic.customer_zip} ${electronic.customer_city}`) : oneLine(draft.customer_address)
  const [type, setType] = useState<TourType>('delivery'), [vehicleId, setVehicleId] = useState('')
  // null: Vorschlag verwenden
  const [ends, setEnds] = useState<{ from: string | null; to: string | null }>({ from: null, to: null })
  const from = ends.from ?? company, to = ends.to ?? (venue || customer)
  const available = (vehicles.data ?? []).filter(vehicle => vehicle.status !== 'retired')
  const trip = useTripPrice({ from, to, vehicle: available.find(vehicle => vehicle.id === vehicleId) })
  const { distance_km, km_rate_cents, round_trip } = trip.pricing

  const add = () => {
    if (!trip.charge || !distance_km || !km_rate_cents) return
    onAdd(tripLine(emptyLine(draft.vat), { type, departure_at: null, distance_km, round_trip, billed_km: trip.charge.km, km_rate_cents }, draft.language))
  }
  return (
    <fieldset className="module-group">
      <legend>Fahrt hinzufügen</legend>
      <div className="transport-module">
        {draft.project && <ProjectTours draft={draft} disabled={disabled} onAdd={onAdd} />}
        <div className="trip-fields" role="group" aria-label="Fahrt berechnen">
          <div className="form-grid">
            <Select id="trip-type" label="Art der Fahrt" options={Object.entries(TOUR_TYPE_LABELS).map(([value, label]) => ({ value, label }))} value={type} onChange={event => setType(event.target.value as TourType)} />
            <Select id="trip-vehicle" label="Fahrzeug" options={[{ value: '', label: 'Ohne Angabe' }, ...available.map(vehicle => ({ value: vehicle.id, label: vehicle.name }))]} value={vehicleId} onChange={event => { trip.vehicleChanged(); setVehicleId(event.target.value) }} />
            <Input id="trip-from" label="Von" value={from} onChange={event => setEnds({ ...ends, from: event.target.value })} />
            <Input id="trip-to" label="Nach" value={to} onChange={event => setEnds({ ...ends, to: event.target.value })} />
          </div>
          <TripPriceFields trip={trip} from={from} to={to} prefix="trip" />
        </div>
      </div>
      <div className="module-actions">
        <button type="button" className="btn btn--secondary btn--sm" onClick={onClose}>Fertig</button>
        <button type="button" className="btn btn--primary btn--sm" disabled={disabled || trip.planningNow || !trip.charge || !!trip.kmProblem || !!trip.rateProblem} onClick={add}>Als Position hinzufügen</button>
      </div>
    </fieldset>
  )
}
