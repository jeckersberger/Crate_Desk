import { useState } from 'react'
import { transportApi } from '../../services/transport'
import type { Tour, TourPricing, Vehicle } from '../../types/transport'
import { formatCents, formatKm, formatMinutes } from './transportFormat'
import { Card, DetailRow } from './transportViews'
import { TripPriceFields } from './TripPriceFields'
import { useTripPrice } from './useTripPrice'
import { useTransportMutation, useVehicles } from './useTransport'

function PriceForm({ tour, vehicle, onDone }: { tour: Tour; vehicle?: Vehicle; onDone: () => void }) {
  const trip = useTripPrice({ from: tour.pickup_address, to: tour.delivery_address, vehicle, initial: tour })
  const save = useTransportMutation((pricing: TourPricing) => transportApi.setPricing(tour.id, pricing), 'Preis gespeichert', onDone)
  const driven = tour.km_start !== null && tour.km_end !== null ? tour.km_end - tour.km_start : null
  return (
    <form aria-label="Preis für den Kunden" onSubmit={event => { event.preventDefault(); save.mutate(trip.pricing) }}>
      <TripPriceFields trip={trip} from={tour.pickup_address} to={tour.delivery_address} prefix="price">
        <label className="transport-check"><input type="checkbox" checked={trip.billable} onChange={event => trip.setBillable(event.target.checked)} />Dem Kunden berechnen</label>
        {driven !== null && driven > 0 && <button type="button" className="btn btn--sm btn--secondary" onClick={() => { trip.setKm(String(driven)); trip.setRoundTrip(false) }}>Gefahrene {formatKm(driven)} übernehmen</button>}
      </TripPriceFields>
      <div className="transport-actions">
        <button type="submit" className="btn btn--primary" disabled={save.isPending || trip.planningNow || !!trip.kmProblem || !!trip.rateProblem}>Preis speichern</button>
        <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onDone}>Abbrechen</button>
      </div>
    </form>
  )
}

/** Was der Kunde für die Fahrt bezahlt; die eigenen Kosten stehen getrennt davon. */
export function TourPrice({ tour, canManage }: { tour: Tour; canManage: boolean }) {
  const [editing, setEditing] = useState(false)
  const vehicles = useVehicles()
  const editable = canManage && tour.status !== 'cancelled'
  const missing = tour.distance_km === null ? 'Es fehlt noch die Strecke.' : tour.km_rate_cents === null ? 'Es fehlt noch der Preis je km.' : ''
  return (
    <Card title="Preis für den Kunden" actions={editable && !editing && <button type="button" className="btn btn--sm btn--secondary" aria-label="Preis bearbeiten" onClick={() => setEditing(true)}>Bearbeiten</button>}>
      {editing && editable && !vehicles.isLoading
        ? <PriceForm tour={tour} vehicle={vehicles.data?.find(vehicle => vehicle.id === tour.vehicle_id)} onDone={() => setEditing(false)} />
        : <>
          <dl>
            <DetailRow label="Einfache Strecke">{tour.distance_km === null ? 'Nicht angegeben' : `${formatKm(tour.distance_km)}${tour.route_minutes ? `, etwa ${formatMinutes(tour.route_minutes)}` : ''}`}</DetailRow>
            <DetailRow label="Preis je km">{tour.km_rate_cents === null ? 'Nicht angegeben' : formatCents(tour.km_rate_cents)}</DetailRow>
          </dl>
          {tour.charge_cents !== null && tour.billed_km !== null
            ? <p><strong>{formatCents(tour.charge_cents)} netto</strong> für {formatKm(tour.billed_km)}{tour.round_trip ? ' (hin und zurück)' : ' (einfache Fahrt)'}</p>
            : <p className="transport-hint">{!tour.billable ? 'Diese Fahrt wird dem Kunden nicht berechnet.' : tour.status === 'cancelled' ? 'Eine stornierte Tour wird nicht berechnet.' : missing}</p>}
          {tour.charge_cents !== null && <p className="transport-hint">{tour.project_id ? 'Steht als eigene Position bereit, wenn Sie aus dem Projekt ein Angebot oder eine Rechnung erstellen.' : 'Ordnen Sie der Tour ein Projekt zu, damit sie auf Angebot und Rechnung übernommen werden kann.'}</p>}
        </>}
    </Card>
  )
}
