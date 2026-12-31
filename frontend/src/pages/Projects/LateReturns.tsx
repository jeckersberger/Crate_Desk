import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { loadLateReturns } from '../../services/projectPeriod'
import { loadProjectRefs } from '../../services/projects'
import { useAuthStore } from '../../stores/authStore'
import type { Project } from '../../types/project'
import { momentText } from '../../utils/berlinTime'
import '../../styles/modulePage.scss'

const over: Project['status'][] = ['completed', 'invoiced', 'archived', 'cancelled']

/** Warnt, wenn ein anderes Projekt gebuchtes Material noch nicht zurückgegeben hat. */
export function LateReturns({ project }: { project: Project }) {
  const session = useAuthStore(state => state.sessionId)
  const late = useQuery({ queryKey: ['late-returns', session, project.id], queryFn: () => loadLateReturns(project.id), enabled: !over.includes(project.status), staleTime: 60_000, refetchInterval: 5 * 60_000 })
  const rows = late.data ?? [], ids = [...new Set(rows.map(row => row.project_id))].sort()
  const names = useQuery({ queryKey: ['project-refs', session, ids], queryFn: () => loadProjectRefs(ids), enabled: ids.length > 0 })
  if (late.error) return <p className="module-hint">Ob anderes Material überfällig ist, konnte nicht geprüft werden.</p>
  if (!rows.length) return null
  return (
    <div className="module-ui">
      <div className="module-alert" role="alert" aria-label="Überfällige Rückgaben">
        <strong>Material für dieses Projekt ist noch nicht zurück.</strong>
        <ul>{rows.map(row => (
          <li key={`${row.equipment_id}:${row.project_id}`}>
            {row.quantity} × <Link to={`/equipment/${row.equipment_id}`}>{row.equipment_name}</Link> bei <Link to={`/projects/${row.project_id}?tab=equipment`}>{names.data?.[row.project_id]?.name ?? 'einem anderen Projekt'}</Link>,
            fällig war {momentText(row.due_at)}, gebraucht ab {momentText(row.needed_at)}
          </li>
        ))}</ul>
      </div>
    </div>
  )
}
