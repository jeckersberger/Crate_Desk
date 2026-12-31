import { useNavigate, useSearchParams } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { transportApi, transportError } from '../../services/transport'
import { TourForm } from './TourForm'
import { useCanManageTransport, useTransportMutation } from './useTransport'
import './Transport.scss'

function NewTourPage() {
  const navigate = useNavigate()
  const projectId = useSearchParams()[0].get('project_id') ?? undefined
  const canManage = useCanManageTransport()
  const create = useTransportMutation(transportApi.createTour, 'Tour angelegt', tour => navigate(`/transport/tours/${tour.id}`, { replace: true }))
  if (!canManage) return <ErrorState variant="permission" description="Touren können nur Administratoren und Manager planen." />
  return (
    <div className="transport-module">
      <div className="page-header">
        <div>
          <h1 className="page-title">Neue Tour</h1>
          <p className="page-subtitle">Zeitraum, Fahrzeug und Fahrer planen. Die Ladung wird danach in der Tour erfasst.</p>
        </div>
      </div>
      <div className="detail-card">
        <TourForm projectId={projectId} busy={create.isPending} error={create.error ? transportError(create.error) : undefined} submitLabel="Tour anlegen"
          onSubmit={input => create.mutate(input)} onCancel={() => navigate(projectId ? `/projects/${projectId}` : '/transport')} />
      </div>
    </div>
  )
}

export default NewTourPage
