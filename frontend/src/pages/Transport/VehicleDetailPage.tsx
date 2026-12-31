import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { SkeletonText } from '../../components/Skeleton/SkeletonLoader'
import { canAdministerStock } from '../../services/equipmentStock'
import { transportApi, transportError } from '../../services/transport'
import { useAuthStore } from '../../stores/authStore'
import { FUEL_LABELS, VEHICLE_TYPE_LABELS, type SettableVehicleStatus, type Vehicle, type VehicleInput } from '../../types/transport'
import { DueDate } from './DueDate'
import { TourList } from './TourList'
import { formatCents, formatKg, formatKm, formatM3 } from './transportFormat'
import { Card, DetailRow, VehicleStatusBadge } from './transportViews'
import { useCanManageTransport, useTransportMutation } from './useTransport'
import { VehicleForm } from './VehicleForm'
import './Transport.scss'

function VehicleActions({ vehicle }: { vehicle: Vehicle }) {
  const navigate = useNavigate()
  const isAdmin = canAdministerStock(useAuthStore(state => state.token))
  const [confirm, setConfirm] = useState<'retire' | 'delete' | null>(null)
  const status = useTransportMutation((next: SettableVehicleStatus) => transportApi.setVehicleStatus(vehicle.id, next), 'Fahrzeugstatus geändert')
  const remove = useTransportMutation(() => transportApi.deleteVehicle(vehicle.id), 'Fahrzeug gelöscht', () => navigate('/transport?tab=vehicles', { replace: true }))
  const button = (next: SettableVehicleStatus, label: string) => (
    <button type="button" className="btn btn--secondary" disabled={status.isPending} onClick={() => status.mutate(next)}>{label}</button>
  )
  return (
    <Card title="Status ändern">
      {vehicle.status === 'in_use' && <p className="transport-hint">Das Fahrzeug ist auf einer Tour. Der Status ist wieder änderbar, sobald die Tour abgeschlossen ist.</p>}
      {vehicle.status === 'available' && button('maintenance', 'In die Werkstatt')}
      {vehicle.status === 'maintenance' && button('available', 'Aus der Werkstatt zurück')}
      {vehicle.status === 'retired' && button('available', 'Wieder in Betrieb nehmen')}
      {(vehicle.status === 'available' || vehicle.status === 'maintenance') && (
        <button type="button" className="btn btn--danger" disabled={status.isPending} onClick={() => setConfirm('retire')}>Stilllegen</button>
      )}
      {isAdmin && vehicle.status !== 'in_use' && (
        <button type="button" className="btn btn--danger" disabled={remove.isPending} onClick={() => setConfirm('delete')}>Endgültig löschen</button>
      )}
      <ConfirmationDialog isOpen={confirm === 'retire'} title="Fahrzeug stilllegen" confirmLabel="Stilllegen" danger
        onClose={() => setConfirm(null)} onConfirm={() => { setConfirm(null); status.mutate('retired') }}>
        {vehicle.name} steht danach nicht mehr für neue Touren zur Auswahl. Bisherige Touren bleiben erhalten.
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={confirm === 'delete'} title="Fahrzeug löschen" confirmLabel="Endgültig löschen" danger
        onClose={() => setConfirm(null)} onConfirm={() => { setConfirm(null); remove.mutate() }}>
        {vehicle.name} wird unwiderruflich gelöscht. Das geht nur, wenn es keine Touren zu diesem Fahrzeug gibt.
      </ConfirmationDialog>
    </Card>
  )
}

function VehicleData({ vehicle }: { vehicle: Vehicle }) {
  const { loading_length_m: length, loading_width_m: width, loading_height_m: height } = vehicle
  const metres = (value: number | null) => value === null ? '–' : value.toLocaleString('de-DE')
  return (
    <dl className="detail-card__content">
      <DetailRow label="Kennzeichen">{vehicle.license_plate ? <span className="license-plate">{vehicle.license_plate}</span> : 'Nicht hinterlegt'}</DetailRow>
      <DetailRow label="Fahrzeugtyp">{VEHICLE_TYPE_LABELS[vehicle.type]}</DetailRow>
      <DetailRow label="Führerschein">{vehicle.license_class ? `Klasse ${vehicle.license_class}` : 'Nicht festgelegt'}</DetailRow>
      <DetailRow label="Nutzlast">{vehicle.payload_kg === null ? 'Nicht hinterlegt' : formatKg(vehicle.payload_kg)}</DetailRow>
      <DetailRow label="Ladevolumen">{vehicle.volume_m3 === null ? 'Nicht hinterlegt' : formatM3(vehicle.volume_m3)}</DetailRow>
      <DetailRow label="Laderaum (L × B × H)">{length ?? width ?? height ? `${metres(length)} × ${metres(width)} × ${metres(height)} m` : 'Nicht hinterlegt'}</DetailRow>
      <DetailRow label="Antrieb">{FUEL_LABELS[vehicle.fuel_type] ?? (vehicle.fuel_type || 'Nicht hinterlegt')}</DetailRow>
      <DetailRow label="Kilometerstand">{formatKm(vehicle.current_odometer_km)}</DetailRow>
      <DetailRow label="Preis je km">{vehicle.km_rate_cents === null ? 'Nicht hinterlegt' : `${formatCents(vehicle.km_rate_cents)} netto`}</DetailRow>
      <DetailRow label="Hauptuntersuchung"><DueDate date={vehicle.hu_due_date} /></DetailRow>
      <DetailRow label="UVV-Prüfung"><DueDate date={vehicle.uvv_due_date} /></DetailRow>
      {vehicle.notes && <DetailRow label="Bemerkungen"><span className="transport-text">{vehicle.notes}</span></DetailRow>}
    </dl>
  )
}

function VehicleDetailPage() {
  const { id = '' } = useParams<{ id: string }>()
  const [editing, setEditing] = useState(false)
  const canManage = useCanManageTransport()
  const { data: vehicle, isLoading, error, refetch } = useQuery({ queryKey: ['transport', 'vehicle', id], queryFn: () => transportApi.getVehicle(id) })
  const update = useTransportMutation((input: VehicleInput) => transportApi.updateVehicle(id, input), 'Fahrzeug gespeichert', () => setEditing(false))
  const back = <Link className="btn btn--sm btn--secondary" to="/transport?tab=vehicles">Zur Fahrzeugliste</Link>

  if (isLoading) return <div className="transport-module">{back}<SkeletonText lines={6} /></div>
  if (error || !vehicle) return <div className="transport-module">{back}<ErrorState title="Fahrzeug konnte nicht geladen werden" description={transportError(error)} onRetry={() => void refetch()} /></div>

  return (
    <div className="transport-module">
      <div className="page-header">
        <div>{back}<h1 className="page-title">{vehicle.name}</h1></div>
        <VehicleStatusBadge status={vehicle.status} />
      </div>
      <div className={canManage ? 'detail-grid' : undefined}>
        <Card title="Fahrzeugdaten" actions={canManage && !editing && <button type="button" className="btn btn--sm btn--secondary" onClick={() => { update.reset(); setEditing(true) }}>Bearbeiten</button>}>
          {editing
            ? <VehicleForm vehicle={vehicle} busy={update.isPending} error={update.error ? transportError(update.error) : undefined} submitLabel="Änderungen speichern"
                onSubmit={input => update.mutate(input)} onCancel={() => setEditing(false)} />
            : <VehicleData vehicle={vehicle} />}
        </Card>
        {canManage && <VehicleActions vehicle={vehicle} />}
      </div>
      <Card title="Touren mit diesem Fahrzeug">
        <TourList id="vehicle-tours" vehicleId={vehicle.id} emptyText="Mit diesem Fahrzeug wurde noch keine Tour geplant." />
      </Card>
    </div>
  )
}

export default VehicleDetailPage
