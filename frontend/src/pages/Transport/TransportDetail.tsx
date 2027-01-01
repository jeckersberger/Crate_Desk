import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonText } from '../../components/Skeleton/SkeletonLoader'
import { transportApi, transportError } from '../../services/transport'
import { TOUR_TYPE_LABELS, type Tour, type TourInput } from '../../types/transport'
import { DriverAccountNotice } from './DriverAccountNotice'
import { TourCargo } from './TourCargo'
import { TourCosts } from './TourCosts'
import { TourForm } from './TourForm'
import { TourLog } from './TourLog'
import { TourPrice } from './TourPrice'
import { TourPrint } from './TourPrint'
import { TourProof } from './TourProof'
import { TourMileage, TourStatusPanel } from './TourStatusPanel'
import { formatDateTime } from './transportFormat'
import { Card, DetailRow, TourStatusBadge } from './transportViews'
import { useCanManageTransport, useCanRunTour, useTourNames, useTransportMutation } from './useTransport'
import './Transport.scss'

function TourData({ tour }: { tour: Tour }) {
  const names = useTourNames([tour])
  return (
    <dl className="detail-card__content">
      <DetailRow label="Projekt">{tour.project_id ? <Link to={`/projects/${tour.project_id}`}>{names.project(tour)}</Link> : 'Ohne Projekt'}</DetailRow>
      <DetailRow label="Fahrzeug">{tour.vehicle_id ? <Link to={`/transport/vehicles/${tour.vehicle_id}`}>{names.vehicle(tour)}</Link> : 'Noch offen'}</DetailRow>
      <DetailRow label="Fahrer">{tour.driver_id ? <Link to={`/crew/${tour.driver_id}`}>{names.driver(tour)}</Link> : 'Noch offen'}</DetailRow>
      <DetailRow label="Abfahrt">{formatDateTime(tour.departure_at)}</DetailRow>
      <DetailRow label="Ankunft">{formatDateTime(tour.arrival_at)}</DetailRow>
      <DetailRow label="Abholadresse"><span className="transport-text">{tour.pickup_address || 'Nicht angegeben'}</span></DetailRow>
      <DetailRow label="Lieferadresse"><span className="transport-text">{tour.delivery_address || 'Nicht angegeben'}</span></DetailRow>
      {tour.completed_at && <DetailRow label="Abgeschlossen">{formatDateTime(tour.completed_at)}</DetailRow>}
      {tour.notes && <DetailRow label="Bemerkungen"><span className="transport-text">{tour.notes}</span></DetailRow>}
    </dl>
  )
}

function TransportDetail() {
  const { id = '' } = useParams<{ id: string }>()
  const [editing, setEditing] = useState(false)
  const canManage = useCanManageTransport()
  const { data: tour, isLoading, error, refetch } = useQuery({ queryKey: ['transport', 'tour', id], queryFn: () => transportApi.getTour(id) })
  const canRun = useCanRunTour(tour)
  const update = useTransportMutation((input: TourInput) => transportApi.updateTour(id, input), 'Tour gespeichert', () => setEditing(false))
  const back = <Link className="btn btn--sm btn--secondary" to="/transport">Zur Tourübersicht</Link>

  if (isLoading) return <div className="transport-module">{back}<SkeletonText lines={8} /></div>
  if (error || !tour) return <div className="transport-module">{back}<ErrorState title="Tour konnte nicht geladen werden" description={transportError(error)} onRetry={() => void refetch()} /></div>

  const editable = canManage && (tour.status === 'planned' || tour.status === 'loading')
  return (
    <div className="transport-module">
      <div className="page-header">
        <div>{back}<h1 className="page-title">{TOUR_TYPE_LABELS[tour.type]} am {formatDateTime(tour.departure_at)}</h1></div>
        <div className="transport-actions"><TourStatusBadge status={tour.status} /><TourPrint tour={tour} /></div>
      </div>
      <div className="detail-grid">
        <div className="detail-column">
          <DriverAccountNotice tour={tour} canManage={canManage} busy={update.isPending} onSave={() => update.mutate(tour)} />
          <TourStatusPanel tour={tour} canManage={canManage} canRun={canRun} />
          <TourProof tour={tour} canRun={canRun} />
          <Card title="Tourdaten" actions={editable && !editing && <button type="button" className="btn btn--sm btn--secondary" onClick={() => { update.reset(); setEditing(true) }}>Bearbeiten</button>}>
            {editing && editable
              ? <TourForm tour={tour} busy={update.isPending} error={update.error ? transportError(update.error) : undefined} submitLabel="Änderungen speichern"
                  onSubmit={input => update.mutate(input)} onCancel={() => setEditing(false)} />
              : <TourData tour={tour} />}
          </Card>
          <TourCargo tour={tour} canManage={canManage} />
        </div>
        <aside className="detail-column">
          <TourMileage tour={tour} canRun={canRun} />
          <TourPrice tour={tour} canManage={canManage && !editing} />
          <TourCosts tour={tour} canManage={canManage} />
          <TourLog tour={tour} canRun={canRun} />
        </aside>
      </div>
    </div>
  )
}

export default TransportDetail
