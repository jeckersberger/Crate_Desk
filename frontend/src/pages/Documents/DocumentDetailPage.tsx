import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { AttachmentsCard } from '../../components/Attachments/AttachmentsCard'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { apiErrorMessage } from '../../services/apiError'
import { DOCUMENT_STATUS_LABELS, DOCUMENT_TRANSITIONS, DOCUMENT_TYPE_LABELS, documentApi, type DocumentInput, type DocumentStatus } from '../../services/document'
import { usePermissions } from '../../services/roles'
import { useNotificationStore } from '../../stores/notificationStore'
import { DocumentForm } from './DocumentForm'
import '../Equipment/Equipment.scss'

const ACTION_LABELS: Record<DocumentStatus, string> = {
  draft: 'Wieder bearbeiten', generated: 'Fertigstellen', sent: 'Als versendet markieren', signed: 'Unterschrift liegt vor', archived: 'Archivieren',
}
const CONFIRMATIONS: Partial<Record<DocumentStatus, string>> = {
  signed: 'Liegt das unterschriebene Exemplar vor? Hängen Sie den Scan anschließend als Datei an.',
  archived: 'Dokument archivieren? Ein archiviertes Dokument kann nicht mehr geändert werden.',
}

const isStatus = (value: string): value is DocumentStatus => value in DOCUMENT_STATUS_LABELS
const formatTime = (value: string) => new Date(value).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' })

function DocumentDetailPage() {
  const { id = '' } = useParams<{ id: string }>()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { write } = usePermissions()
  const notify = useNotificationStore(state => state.addNotification)
  const [editing, setEditing] = useState(false)

  const { data: document, isLoading, error, refetch } = useQuery({ queryKey: ['document', id], queryFn: () => documentApi.getById(id), enabled: !!id })
  const refresh = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: ['document', id] }),
    queryClient.invalidateQueries({ queryKey: ['documents'] }),
  ])
  const save = useMutation({
    mutationFn: (data: DocumentInput) => documentApi.update(id, data),
    onSuccess: async () => { await refresh(); setEditing(false); notify('Das Dokument wurde gespeichert.', 'success') },
  })
  const changeStatus = useMutation({
    mutationFn: (status: DocumentStatus) => documentApi.changeStatus(id, status),
    onSuccess: async changed => { await refresh(); notify(`Neuer Status: ${isStatus(changed.status) ? DOCUMENT_STATUS_LABELS[changed.status] : changed.status}`, 'success') },
    onError: failure => notify(apiErrorMessage(failure, 'Der Status konnte nicht geändert werden.'), 'error'),
  })
  const download = useMutation({
    mutationFn: () => documentApi.download(id, `${document?.document_number ?? 'dokument'}.txt`),
    onError: () => notify('Das Dokument konnte nicht heruntergeladen werden.', 'error'),
  })

  if (isLoading) return <div className="equipment-detail-page"><h1 className="page-title">Dokument wird geladen …</h1></div>
  if (error || !document) return (
    <div className="equipment-detail-page">
      <h1 className="page-title">Dokument nicht verfügbar</h1>
      <p role="alert">{apiErrorMessage(error, 'Das Dokument konnte nicht geladen werden.')}</p>
      <div className="detail-actions">
        <button className="btn btn--secondary" onClick={() => navigate('/documents')}>Zurück zu den Dokumenten</button>
        <button className="btn btn--primary" onClick={() => void refetch()}>Erneut versuchen</button>
      </div>
    </div>
  )

  const status = isStatus(document.status) ? document.status : null
  if (editing) return (
    <div className="equipment-form-page">
      <h1 className="page-title">Entwurf bearbeiten</h1>
      <DocumentForm
        initial={document}
        submitLabel="Änderungen speichern"
        pending={save.isPending}
        error={save.isError ? apiErrorMessage(save.error, 'Das Dokument konnte nicht gespeichert werden.') : undefined}
        onSubmit={data => save.mutate(data)}
        onCancel={() => { save.reset(); setEditing(false) }}
      />
    </div>
  )

  const rows: Array<[string, React.ReactNode]> = [
    ['Nummer', document.document_number],
    ['Typ', DOCUMENT_TYPE_LABELS[document.type] ?? document.type],
    ['Status', <StatusBadge key="status" status={document.status} label={status ? DOCUMENT_STATUS_LABELS[status] : document.status} />],
    ...(document.reference_type === 'project' && document.reference_id ? [['Projekt', <Link key="project" to={`/projects/${document.reference_id}`}>Projekt öffnen</Link>] as [string, React.ReactNode]] : []),
    ['Erstellt', formatTime(document.created_at)],
    ['Zuletzt geändert', formatTime(document.updated_at)],
  ]
  const requestStatus = (next: DocumentStatus) => {
    const question = CONFIRMATIONS[next]
    if (!question || window.confirm(question)) changeStatus.mutate(next)
  }

  return (
    <div className="equipment-detail-page">
      <div className="page-header"><div>
        <h1 className="page-title">{document.title}</h1>
        <p className="page-subtitle">{document.document_number}</p>
      </div></div>
      <div className="detail-card">
        <h3 className="detail-card__title">Dokumentinformationen</h3>
        <div className="detail-card__content">
          {rows.map(([label, value]) => (
            <div className="detail-card__row" key={label}>
              <span className="detail-card__row-label">{label}</span>
              <span className="detail-card__row-value">{value}</span>
            </div>
          ))}
        </div>
        <h3 className="detail-card__title">Inhalt</h3>
        {document.content ? <pre style={{ whiteSpace: 'pre-wrap', overflowWrap: 'anywhere', fontFamily: 'inherit' }}>{document.content}</pre> : <p>Kein Text hinterlegt.</p>}
        <div className="detail-actions">
          <button className="btn btn--secondary" onClick={() => navigate('/documents')}>Zurück</button>
          {document.content && <button className="btn btn--secondary" disabled={download.isPending} onClick={() => download.mutate()}>Herunterladen</button>}
          {write && status === 'draft' && <button className="btn btn--secondary" onClick={() => setEditing(true)}>Bearbeiten</button>}
          {write && status && DOCUMENT_TRANSITIONS[status].map(next => (
            <button key={next} className={next === 'archived' || next === 'draft' ? 'btn btn--secondary' : 'btn btn--primary'} disabled={changeStatus.isPending} onClick={() => requestStatus(next)}>{ACTION_LABELS[next]}</button>
          ))}
        </div>
      </div>
      <AttachmentsCard referenceType="document" referenceId={document.id} title="Dateien" />
    </div>
  )
}

export default DocumentDetailPage
