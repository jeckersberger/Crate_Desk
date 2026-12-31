import { useEffect, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { Modal } from '../../components/Modal/Modal'
import { ProjectSelect, type ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { SkeletonCard } from '../../components/Skeleton/SkeletonLoader'
import { saveBlobResponse } from '../../services/download'
import { formatFileSize, isOwnMail, mailApi, mailError } from '../../services/mail'
import { formatDateTime } from '../../services/moduleWire'
import type { MailAttachment, MailMessage } from '../../types/mail'
import { MailBody } from './MailBody'
import { MailStatusBadge, mailDate } from './MailList'

interface MailDetailProps { id: string; onClose: () => void }

function ProjectDialog({ mail, busy, error, onSave, onClose }: { mail: MailMessage; busy: boolean; error: string; onSave: (projectId: string | null) => void; onClose: () => void }) {
  const [project, setProject] = useState<ProjectChoice | null>(mail.project_id ? { id: mail.project_id, name: mail.project_name || 'Zugeordnetes Projekt' } : null)
  return (
    <Modal isOpen onClose={busy ? () => undefined : onClose} title="Projekt zuordnen" size="sm" footer={(
      <>
        <button type="button" className="btn btn--secondary" disabled={busy} onClick={onClose}>Abbrechen</button>
        <button type="button" className="btn btn--primary" disabled={busy || (project?.id ?? null) === mail.project_id} onClick={() => onSave(project?.id ?? null)}>{busy ? 'Wird gespeichert…' : 'Speichern'}</button>
      </>
    )}>
      <ProjectSelect id="mail-project" label="Projekt" value={project} onChange={setProject} />
      {error && <p className="module-alert" role="alert">{error}</p>}
    </Modal>
  )
}

/** Lädt eine Nachricht vollständig; das Öffnen markiert sie in CrateDesk als gelesen. */
export function MailDetail({ id, onClose }: MailDetailProps) {
  const queryClient = useQueryClient()
  const { data: mail, error, isPending, refetch } = useQuery({ queryKey: ['mail', 'message', id], queryFn: () => mailApi.message(id) })
  const [assigning, setAssigning] = useState(false)
  const [downloadError, setDownloadError] = useState('')
  const opened = useRef(false)

  const change = useMutation({
    mutationFn: (request: () => Promise<MailMessage>) => request(),
    onSuccess: async saved => {
      queryClient.setQueryData(['mail', 'message', saved.id], saved)
      setAssigning(false)
      await Promise.all([
        queryClient.invalidateQueries({ queryKey: ['mail', 'list'] }),
        queryClient.invalidateQueries({ queryKey: ['mail', 'unread'] }),
        queryClient.invalidateQueries({ queryKey: ['badge-counts'] }),
      ])
    },
  })
  const { mutate } = change

  useEffect(() => {
    if (!mail || opened.current) return
    opened.current = true
    if (mail.direction === 'inbound' && !mail.is_read) mutate(() => mailApi.setRead(mail.id, true))
  }, [mail, mutate])

  if (isPending) return <section className="mail-detail" aria-busy="true" aria-label="E-Mail wird geladen"><SkeletonCard count={2} /></section>
  if (error && !mail) return (
    <section className="mail-detail" role="alert">
      <ErrorState compact title="E-Mail konnte nicht geladen werden" description={mailError(error)} onRetry={() => void refetch()} />
      <button type="button" className="btn btn--secondary" onClick={onClose}>Zur Liste</button>
    </section>
  )

  const inbound = mail.direction === 'inbound'
  const download = async (file: MailAttachment) => {
    setDownloadError('')
    try { saveBlobResponse(await mailApi.attachment(mail.id, file.id), file.filename) } catch (failure) { setDownloadError(`„${file.filename}“ konnte nicht geladen werden. ${mailError(failure)}`) }
  }

  return (
    <section className="mail-detail" aria-label="Ausgewählte E-Mail">
      <button type="button" className="btn btn--secondary btn--sm mail-detail__back" onClick={onClose}>Zur Liste</button>
      <h2>{mail.subject || '(Kein Betreff)'}</h2>
      <dl className="module-facts">
        <div><dt>Von</dt><dd>{mail.from_name ? `${mail.from_name} <${mail.from_address}>` : mail.from_address || 'Noch kein Postfach gewählt'}</dd></div>
        <div><dt>An</dt><dd>{mail.to.join(', ') || '–'}</dd></div>
        {mail.cc.length > 0 && <div><dt>Kopie</dt><dd>{mail.cc.join(', ')}</dd></div>}
        <div><dt>{inbound ? 'Empfangen' : 'Datum'}</dt><dd>{formatDateTime(mailDate(mail))}</dd></div>
        {mail.mailbox_label && <div><dt>Postfach</dt><dd>{mail.mailbox_label}</dd></div>}
        <div><dt>Projekt</dt><dd>{mail.project_id ? <Link to={`/projects/${mail.project_id}`}>{mail.project_name || 'Projekt öffnen'}</Link> : 'Nicht zugeordnet'}</dd></div>
        {!inbound && <div><dt>Zustellstatus</dt><dd><MailStatusBadge mail={mail} /> {mail.status_text}</dd></div>}
      </dl>
      {mail.status === 'accepted' && <p className="module-hint">Der Mailserver hat die E-Mail angenommen. Ob sie beim Empfänger ankam oder gelesen wurde, ist CrateDesk nicht bekannt.</p>}

      <div className="module-actions mail-detail__actions">
        {inbound && <Link className="btn btn--primary btn--sm" to={`/mail/compose?reply=${mail.id}`}>Antworten</Link>}
        {mail.status === 'failed' && isOwnMail(mail) && <Link className="btn btn--primary btn--sm" to={`/mail/compose?draft=${mail.id}`}>Bearbeiten und erneut senden</Link>}
        <Link className="btn btn--secondary btn--sm" to={`/mail/compose?forward=${mail.id}`}>Weiterleiten</Link>
        {(mail.status === 'unknown' || mail.status === 'accepted' || mail.status === 'failed' && !isOwnMail(mail)) && <Link className="btn btn--secondary btn--sm" to={`/mail/compose?copy=${mail.id}`}>Als neue E-Mail verwenden</Link>}
        <button type="button" className="btn btn--secondary btn--sm" disabled={change.isPending} onClick={() => { change.reset(); setAssigning(true) }}>{mail.project_id ? 'Projekt ändern' : 'Projekt zuordnen'}</button>
        {inbound && <button type="button" className="btn btn--secondary btn--sm" disabled={change.isPending} onClick={() => mutate(() => mailApi.setRead(mail.id, !mail.is_read))}>{mail.is_read ? 'Als ungelesen markieren' : 'Als gelesen markieren'}</button>}
        {inbound && <button type="button" className="btn btn--secondary btn--sm" disabled={change.isPending} onClick={() => mutate(() => mailApi.setArchived(mail.id, !mail.is_archived))}>{mail.is_archived ? 'In den Posteingang' : 'Archivieren'}</button>}
      </div>
      {change.error && !assigning && <p className="module-alert" role="alert">Änderung nicht gespeichert: {mailError(change.error)}</p>}

      {mail.attachments.length > 0 && (
        <div>
          <h3>Anhänge</h3>
          <ul className="mail-files" aria-label="Anhänge">
            {mail.attachments.map(file => (
              <li key={file.id}><span>{file.filename} ({formatFileSize(file.size_bytes)})</span>
                <button type="button" className="btn btn--secondary btn--sm" aria-label={`${file.filename} herunterladen`} onClick={() => void download(file)}>Herunterladen</button></li>
            ))}
          </ul>
          {downloadError && <p className="module-alert" role="alert">{downloadError}</p>}
        </div>
      )}
      <MailBody mail={mail} />
      {assigning && <ProjectDialog mail={mail} busy={change.isPending} error={change.error ? mailError(change.error) : ''} onClose={() => setAssigning(false)} onSave={projectId => mutate(() => mailApi.setProject(mail.id, projectId))} />}
    </section>
  )
}
