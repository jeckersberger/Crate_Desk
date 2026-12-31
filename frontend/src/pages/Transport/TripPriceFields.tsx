import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { mapLink } from '../../services/route'
import { transportError } from '../../services/transport'
import { usePermissions } from '../../services/roles'
import { formatCents, formatKm, formatMinutes } from './transportFormat'
import { oneLine } from './tripAddresses'
import type { TripPriceForm } from './useTripPrice'

interface TripPriceFieldsProps { trip: TripPriceForm; from: string; to: string; prefix: string; children?: React.ReactNode }

/** Kilometer, Hin- und Rückfahrt und Preis je km; die Adressen gehören zum umgebenden Formular. */
export function TripPriceFields({ trip, from, to, prefix, children }: TripPriceFieldsProps) {
  const { admin } = usePermissions()
  const { planned, charge } = trip
  return (
    <div className="trip-fields">
      <div className="form-grid">
        <Input id={`${prefix}-km`} label="Einfache Strecke (km)" inputMode="decimal" value={trip.km} error={trip.kmProblem || undefined} onChange={event => trip.setKm(event.target.value)} />
        <Input id={`${prefix}-rate`} label="Preis je km (€ netto)" inputMode="decimal" value={trip.rate} error={trip.rateProblem || undefined} onChange={event => trip.setRate(event.target.value)} />
      </div>
      <label className="transport-check"><input type="checkbox" checked={trip.roundTrip} onChange={event => trip.setRoundTrip(event.target.checked)} />Hin- und Rückfahrt berechnen</label>
      {children}
      {trip.planningNow && <p role="status" className="transport-hint">Strecke wird berechnet…</p>}
      {trip.planError && <p role="alert" className="transport-notice transport-notice--warning">{transportError(trip.planError)}</p>}
      {planned && !trip.planningNow && (
        <div className="transport-hint" role="status">
          <p>{formatKm(planned.distance_km)}, etwa {formatMinutes(planned.minutes)} Fahrzeit: {planned.from.label} → {planned.to.label}</p>
          {!(planned.from.exact && planned.to.exact) && <p>Eine Adresse wurde nur ungefähr gefunden. Bitte die Strecke prüfen.</p>}
          <p><small>Strecke: openrouteservice.org (HeiGIT), Kartendaten: © OpenStreetMap-Mitwirkende</small></p>
        </div>
      )}
      <div className="transport-actions">
        {trip.configured && trip.complete && !planned && !trip.planningNow && <button type="button" className="btn btn--sm btn--secondary" onClick={trip.replan}>Strecke berechnen</button>}
        {trip.complete && <a className="btn btn--sm btn--secondary" href={mapLink(oneLine(from), oneLine(to))} target="_blank" rel="noopener noreferrer">In Google Maps öffnen</a>}
      </div>
      {!trip.configured && admin && <p className="transport-hint">Kilometer automatisch berechnen lassen: <Link to="/settings/route-planning">Routenplanung einrichten</Link></p>}
      {charge && <p><strong>{formatKm(charge.km)} × {trip.rate} € = {formatCents(charge.cents)} netto</strong></p>}
    </div>
  )
}
