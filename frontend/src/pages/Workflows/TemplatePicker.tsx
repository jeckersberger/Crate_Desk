import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import ErrorState from '../../components/ErrorState/ErrorState'
import { Modal } from '../../components/Modal/Modal'
import { SkeletonText } from '../../components/Skeleton/SkeletonLoader'
import { wireError } from '../../services/moduleWire'
import { workflowService } from '../../services/workflow'
import { toast } from '../../utils/toasts'

export function TemplatePicker({ onClose }: { onClose: () => void }) {
  const client = useQueryClient()
  const templates = useQuery({ queryKey: ['workflow', 'templates'], queryFn: workflowService.templates })
  const create = useMutation({
    mutationFn: workflowService.createFromTemplate,
    onSuccess: async saved => {
      toast.success('Vorlage übernommen', saved.name)
      await client.invalidateQueries({ queryKey: ['workflow'] })
      onClose()
    },
  })
  return (
    <Modal isOpen onClose={create.isPending ? () => undefined : onClose} title="Vorlage übernehmen" size="lg">
      <div className="module-ui">
        <p className="module-hint">Die Vorlage wird als eigene Definition kopiert und kann danach bearbeitet werden.</p>
        {create.error && <div className="module-alert" role="alert">{wireError(create.error)}</div>}
        {templates.isPending && <SkeletonText lines={6} />}
        {templates.error && <ErrorState compact title="Vorlagen konnten nicht geladen werden" description={wireError(templates.error)} onRetry={() => void templates.refetch()} />}
        {templates.data?.map(template => (
          <article key={template.name} className="module-card" aria-label={template.name}>
            <h3>{template.name}</h3>
            <p className="module-hint">{template.description}</p>
            <ol>{template.steps.map(step => <li key={step.name}>{step.name}</li>)}</ol>
            <div className="module-actions">
              <button type="button" className="btn btn--primary btn--sm" disabled={create.isPending} onClick={() => create.mutate(template.name)}>Übernehmen</button>
            </div>
          </article>
        ))}
      </div>
    </Modal>
  )
}
