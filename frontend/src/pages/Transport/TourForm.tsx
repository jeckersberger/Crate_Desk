import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { ProjectSelect, type ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { useProjectRefs } from '../../hooks/useProjectRefs'
import { fromLocalInput, overlaps, toLocalInput, transportApi } from '../../services/transport'
import { TOUR_TYPE_LABELS, type Tour, type TourInput, type TourType, type Vehicle } from '../../types/transport'
import { formatDateTime } from './transportFormat'
import { QueryNotice } from './transportViews'
import { TripPriceFields } from './TripPriceFields'
import { useTripAddresses } from './tripAddresses'
import { useTripPrice } from './useTripPrice'
import { useDrivers, useVehicles } from './useTransport'

interface TourFormProps {
  tour?: Tour
  projectId?: string
  busy: boolean
  error?: string
  submitLabel: string
  onSubmit: (input: TourInput) => void
  onCancel: () => void
}

function vehicleLabel(vehicle: Vehicle, booked: boolean): string {
  const details = [vehicle.license_plate, vehicle.license_class && `Klasse ${vehicle.license_class}`].filter(Boolean).join(', ')
  const state = booked ? ' – im Zeitraum belegt' : vehicle.status === 'maintenance' ? ' – in der Werkstatt' : ''
  return `${vehicle.name}${details && ` (${details})`}${state}`
}

/** Hält die gespeicherte Auswahl sichtbar, auch wenn der Eintrag nicht (mehr) geladen werden kann. */
function withCurrent(options: { value: string; label: string }[], current: string, fallback: string) {
  return current && !options.some(option => option.value === current) ? [...options, { value: current, label: fallback }] : options
}

export function TourForm({ tour, projectId, busy, error, submitLabel, onSubmit, onCancel }: TourFormProps) {
  const [form, setForm] = useState({
    type: tour?.type ?? 'delivery', project_id: tour?.project_id ?? projectId ?? '', vehicle_id: tour?.vehicle_id ?? '',
    driver_id: tour?.driver_id ?? '', departure: toLocalInput(tour?.departure_at ?? null), arrival: toLocalInput(tour?.arrival_at ?? null),
    notes: tour?.notes ?? '',
  })
  // null: Vorschlag verwenden, bis jemand selbst etwas einträgt
  const [typed, setTyped] = useState({ pickup: tour?.pickup_address ?? null, delivery: tour?.delivery_address ?? null })
  const known = useTripAddresses(form.project_id, !tour)
  const [pickup, delivery] = form.type === 'pickup' ? [known.venue, known.company] : [known.company, known.venue]
  const pickupAddress = typed.pickup ?? pickup, deliveryAddress = typed.delivery ?? delivery
  const vehicles = useVehicles(), drivers = useDrivers()
  const [picked, setPicked] = useState<ProjectChoice | null>(null)
  const linked = useProjectRefs([picked ? null : form.project_id])
  // Der gespeicherte Verweis bleibt sichtbar, auch wenn das Projekt nicht (mehr) geladen werden kann.
  const project = picked ?? (form.project_id ? { id: form.project_id, name: linked.data?.[form.project_id]?.name ?? (linked.isFetching ? 'Wird geladen…' : 'Gewähltes Projekt') } : null)
  const openTours = useQuery({ queryKey: ['transport', 'open-tours'], queryFn: ({ signal }) => transportApi.listOpenTours(signal) })

  const trip = useTripPrice({ from: pickupAddress, to: deliveryAddress, vehicle: vehicles.data?.find(vehicle => vehicle.id === form.vehicle_id), initial: tour })

  const from = fromLocalInput(form.departure), to = fromLocalInput(form.arrival)
  const periodInvalid = !!from && !!to && to <= from
  const conflict = (vehicleId: string) => from && to && !periodInvalid
    ? openTours.data?.find(other => other.id !== tour?.id && other.vehicle_id === vehicleId && overlaps(other, from, to))
    : undefined
  const selectedConflict = form.vehicle_id ? conflict(form.vehicle_id) : undefined

  const field = (name: keyof typeof form) => ({
    id: `tour-${name}`, value: form[name],
    onChange: (event: { target: { value: string } }) => setForm(current => ({ ...current, [name]: event.target.value })),
  })
  const address = (name: keyof typeof typed, value: string) => ({
    id: `tour-${name}_address`, value, onChange: (event: { target: { value: string } }) => { trip.addressChanged(); setTyped({ ...typed, [name]: event.target.value }) },
  })
  const vehicleOptions = (vehicles.data ?? []).filter(vehicle => vehicle.status !== 'retired' || vehicle.id === form.vehicle_id)
    .map(vehicle => ({ value: vehicle.id, label: vehicleLabel(vehicle, !!conflict(vehicle.id)) }))
  const driverOptions = (drivers.data ?? []).filter(driver => driver.is_active || driver.id === form.driver_id)
    .map(driver => ({ value: driver.id, label: driver.role === 'driver' ? `${driver.name} (Fahrer)` : driver.name }))

  const invalid = periodInvalid || trip.planningNow || !!trip.kmProblem || !!trip.rateProblem
  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    if (!from || !to || invalid) return
    onSubmit({
      type: form.type as TourType, project_id: form.project_id || null, vehicle_id: form.vehicle_id || null, driver_id: form.driver_id || null,
      departure_at: from, arrival_at: to, pickup_address: pickupAddress, delivery_address: deliveryAddress, notes: form.notes, ...trip.pricing,
    })
  }

  return (
    <form onSubmit={submit} aria-label="Tourdaten">
      {error && <p role="alert" className="transport-notice transport-notice--danger">{error}</p>}
      <QueryNotice query={vehicles} loading="Fahrzeuge werden geladen…" />
      <QueryNotice query={drivers} loading="Fahrer werden geladen…" />
      <QueryNotice query={openTours} loading="Belegung der Fahrzeuge wird geladen…" />
      <div className="form-grid">
        <Select label="Tourart" options={Object.entries(TOUR_TYPE_LABELS).map(([value, label]) => ({ value, label }))} {...field('type')} />
        <ProjectSelect id="tour-project_id" label="Projekt" placeholder="Ohne Projekt – tippen zum Suchen" value={project} onChange={choice => { setPicked(choice); setForm(current => ({ ...current, project_id: choice?.id ?? '' })) }} />
        <Input label="Abfahrt *" type="datetime-local" required {...field('departure')} />
        <Input label="Ankunft *" type="datetime-local" required error={periodInvalid ? 'Die Ankunft muss nach der Abfahrt liegen.' : undefined} {...field('arrival')} />
        <Select label="Fahrzeug" options={[{ value: '', label: 'Noch offen' }, ...withCurrent(vehicleOptions, form.vehicle_id, 'Gewähltes Fahrzeug')]} {...field('vehicle_id')} onChange={event => { trip.vehicleChanged(); field('vehicle_id').onChange(event) }} />
        <Select label="Fahrer" options={[{ value: '', label: 'Noch offen' }, ...withCurrent(driverOptions, form.driver_id, 'Gewählter Fahrer')]} {...field('driver_id')} />
      </div>
      {selectedConflict && (
        <p role="alert" className="transport-notice transport-notice--warning">
          Das Fahrzeug ist von {formatDateTime(selectedConflict.departure_at)} bis {formatDateTime(selectedConflict.arrival_at)} bereits verplant. Bitte Zeitraum oder Fahrzeug ändern.
        </p>
      )}
      <div className="form-grid">
        <TextArea label="Abholadresse" maxLength={2000} rows={2} {...address('pickup', pickupAddress)} />
        <TextArea label="Lieferadresse" maxLength={2000} rows={2} {...address('delivery', deliveryAddress)} />
      </div>
      <fieldset className="trip-price">
        <legend>Strecke und Preis für den Kunden</legend>
        <TripPriceFields trip={trip} from={pickupAddress} to={deliveryAddress} prefix="tour">
          <label className="transport-check"><input type="checkbox" checked={trip.billable} onChange={event => trip.setBillable(event.target.checked)} />Dem Kunden berechnen</label>
        </TripPriceFields>
      </fieldset>
      <TextArea label="Bemerkungen" maxLength={2000} rows={3} {...field('notes')} />
      <div className="action-buttons">
        <button type="submit" className="btn btn--primary" disabled={busy || invalid}>{busy ? 'Wird gespeichert…' : submitLabel}</button>
        <button type="button" className="btn btn--secondary" onClick={onCancel} disabled={busy}>Abbrechen</button>
      </div>
    </form>
  )
}
