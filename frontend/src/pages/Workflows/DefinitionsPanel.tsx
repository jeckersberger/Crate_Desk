import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ListChecks } from 'lucide-react'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonCard } from '../../components/Skeleton/SkeletonLoader'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { canManageStock } from '../../services/equipmentStock'
import { wireError } from '../../services/moduleWire'
import { workflowService } from '../../services/workflow'
import { useAuthStore } from '../../stores/authStore'
import type { WorkflowDefinition } from '../../types/workflow'
import { toast } from '../../utils/toasts'
import { DefinitionForm } from './DefinitionForm'
import { StartForm } from './StartForm'
import { TemplatePicker } from './TemplatePicker'

type Dialog = { kind: 'new' | 'templates' } | { kind: 'edit' | 'start'; definition: WorkflowDefinition }

export function DefinitionsPanel({ onStarted }: { onStarted: () => void }) {
  const client = useQueryClient()
  const canManage = canManageStock(useAuthStore(state => state.token))
  const [dialog, setDialog] = useState<Dialog | null>(null)
  const definitions = useQuery({ queryKey: ['workflow', 'definitions'], queryFn: workflowService.definitions })
  const toggle = useMutation({
    mutationFn: (definition: WorkflowDefinition) => workflowService.setActive(definition.id, !definition.is_active),
    onSuccess: async saved => {
      toast.success(saved.is_active ? 'Definition aktiviert' : 'Definition deaktiviert', saved.name)
      await client.invalidateQueries({ queryKey: ['workflow'] })
    },
    onError: error => toast.error('Definition wurde nicht geändert', wireError(error)),
  })

  if (definitions.isPending) return <SkeletonCard count={3} />
  if (definitions.error) return <ErrorState title="Definitionen konnten nicht geladen werden" description={wireError(definitions.error)} onRetry={() => void definitions.refetch()} />

  const close = () => setDialog(null)
  return (
    <>
      <div className="module-head">
        <p className="module-hint">Eine Definition legt die Schritte fest. Änderungen gelten für neu gestartete Abläufe.</p>
        {canManage && (
          <div className="module-actions">
            <button type="button" className="btn btn--secondary" onClick={() => setDialog({ kind: 'templates' })}>Aus Vorlage</button>
            <button type="button" className="btn btn--primary" onClick={() => setDialog({ kind: 'new' })}>Definition anlegen</button>
          </div>
        )}
      </div>
      {definitions.data.length === 0 && <EmptyState icon={ListChecks} title="Noch keine Definitionen" description="Legen Sie eigene Schritte fest oder übernehmen Sie eine Vorlage." />}
      <div className="module-cards">
        {definitions.data.map(definition => (
          <article key={definition.id} className={`module-card ${definition.is_active ? '' : 'module-card--muted'}`} aria-label={definition.name}>
            <div className="module-head">
              <h3>{definition.name}</h3>
              <StatusBadge status={definition.is_active ? 'active' : 'inactive'} label={definition.is_active ? 'Aktiv' : 'Deaktiviert'} size="sm" />
            </div>
            {definition.description && <p className="module-hint module-text">{definition.description}</p>}
            {definition.steps.length === 0
              ? <p className="module-hint">Ohne Schritte. Zum Starten zuerst bearbeiten.</p>
              : <ol>{definition.steps.map((step, index) => <li key={index}>{step.name}{step.notify_user_name && ` (benachrichtigt ${step.notify_user_name})`}</li>)}</ol>}
            <p className="module-hint">{definition.instance_count ? `${definition.instance_count}-mal gestartet` : 'Noch nicht gestartet'}</p>
            {canManage && (
              <div className="module-actions">
                {definition.is_active && definition.steps.length > 0 && <button type="button" className="btn btn--primary btn--sm" onClick={() => setDialog({ kind: 'start', definition })}>Starten</button>}
                <button type="button" className="btn btn--secondary btn--sm" onClick={() => setDialog({ kind: 'edit', definition })}>Bearbeiten</button>
                <button type="button" className="btn btn--secondary btn--sm" disabled={toggle.isPending} onClick={() => toggle.mutate(definition)}>{definition.is_active ? 'Deaktivieren' : 'Aktivieren'}</button>
              </div>
            )}
          </article>
        ))}
      </div>
      {dialog?.kind === 'new' && <DefinitionForm onClose={close} />}
      {dialog?.kind === 'edit' && <DefinitionForm definition={dialog.definition} onClose={close} />}
      {dialog?.kind === 'templates' && <TemplatePicker onClose={close} />}
      {dialog?.kind === 'start' && <StartForm definitionId={dialog.definition.id} onClose={close} onStarted={onStarted} />}
    </>
  )
}
