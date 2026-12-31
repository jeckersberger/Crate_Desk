import { useMutation, useQueryClient } from '@tanstack/react-query'
import { projectApi } from '../../services/api'
import { wireError } from '../../services/moduleWire'
import { nextProjectStatuses, PROJECT_STATUS_LABELS, type Project } from '../../types/project'
import { toast } from '../../utils/toasts'

/** Der übliche nächste Schritt eines Auftrags; Stornieren und Rückschritte bleiben im Formular. */
export function ProjectNextStep({ project }: { project: Project }) {
  const client = useQueryClient()
  const next = nextProjectStatuses(project.status).find(option => option.value !== project.status && option.value !== 'cancelled' && !(project.status === 'completed' && option.value === 'active'))?.value
  const save = useMutation({
    mutationFn: () => projectApi.updateStatus(project.id, next!),
    onSuccess: () => toast.success('Status geändert', `${project.name}: ${PROJECT_STATUS_LABELS[next!]}`),
    onError: error => toast.error('Status nicht geändert', wireError(error)),
    onSettled: () => Promise.all(['project', 'project-list', 'projects-calendar', 'overview'].map(key => client.invalidateQueries({ queryKey: [key] }))),
  })
  if (!next) return null
  return (
    <button type="button" className="btn btn--primary" disabled={save.isPending} onClick={() => save.mutate()}>
      {save.isPending ? 'Wird gespeichert…' : `Weiter zu „${PROJECT_STATUS_LABELS[next]}“`}
    </button>
  )
}
