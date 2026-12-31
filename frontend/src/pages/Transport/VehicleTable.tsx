import { Link } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { transportError } from '../../services/transport'
import { VEHICLE_TYPE_LABELS } from '../../types/transport'
import { DueDate } from './DueDate'
import { formatKg, formatKm, formatM3 } from './transportFormat'
import { VehicleStatusBadge } from './transportViews'
import { useVehicles } from './useTransport'

export function VehicleTable({ showRetired }: { showRetired: boolean }) {
  const { data, isLoading, error, refetch } = useVehicles()
  if (isLoading) return <SkeletonTable rows={4} columns={6} />
  if (error || !data) return <ErrorState compact title="Fahrzeuge konnten nicht geladen werden" description={transportError(error)} onRetry={() => void refetch()} />

  const vehicles = data.filter(vehicle => showRetired || vehicle.status !== 'retired')
  if (!vehicles.length) {
    return <EmptyState title="Keine Fahrzeuge vorhanden" description={data.length ? 'Alle Fahrzeuge sind stillgelegt.' : 'Lege das erste Fahrzeug an, um Touren damit zu planen.'} />
  }
  return (
    <div className="vehicle-table-wrapper">
      <table className="vehicle-table">
        <thead>
          <tr><th>Fahrzeug</th><th>Kennzeichen</th><th>Typ</th><th>Kapazität</th><th>Kilometerstand</th><th>HU / UVV</th><th>Status</th></tr>
        </thead>
        <tbody>
          {vehicles.map(vehicle => (
            <tr key={vehicle.id}>
              <td><Link className="vehicle-table__name" to={`/transport/vehicles/${vehicle.id}`}>{vehicle.name}</Link></td>
              <td>{vehicle.license_plate ? <span className="license-plate">{vehicle.license_plate}</span> : '–'}</td>
              <td>{VEHICLE_TYPE_LABELS[vehicle.type]}</td>
              <td>{formatKg(vehicle.payload_kg)} / {formatM3(vehicle.volume_m3)}</td>
              <td>{formatKm(vehicle.current_odometer_km)}</td>
              <td><DueDate date={vehicle.hu_due_date} /> / <DueDate date={vehicle.uvv_due_date} /></td>
              <td><VehicleStatusBadge status={vehicle.status} /></td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
