import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ListChecks } from 'lucide-react'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { SkeletonTable } from '../../components/Skeleton/SkeletonLoader'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { canManageStock } from '../../services/equipmentStock'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { workflowService } from '../../services/workflow'
import { useAuthStore } from '../../stores/authStore'
import { workflowStatusLabels } from '../../types/workflow'
import { InstanceDetail } from './InstanceDetail'
import { StartForm } from './StartForm'

export function InstancesPanel({ onShowDefinitions }: { onShowDefinitions: () => void }) {
  const canManage = canManageStock(useAuthStore(state => state.token))
  const [search, setSearch] = useState('')
  const [status, setStatus] = useState('active')
  const [starting, setStarting] = useState(false)
  const [selected, setSelected] = useState('')
  const instances = useQuery({ queryKey: ['workflow', 'instances'], queryFn: workflowService.instances })

  if (instances.isPending) return <SkeletonTable rows={5} columns={5} />
  if (instances.error) return <ErrorState title="Abläufe konnten nicht geladen werden" description={wireError(instances.error)} onRetry={() => void instances.refetch()} />

  const term = search.trim().toLocaleLowerCase('de')
  const visible = instances.data.filter(instance => (status === 'all' || instance.status === status) &&
    `${instance.definition_name} ${instance.reference_label}`.toLocaleLowerCase('de').includes(term))
  return (
    <>
      {canManage && <div className="module-actions"><button type="button" className="btn btn--primary" onClick={() => setStarting(true)}>Ablauf starten</button></div>}
      {instances.data.length === 0
        ? <EmptyState icon={ListChecks} title="Noch keine Abläufe gestartet" description="Starten Sie eine Definition für ein Projekt oder einen anderen Anlass." actionLabel="Definitionen ansehen" onAction={onShowDefinitions} />
        : <>
            <div className="module-filters">
              <Input id="instance-search" type="search" label="Ablauf oder Projekt suchen" value={search} onChange={event => setSearch(event.target.value)} />
              <Select id="instance-status" label="Status" value={status} onChange={event => setStatus(event.target.value)}
                options={[...Object.entries(workflowStatusLabels).map(([value, label]) => ({ value, label })), { value: 'all', label: 'Alle' }]} />
            </div>
            {visible.length === 0 ? <p className="module-hint">Kein Ablauf passt zu Suche und Status.</p> : (
              <div className="module-table-wrap">
                <table className="module-table">
                  <thead><tr><th>Ablauf</th><th>Für</th><th>Nächster Schritt</th><th>Gestartet</th><th>Status</th><th>Aktion</th></tr></thead>
                  <tbody>
                    {visible.map(instance => (
                      <tr key={instance.id}>
                        <td>{instance.definition_name}</td>
                        <td>{instance.reference_label || '—'}</td>
                        <td>{instance.status === 'active' ? instance.steps[instance.current_step]?.name ?? '—' : '—'}<small>{instance.current_step} von {instance.steps.length} erledigt</small></td>
                        <td>{formatDateTime(instance.started_at)}</td>
                        <td><StatusBadge status={instance.status} label={workflowStatusLabels[instance.status]} size="sm" /></td>
                        <td><button type="button" className="btn btn--secondary btn--sm" aria-label={`${instance.definition_name} ${instance.reference_label} öffnen`} onClick={() => setSelected(instance.id)}>Öffnen</button></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </>}
      {starting && <StartForm onClose={() => setStarting(false)} onStarted={instance => setSelected(instance.id)} />}
      {selected && <InstanceDetail id={selected} onClose={() => setSelected('')} />}
    </>
  )
}
