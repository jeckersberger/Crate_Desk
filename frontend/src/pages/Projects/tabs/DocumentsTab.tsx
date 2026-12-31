import { useMutation, useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import type { Project } from '../../../types/project'
import { AttachmentsCard } from '../../../components/Attachments/AttachmentsCard'
import { BusinessDocumentsCard } from '../../Documents/BusinessDocumentsCard'
import { DOCUMENT_STATUS_LABELS, DOCUMENT_TYPE_LABELS, documentApi, type BusinessDocument, type DocumentStatus } from '../../../services/document'
import { useNotificationStore } from '../../../stores/notificationStore'
import '../ProjectDetail.scss'

/** Files and text documents that belong to one project. */
export function DocumentsTab({ project }: { project: Project }) {
  const notify = useNotificationStore(state => state.addNotification)
  const { data, isLoading, error, refetch } = useQuery({ queryKey: ['documents'], queryFn: documentApi.list })
  const download = useMutation({
    mutationFn: (item: BusinessDocument) => documentApi.download(item.id, `${item.document_number}.txt`),
    onError: () => notify('Das Dokument konnte nicht heruntergeladen werden.', 'error'),
  })
  const documents = (data ?? []).filter(item => item.reference_id === project.id)

  return (
    <div>
      <div className="module-ui finance-ui" style={{ marginBottom: 'var(--spacing-6)' }}>
        <BusinessDocumentsCard kinds={['order_confirmation', 'delivery_note', 'return_note']} projectId={project.id} />
      </div>
      <AttachmentsCard referenceType="project" referenceId={project.id} title="Dateien zum Projekt" />
      <div className="sectionHeader" style={{ marginTop: 'var(--spacing-6)' }}>
        <h3 className="sectionTitle">Dokumente{data ? ` (${documents.length})` : ''}</h3>
      </div>
      {isLoading ? <p className="emptyStateText">Dokumente werden geladen …</p>
        : error ? <p role="alert">Dokumente konnten nicht geladen werden. <button className="btn btn--secondary" onClick={() => void refetch()}>Erneut versuchen</button></p>
        : documents.length === 0 ? <p className="emptyStateText">Zu diesem Projekt gibt es noch keine Dokumente. Neue legen Sie unter <Link to="/documents/new">Dokumente</Link> an.</p>
        : (
          <div style={{ overflowX: 'auto' }}>
            <table className="dataTable">
              <thead><tr><th>Typ</th><th>Name</th><th>Nummer</th><th>Erstellt</th><th>Status</th><th>Aktionen</th></tr></thead>
              <tbody>
                {documents.map(item => (
                  <tr key={item.id}>
                    <td>{DOCUMENT_TYPE_LABELS[item.type] ?? item.type}</td>
                    <td><Link to={`/documents/${item.id}`}>{item.title}</Link></td>
                    <td>{item.document_number}</td>
                    <td>{new Date(item.created_at).toLocaleDateString('de-DE')}</td>
                    <td>{DOCUMENT_STATUS_LABELS[item.status as DocumentStatus] ?? item.status}</td>
                    <td>{item.content && <button className="btn btn--secondary btn--sm" disabled={download.isPending} onClick={() => download.mutate(item)}>Herunterladen</button>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
    </div>
  )
}
