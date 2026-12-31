import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { api } from '../../services/api'
import { captureAuthSession, assertAuthSession } from '../../services/authSession'
import { useAuthStore } from '../../stores/authStore'
import { record, unwrapStock } from '../../types/equipmentStock'
export function AvailabilityProjectLink({ projectId }: { projectId: string }) {
  const session = useAuthStore(s => s.sessionId)
  const name = useQuery({ queryKey: ['availability-project-name', session, projectId], retry: false, staleTime: 60000, queryFn: async () => {
    const scope = captureAuthSession(), value = unwrapStock((await api.get(`/api/v1/projects/${projectId}`, { authSession: scope })).data)
    assertAuthSession(scope)
    if (!record(value) || value.id !== projectId || value.tenant_id !== scope.tenantId || typeof value.name !== 'string' || !value.name.trim()) throw new Error('Projektname nicht verfügbar.')
    return value.name
  } })
  return <Link to={`/projects/${projectId}`}>{name.data ? `${name.data} öffnen` : `Projekt ${projectId.slice(0, 8)} öffnen`}</Link>
}
