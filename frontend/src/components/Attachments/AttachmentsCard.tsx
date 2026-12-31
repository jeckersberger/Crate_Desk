import { useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Paperclip, Trash2, Upload } from 'lucide-react'
import { ATTACHMENT_ACCEPT, attachmentApi, formatFileSize, type Attachment } from '../../services/document'
import { apiErrorMessage } from '../../services/apiError'
import { Input } from '../Form/Input'
import { usePermissions } from '../../services/roles'
import { useNotificationStore } from '../../stores/notificationStore'
import './AttachmentsCard.scss'

interface AttachmentsCardProps {
  referenceType: string
  referenceId: string
  title?: string
  /** Mit Vorschlägen fragt die Karte vor dem Speichern nach einer Bezeichnung. */
  labels?: string[]
  accept?: string
  types?: string
}

/** Files stored with a business record: upload, download and removal. */
export function AttachmentsCard({ referenceType, referenceId, title = 'Anhänge', labels, accept = ATTACHMENT_ACCEPT, types = 'PDF, Bilder, Office-Dateien ohne Makros, Text und CSV' }: AttachmentsCardProps) {
  const queryClient = useQueryClient()
  const { write, manage } = usePermissions()
  const notify = useNotificationStore(state => state.addNotification)
  const input = useRef<HTMLInputElement>(null)
  const [chosen, setChosen] = useState<File | null>(null)
  const [label, setLabel] = useState('')
  const queryKey = ['attachments', referenceType, referenceId]

  const { data: attachments, isLoading, error, refetch } = useQuery({ queryKey, queryFn: () => attachmentApi.list(referenceType, referenceId) })
  const refresh = () => queryClient.invalidateQueries({ queryKey })

  const upload = useMutation({
    mutationFn: (file: File) => attachmentApi.upload(referenceType, referenceId, file, label),
    onSuccess: saved => { notify(`„${saved.file_name}“ wurde gespeichert.`, 'success'); setChosen(null); setLabel(''); return refresh() },
    onSettled: () => { if (input.current) input.current.value = '' },
  })
  const remove = useMutation({
    mutationFn: (attachment: Attachment) => attachmentApi.remove(attachment.id),
    onSuccess: () => { notify('Der Anhang wurde gelöscht.', 'success'); return refresh() },
    onError: failure => notify(apiErrorMessage(failure, 'Der Anhang konnte nicht gelöscht werden.'), 'error'),
  })
  const download = useMutation({
    mutationFn: (attachment: Attachment) => attachmentApi.download(attachment),
    onError: () => notify('Die Datei konnte nicht heruntergeladen werden.', 'error'),
  })

  return (
    <section className="attachments-card" aria-label={title}>
      <header className="attachments-card__header">
        <h3><Paperclip size={18} aria-hidden /> {title}{attachments ? ` (${attachments.length})` : ''}</h3>
        {write && (
          <label className={`btn btn--secondary btn--sm${upload.isPending ? ' attachments-card__busy' : ''}`}>
            <Upload size={14} aria-hidden /> {upload.isPending ? 'Wird hochgeladen …' : 'Datei hochladen'}
            <input
              ref={input}
              type="file"
              accept={accept}
              disabled={upload.isPending}
              onChange={event => { const file = event.target.files?.[0]; if (file && labels) { upload.reset(); setChosen(file); event.target.value = '' } else if (file) upload.mutate(file) }}
            />
          </label>
        )}
      </header>
      {chosen && (
        <form className="attachments-card__label" onSubmit={event => { event.preventDefault(); upload.mutate(chosen) }}>
          <p>Ausgewählt: <strong>{chosen.name}</strong> ({formatFileSize(chosen.size)})</p>
          <Input id={`label-${referenceId}`} label="Bezeichnung" value={label} maxLength={120} autoFocus placeholder={`z. B. ${labels?.[0]}`} list={`labels-${referenceId}`} onChange={event => setLabel(event.target.value)} />
          <datalist id={`labels-${referenceId}`}>{labels?.map(value => <option key={value} value={value} />)}</datalist>
          <button type="submit" className="btn btn--primary btn--sm" disabled={upload.isPending}>{upload.isPending ? 'Wird gespeichert …' : 'Speichern'}</button>
          <button type="button" className="btn btn--secondary btn--sm" disabled={upload.isPending} onClick={() => { setChosen(null); upload.reset() }}>Abbrechen</button>
        </form>
      )}
      {upload.isError && <p className="attachments-card__error" role="alert">{apiErrorMessage(upload.error, 'Die Datei konnte nicht gespeichert werden.')}</p>}
      {isLoading ? <p>Anhänge werden geladen …</p>
        : error ? <p className="attachments-card__error" role="alert">Anhänge konnten nicht geladen werden. <button className="btn btn--secondary btn--sm" onClick={() => void refetch()}>Erneut versuchen</button></p>
        : !attachments?.length ? <p className="attachments-card__hint">Noch keine Dateien. Möglich sind {types} bis 10 MB.</p>
        : (
          <ul className="attachments-card__list">
            {attachments.map(attachment => (
              <li key={attachment.id}>
                <div>
                  <strong>{attachment.label || attachment.file_name}</strong>
                  {attachment.label && <span>{attachment.file_name}</span>}
                  <span>{formatFileSize(attachment.file_size)} · {new Date(attachment.created_at).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' })}</span>
                  {!attachment.has_content && <span>Alter Eintrag ohne gespeicherte Datei</span>}
                </div>
                {attachment.has_content && (
                  <button className="btn btn--secondary btn--sm" aria-label={`${attachment.file_name} herunterladen`} disabled={download.isPending} onClick={() => download.mutate(attachment)}><Download size={14} aria-hidden /></button>
                )}
                {manage && (
                  <button className="btn btn--secondary btn--sm" aria-label={`${attachment.file_name} löschen`} disabled={remove.isPending} onClick={() => { if (window.confirm(`„${attachment.file_name}“ endgültig löschen?`)) remove.mutate(attachment) }}><Trash2 size={14} aria-hidden /></button>
                )}
              </li>
            ))}
          </ul>
        )}
    </section>
  )
}
