import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useSearchParams } from 'react-router-dom'
import { apiErrorMessage } from '../../services/apiError'
import { documentApi } from '../../services/document'
import { usePermissions } from '../../services/roles'
import { useNotificationStore } from '../../stores/notificationStore'
import { DocumentForm } from './DocumentForm'
import '../Equipment/Equipment.scss'

function NewDocumentPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [params] = useSearchParams()
  const { write } = usePermissions()
  const notify = useNotificationStore(state => state.addNotification)
  const create = useMutation({
    mutationFn: documentApi.create,
    onSuccess: created => {
      notify(`„${created.title}“ wurde als Entwurf gespeichert.`, 'success')
      void queryClient.invalidateQueries({ queryKey: ['documents'] })
      navigate(`/documents/${created.id}`)
    },
  })

  return (
    <div className="equipment-form-page">
      <div className="page-header"><div>
        <h1 className="page-title">Neues Dokument</h1>
        <p className="page-subtitle">Das Dokument wird als Entwurf angelegt und bleibt bis zur Fertigstellung bearbeitbar.</p>
      </div></div>
      {write ? (
        <DocumentForm
          initialType={params.get('type') ?? undefined}
          submitLabel="Dokument erstellen"
          pending={create.isPending}
          error={create.isError ? apiErrorMessage(create.error, 'Das Dokument konnte nicht erstellt werden.') : undefined}
          onSubmit={data => create.mutate(data)}
          onCancel={() => navigate('/documents')}
        />
      ) : <p role="alert">Mit Ihrer Rolle können Sie keine Dokumente anlegen. <Link to="/documents">Zurück zu den Dokumenten</Link></p>}
    </div>
  )
}

export default NewDocumentPage
