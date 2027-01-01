import { Link } from 'react-router-dom'
import { TOUR_TYPE_LABELS, type Tour } from '../../types/transport'
import { formatDateTime, formatKg } from './transportFormat'
import { DetailRow, TourStatusBadge } from './transportViews'
import { useTourNames } from './useTransport'

/** Touren als Karten für die Bedienung mit dem Handy. */
export function TourCards({ tours }: { tours: Tour[] }) {
  const names = useTourNames(tours)
  return (
    <ul className="tour-cards" aria-label="Meine Touren">
      {tours.map(tour => (
        <li key={tour.id} className="detail-card">
          <div className="detail-card__head">
            <h2 className="detail-card__title">{TOUR_TYPE_LABELS[tour.type]}</h2>
            <TourStatusBadge status={tour.status} />
          </div>
          <dl className="detail-card__content">
            <DetailRow label="Abfahrt">{formatDateTime(tour.departure_at)}</DetailRow>
            <DetailRow label="Ankunft">{formatDateTime(tour.arrival_at)}</DetailRow>
            {tour.pickup_address && <DetailRow label="Von"><span className="transport-text">{tour.pickup_address}</span></DetailRow>}
            {tour.delivery_address && <DetailRow label="Nach"><span className="transport-text">{tour.delivery_address}</span></DetailRow>}
            {tour.project_id && <DetailRow label="Projekt">{names.project(tour)}</DetailRow>}
            <DetailRow label="Fahrzeug">{tour.vehicle_id ? names.vehicle(tour) : 'Noch offen'}</DetailRow>
            <DetailRow label="Ladung">{tour.item_count ? `${tour.item_count === 1 ? '1 Position' : `${tour.item_count} Positionen`}, ${formatKg(tour.loaded_weight_kg)}` : 'Noch keine'}</DetailRow>
          </dl>
          <Link className="btn btn--primary" to={`/transport/tours/${tour.id}`}
            aria-label={`${TOUR_TYPE_LABELS[tour.type]} am ${formatDateTime(tour.departure_at)} öffnen`}>Tour öffnen</Link>
        </li>
      ))}
    </ul>
  )
}
