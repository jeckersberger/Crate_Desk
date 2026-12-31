import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import ErrorState from '../../components/ErrorState/ErrorState'
import { TextArea } from '../../components/Form/TextArea'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { SkeletonText } from '../../components/Skeleton/SkeletonLoader'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { formatDateTime, isConflict, wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { workflowService } from '../../services/workflow'
import { useAuthStore } from '../../stores/authStore'
import { workflowStatusLabels, type WorkflowAction, type WorkflowHistoryEntry, type WorkflowInstance } from '../../types/workflow'

function historyText(entry: WorkflowHistoryEntry, instance: WorkflowInstance): string {
  const step = instance.steps[entry.step]?.name ?? `Schritt ${entry.step + 1}`
  switch (entry.action) {
    case 'started': return 'Ablauf gestartet'
    case 'complete': return `Erledigt: ${step}`
    case 'reopen': return `Wieder geöffnet: ${step}`
    case 'cancel': return 'Ablauf abgebrochen'
    case 'notified': return `Benachrichtigung zugestellt: ${step}`
    case 'notify_failed': return `Benachrichtigung fehlgeschlagen: ${step}`
    // Einträge früherer Versionen
    case 'approve': return `Freigegeben: ${step}`
    case 'reject': return `Abgelehnt: ${step}`
    case 'escalate': return `Eskaliert: ${step}`
    default: return entry.action
  }
}

export function InstanceDetail({ id, onClose }: { id: string; onClose: () => void }) {
  const client = useQueryClient()
  const { manage: canManage, write: canWrite } = usePermissions()
  const userId = useAuthStore(state => state.user?.id)
  const detail = useQuery({ queryKey: ['workflow', 'instance', id], queryFn: () => workflowService.instance(id) })
  const [comment, setComment] = useState('')
  const [cancelling, setCancelling] = useState(false)
  const [problem, setProblem] = useState('')
  const change = useMutation({
    mutationFn: ({ instance, action }: { instance: WorkflowInstance; action: WorkflowAction | 'notify' }) =>
      action === 'notify' ? workflowService.notifyAgain(instance.id) : workflowService.act(instance, action, comment),
    onMutate: () => setProblem(''),
    onSuccess: async (_, { action }) => {
      if (action !== 'notify') setComment('')
      await client.invalidateQueries({ queryKey: ['workflow'] })
    },
    onError: async error => {
      setProblem(wireError(error))
      if (isConflict(error)) await client.invalidateQueries({ queryKey: ['workflow'] })
    },
    onSettled: () => setCancelling(false),
  })

  const instance = detail.data
  const due = instance?.status === 'active' ? instance.steps[instance.current_step] : undefined
  // Wie im Dienst: Zuständige mit Schreibrolle dürfen nur ihren aktuellen Schritt abhaken.
  const canComplete = instance?.status === 'active' && (canManage || (canWrite && !!userId && due?.notify_user_id === userId))
  if (instance && cancelling) return (
    <ConfirmationDialog isOpen danger title="Ablauf abbrechen?" confirmLabel="Ablauf abbrechen" busy={change.isPending} onClose={() => setCancelling(false)} onConfirm={() => change.mutate({ instance, action: 'cancel' })}>
      <p>Ein abgebrochener Ablauf kann nicht fortgesetzt werden. Der Verlauf bleibt erhalten{comment.trim() ? `, Ihre Bemerkung „${comment.trim()}“ wird als Grund gespeichert` : ''}.</p>
    </ConfirmationDialog>
  )
  return (
    <Modal isOpen onClose={change.isPending ? () => undefined : onClose} title={instance?.definition_name ?? 'Ablauf'} size="lg">
      <div className="module-ui">
        {detail.isPending && <SkeletonText lines={6} />}
        {detail.error && <ErrorState compact title="Ablauf konnte nicht geladen werden" description={wireError(detail.error)} onRetry={() => void detail.refetch()} />}
        {instance && <>
          <div className="module-head">
            <h2>{instance.reference_label || 'Ohne Zuordnung'}</h2>
            <StatusBadge status={instance.status} label={workflowStatusLabels[instance.status]} />
          </div>
          {instance.notes && <p className="module-text">{instance.notes}</p>}
          <ol className="module-history" aria-label="Schritte">
            {instance.steps.map((step, index) => {
              const done = index < instance.current_step
              return (
                <li key={index} aria-current={step === due ? 'step' : undefined}>
                  <strong>{done ? '✓ ' : ''}{step.name}</strong>
                  {step.description && <p className="module-text">{step.description}</p>}
                  <span>{done ? 'Erledigt' : step === due ? 'An der Reihe' : 'Offen'}{step.notify_user_name && ` · benachrichtigt ${step.notify_user_name}`}</span>
                </li>
              )
            })}
          </ol>
          {problem && <div className="module-alert" role="alert">{problem}</div>}
          {(canComplete || (canManage && instance.status === 'completed')) && <>
            <TextArea id="workflow-comment" label="Bemerkung" rows={2} maxLength={2000} value={comment} onChange={event => setComment(event.target.value)} />
            <div className="module-actions">
              {canManage && instance.status === 'active' && <button type="button" className="btn btn--danger" disabled={change.isPending} onClick={() => setCancelling(true)}>Ablauf abbrechen</button>}
              {canManage && instance.current_step > 0 && <button type="button" className="btn btn--secondary" disabled={change.isPending} onClick={() => change.mutate({ instance, action: 'reopen' })}>Letzten Schritt wieder öffnen</button>}
              {canManage && due?.notify_user_id && <button type="button" className="btn btn--secondary" disabled={change.isPending} onClick={() => change.mutate({ instance, action: 'notify' })}>Erneut benachrichtigen</button>}
              {canComplete && <button type="button" className="btn btn--primary" disabled={change.isPending} onClick={() => change.mutate({ instance, action: 'complete' })}>{due ? `„${due.name}“ erledigt` : 'Ablauf abschließen'}</button>}
            </div>
          </>}
          <h2>Verlauf</h2>
          <ol className="module-history" aria-label="Verlauf">
            {instance.actions.map(entry => (
              <li key={entry.id}>
                <strong>{historyText(entry, instance)}</strong>
                {entry.comment && <p className="module-text">{entry.comment}</p>}
                <span>{formatDateTime(entry.created_at)}{entry.performed_by_name && ` · ${entry.performed_by_name}`}</span>
              </li>
            ))}
          </ol>
        </>}
      </div>
    </Modal>
  )
}
