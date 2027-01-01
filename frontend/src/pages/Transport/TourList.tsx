import { useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { transportApi, transportError } from '../../services/transport'
import { TOUR_TYPE_LABELS, type Tour, type TourFilter } from '../../types/transport'
import { tourStatusLabel } from '../../utils/statusLabels'
import { TourCards } from './TourCards'
import { formatDateTime, formatKg } from './transportFormat'
import { TourStatusBadge } from './transportViews'
import { useTourNames } from './useTransport'

const PER_PAGE = 25
type StatusFilter = NonNullable<TourFilter['status']>
const FILTERS: StatusFilter[] = ['open', '', 'planned', 'loading', 'in_transit', 'delivered', 'completed', 'cancelled']
const filterLabel = (status: StatusFilter) => status === 'open' ? 'Offene Touren' : status === '' ? 'Alle Touren' : tourStatusLabel(status)

interface TourListProps {
  /** Eindeutig je Seite, damit Beschriftung und Auswahlfeld zusammenpassen. */
  id: string
  projectId?: string
  vehicleId?: string
  initialStatus?: StatusFilter
  /** Eigene Touren des angemeldeten Fahrers, als Karten für das Handy. */
  mine?: boolean
  emptyText: string
}

/** Serverseitig gefilterte und geblätterte Tourliste für Übersicht, Fahrzeug und Projekt. */
export function TourList({ id, projectId, vehicleId, initialStatus = 'open', mine, emptyText }: TourListProps) {
  const [status, setStatus] = useState<StatusFilter>(initialStatus)
  const [page, setPage] = useState(1)
  const { data, isLoading, error, refetch, isPlaceholderData } = useQuery({
    queryKey: ['transport', 'tours', projectId, vehicleId, mine, status, page],
    queryFn: ({ signal }) => transportApi.listTours({ status, project_id: projectId, vehicle_id: vehicleId, mine }, page, PER_PAGE, signal),
    placeholderData: keepPreviousData,
  })
  const names = useTourNames(data?.items ?? [])
  const pages = Math.max(1, Math.ceil((data?.total ?? 0) / PER_PAGE))
  const target = (tour: Tour) => tour.delivery_address || tour.pickup_address

  return (
    <div className="tour-list">
      <div className="filters">
        <label className="filter-label" htmlFor={`${id}-status`}>Anzeigen</label>
        <select id={`${id}-status`} className="filter-select" value={status} onChange={event => { setStatus(event.target.value as StatusFilter); setPage(1) }}>
          {FILTERS.map(value => <option key={value} value={value}>{filterLabel(value)}</option>)}
        </select>
      </div>
      {isLoading ? <SkeletonTable rows={4} columns={6} />
        : error || !data ? <ErrorState compact title="Touren konnten nicht geladen werden" description={transportError(error)} onRetry={() => void refetch()} />
        : !data.items.length ? <EmptyState compact title="Keine Touren gefunden" description={status === '' || mine ? emptyText : `Für die Auswahl „${filterLabel(status)}“ gibt es keine Einträge.`} />
        : mine ? <TourCards tours={data.items} /> : (
          <div className="vehicle-table-wrapper" aria-busy={isPlaceholderData}>
            <table className="vehicle-table">
              <thead>
                <tr><th>Tour</th><th>Abfahrt</th><th>Ankunft</th>{!projectId && <th>Projekt</th>}{!vehicleId && <th>Fahrzeug</th>}<th>Fahrer</th><th>Ladung</th><th>Status</th></tr>
              </thead>
              <tbody>
                {data.items.map(tour => (
                  <tr key={tour.id}>
                    <td>
                      <Link className="vehicle-table__name" to={`/transport/tours/${tour.id}`}>{TOUR_TYPE_LABELS[tour.type]}</Link>
                      {target(tour) && <div className="transport-hint">{target(tour)}</div>}
                    </td>
                    <td>{formatDateTime(tour.departure_at)}</td>
                    <td>{formatDateTime(tour.arrival_at)}</td>
                    {!projectId && <td>{names.project(tour)}</td>}
                    {!vehicleId && <td>{names.vehicle(tour)}</td>}
                    <td>{names.driver(tour)}</td>
                    <td>{tour.item_count ? `${tour.item_count} Pos. / ${formatKg(tour.loaded_weight_kg)}` : '–'}</td>
                    <td><TourStatusBadge status={tour.status} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      {(pages > 1 || page > 1) && (
        <nav className="tour-list__pages" aria-label="Seiten der Tourliste">
          <button type="button" className="btn btn--sm btn--secondary" disabled={page === 1} onClick={() => setPage(page - 1)}>Zurück</button>
          <span>Seite {page} von {pages}</span>
          <button type="button" className="btn btn--sm btn--secondary" disabled={page >= pages} onClick={() => setPage(page + 1)}>Weiter</button>
        </nav>
      )}
    </div>
  )
}
