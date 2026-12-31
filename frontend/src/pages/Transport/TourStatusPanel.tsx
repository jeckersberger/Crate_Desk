import { useState } from 'react'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { Input } from '../../components/Form/Input'
import { transportApi } from '../../services/transport'
import type { Tour, TourStatus } from '../../types/transport'
import { tourStatusLabel } from '../../utils/statusLabels'
import { DeliveryDialog } from './TourProof'
import { formatKm, numberInput, parseNumber } from './transportFormat'
import { Card } from './transportViews'
import { useTransportMutation, useVehicles } from './useTransport'

const STEPS: TourStatus[] = ['planned', 'loading', 'in_transit', 'delivered', 'completed']

function Timeline({ status }: { status: TourStatus }) {
  if (status === 'cancelled') return <p className="transport-notice transport-notice--warning">Diese Tour wurde storniert.</p>
  const current = STEPS.indexOf(status)
  return (
    <ol className="tour-steps" aria-label="Fortschritt der Tour">
      {STEPS.map((step, index) => (
        <li key={step} className={index < current || status === 'completed' ? 'is-done' : index === current ? 'is-current' : undefined} aria-current={index === current ? 'step' : undefined}>
          {tourStatusLabel(step)}
        </li>
      ))}
    </ol>
  )
}

const ACTIONS: Partial<Record<TourStatus, { next: TourStatus; label: string }>> = {
  planned: { next: 'loading', label: 'Beladung starten' },
  loading: { next: 'in_transit', label: 'Abfahrt bestätigen' },
  in_transit: { next: 'delivered', label: 'Ohne Nachweis als geliefert melden' },
  delivered: { next: 'completed', label: 'Tour abschließen' },
}

export function TourStatusPanel({ tour, canManage, canRun }: { tour: Tour; canManage: boolean; canRun: boolean }) {
  const [kmStart, setKmStart] = useState(''), [kmEnd, setKmEnd] = useState('')
  const [delivering, setDelivering] = useState(false)
  const [cancelling, setCancelling] = useState(false), [reason, setReason] = useState('')
  const odometer = useVehicles().data?.find(vehicle => vehicle.id === tour.vehicle_id)?.current_odometer_km ?? null
  const change = useTransportMutation(
    ({ status, ...details }: { status: TourStatus; km_start?: number; km_end?: number; note?: string }) => transportApi.setTourStatus(tour.id, status, details),
    'Tourstatus geändert', () => { setKmStart(''); setKmEnd('') },
  )
  const action = ACTIONS[tour.status]
  // Der Dienst nimmt den Startstand ab der Abfahrt und den Endstand ab der Lieferung an.
  const askStart = tour.km_start === null && ['loading', 'in_transit', 'delivered'].includes(tour.status)
  const askEnd = tour.km_end === null && ['in_transit', 'delivered'].includes(tour.status)

  const km = {
    km_start: askStart ? parseNumber(kmStart) ?? undefined : undefined,
    km_end: askEnd ? parseNumber(kmEnd) ?? undefined : undefined,
  }

  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    if (!action) return
    // Beide Knöpfe senden das Formular ab, damit die Kilometerstände in jedem Fall geprüft werden.
    const submitter = (event.nativeEvent as SubmitEvent).submitter
    if (submitter instanceof HTMLButtonElement && submitter.value === 'proof') setDelivering(true)
    else change.mutate({ status: action.next, ...km })
  }
  return (
    <Card title="Tourverlauf">
      <Timeline status={tour.status} />
      {canRun && action && (
        <form onSubmit={submit} aria-label="Tourstatus ändern">
          {(askStart || askEnd) && (
            <div className="form-grid">
              {askStart && <Input id="tour-km-start" label="Kilometerstand bei Abfahrt" type="number" min={0} max={9999999} step={1} required={!!kmEnd} value={kmStart}
                onChange={event => setKmStart(event.target.value)} helperText={odometer === null ? undefined : `Letzter bekannter Stand: ${formatKm(odometer)}`} />}
              {askEnd && <Input id="tour-km-end" label="Kilometerstand bei Ankunft" type="number" min={tour.km_start ?? parseNumber(kmStart) ?? 0} max={9999999} step={1} value={kmEnd}
                onChange={event => setKmEnd(event.target.value)} helperText="Kann auch später nachgetragen werden." />}
            </div>
          )}
          {tour.status === 'planned' && !tour.vehicle_id && <p className="transport-hint">Zum Beladen muss zuerst ein Fahrzeug zugewiesen werden.</p>}
          <div className="action-buttons">
            {tour.status === 'in_transit' && <button type="submit" value="proof" className="btn btn--primary" disabled={change.isPending}>Geliefert mit Unterschrift</button>}
            <button type="submit" className={`btn ${tour.status === 'in_transit' ? 'btn--secondary' : 'btn--primary'}`} disabled={change.isPending || !tour.vehicle_id}>{action.label}</button>
            {canManage && tour.status === 'loading' && <button type="button" className="btn btn--secondary" disabled={change.isPending} onClick={() => change.mutate({ status: 'planned' })}>Zurück in die Planung</button>}
            {canManage && (tour.status === 'planned' || tour.status === 'loading') && <button type="button" className="btn btn--danger" disabled={change.isPending} onClick={() => setCancelling(true)}>Tour stornieren</button>}
          </div>
        </form>
      )}
      {delivering && <DeliveryDialog tour={tour} km={km} onClose={() => setDelivering(false)} onSaved={() => { setDelivering(false); setKmStart(''); setKmEnd('') }} />}
      <ConfirmationDialog isOpen={cancelling} title="Tour stornieren" confirmLabel="Stornierung bestätigen" danger onClose={() => setCancelling(false)}
        onConfirm={() => { setCancelling(false); change.mutate({ status: 'cancelled', note: reason.trim() || undefined }) }}>
        <p>Das Fahrzeug wird für diesen Zeitraum wieder frei. Eine stornierte Tour kann nicht wieder geöffnet werden.</p>
        <Input id="tour-cancel-reason" label="Grund (optional)" maxLength={2000} value={reason} onChange={event => setReason(event.target.value)} />
      </ConfirmationDialog>
    </Card>
  )
}

function MileageForm({ tour, onDone }: { tour: Tour; onDone: () => void }) {
  const [start, setStart] = useState(numberInput(tour.km_start)), [end, setEnd] = useState(numberInput(tour.km_end))
  const save = useTransportMutation(
    () => transportApi.correctMileage(tour.id, { km_start: parseNumber(start) ?? undefined, km_end: parseNumber(end) ?? undefined }),
    'Kilometerstände gespeichert', onDone,
  )
  return (
    <form onSubmit={event => { event.preventDefault(); save.mutate() }} aria-label="Kilometerstände bearbeiten">
      <Input id="mileage-start" label="Stand bei Abfahrt" type="number" min={0} max={9999999} step={1} required value={start} onChange={event => setStart(event.target.value)} />
      {tour.status !== 'in_transit' && (
        <Input id="mileage-end" label="Stand bei Ankunft" type="number" min={parseNumber(start) ?? 0} max={9999999} step={1} required={tour.km_end !== null} value={end} onChange={event => setEnd(event.target.value)} />
      )}
      <div className="action-buttons">
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>Kilometerstände speichern</button>
        <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onDone}>Abbrechen</button>
      </div>
    </form>
  )
}

export function TourMileage({ tour, canRun }: { tour: Tour; canRun: boolean }) {
  const [editing, setEditing] = useState(false)
  const editable = canRun && ['in_transit', 'delivered', 'completed'].includes(tour.status)
  return (
    <Card title="Kilometerstände" actions={editable && !editing && <button type="button" className="btn btn--sm btn--secondary" onClick={() => setEditing(true)}>Korrigieren</button>}>
      {editing ? <MileageForm tour={tour} onDone={() => setEditing(false)} /> : (
        <p className="transport-text">
          Abfahrt: {formatKm(tour.km_start)}{'\n'}Ankunft: {formatKm(tour.km_end)}
          {tour.km_start !== null && tour.km_end !== null && `\nGefahren: ${formatKm(tour.km_end - tour.km_start)}`}
        </p>
      )}
    </Card>
  )
}
