import { useNavigate } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { transportApi, transportError } from '../../services/transport'
import { useCanManageTransport, useTransportMutation } from './useTransport'
import { VehicleForm } from './VehicleForm'
import './Transport.scss'

function NewVehiclePage() {
  const navigate = useNavigate()
  const canManage = useCanManageTransport()
  const create = useTransportMutation(transportApi.createVehicle, 'Fahrzeug angelegt', vehicle => navigate(`/transport/vehicles/${vehicle.id}`, { replace: true }))
  if (!canManage) return <ErrorState variant="permission" description="Fahrzeuge können nur Administratoren und Manager anlegen." />
  return (
    <div className="transport-module">
      <div className="page-header">
        <div>
          <h1 className="page-title">Neues Fahrzeug</h1>
          <p className="page-subtitle">Kennzeichen, Ladekapazität und Prüftermine erfassen.</p>
        </div>
      </div>
      <div className="detail-card">
        <VehicleForm busy={create.isPending} error={create.error ? transportError(create.error) : undefined} submitLabel="Fahrzeug anlegen"
          onSubmit={input => create.mutate(input)} onCancel={() => navigate('/transport?tab=vehicles')} />
      </div>
    </div>
  )
}

export default NewVehiclePage
