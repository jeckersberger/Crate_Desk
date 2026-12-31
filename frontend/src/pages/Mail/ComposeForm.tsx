import { useEffect, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { ProjectSelect } from '../../components/ProjectSelect/ProjectSelect'
import { mailApi, mailError } from '../../services/mail'
import { isConflict } from '../../services/moduleWire'
import { useNotificationStore } from '../../stores/notificationStore'
import type { Mailbox, MailMessage } from '../../types/mail'
import { AttachmentField } from './AttachmentField'
import { MailNav } from './MailNav'
import { RecipientField } from './RecipientField'
import { invalidRecipients, parseRecipients, toMail, type ComposeFields, type ComposeStart } from './composeStart'

interface ComposeFormProps {
  start: ComposeStart
  title: string
  mailboxes: Mailbox[]
  notice: string
  /** Meldet einen gespeicherten Entwurf, damit ein Neuladen genau diesen wieder öffnet. */
  onSaved: (id: string) => void
}

function sendProblem(fields: ComposeFields): string {
  const to = parseRecipients(fields.to)
  const invalid = invalidRecipients([...to, ...parseRecipients(fields.cc)])
  if (!fields.mailboxId) return 'Bitte ein Postfach für den Versand wählen.'
  if (to.length === 0) return 'Bitte mindestens einen Empfänger angeben.'
  if (invalid.length > 0) return `Diese Adresse ist ungültig: ${invalid.join(', ')}`
  if (!fields.subject.trim()) return 'Bitte einen Betreff angeben.'
  return fields.text.trim() ? '' : 'Bitte einen Text eingeben.'
}

export function ComposeForm({ start, title, mailboxes, notice, onSaved }: ComposeFormProps) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const notify = useNotificationStore(store => store.addNotification)
  const [fields, setFields] = useState(start.fields)
  // Nach jedem Speichern gilt der neue Stand des Servers.
  const [stored, setStored] = useState({ id: start.id, revision: start.revision, replyTo: start.replyTo })
  const [dirty, setDirty] = useState(false)
  const [problem, setProblem] = useState('')
  const [leaving, setLeaving] = useState(false)
  const [discarding, setDiscarding] = useState(false)

  useEffect(() => {
    if (!dirty) return
    const warn = (event: BeforeUnloadEvent) => event.preventDefault()
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  const edit = (change: Partial<ComposeFields>) => { setFields(current => ({ ...current, ...change })); setDirty(true); setProblem('') }
  const adopt = (saved: MailMessage) => {
    setStored(current => ({ ...current, revision: saved.revision }))
    setFields(current => ({ ...current, kept: saved.attachments, files: [] }))
    return Promise.all(['list', 'drafts', 'message'].map(part => queryClient.invalidateQueries({ queryKey: ['mail', part] })))
  }

  const save = useMutation({
    mutationFn: () => mailApi.saveDraft(toMail(stored, fields), fields.files),
    onSuccess: async saved => { setDirty(false); onSaved(saved.id); notify('Entwurf gespeichert.', 'success'); await adopt(saved) },
  })
  const send = useMutation({
    mutationFn: () => mailApi.send(toMail(stored, fields), fields.files),
    onSuccess: async result => {
      await adopt(result)
      if (result.status === 'failed' || result.status === 'draft') { setProblem(`Nicht gesendet: ${result.status_text}`); setDirty(false); onSaved(result.id); return }
      setDirty(false)
      if (result.status === 'accepted') notify('E-Mail an den Mailserver übergeben.', 'success')
      else notify(result.status_text || 'Der Versand ist noch nicht bestätigt.', 'warning', { duration: 15000 })
      navigate(`/mail/sent?id=${result.id}`, { replace: true })
    },
  })
  const discard = useMutation({
    mutationFn: () => mailApi.deleteDraft(stored.id),
    onSuccess: async () => { setDirty(false); await queryClient.invalidateQueries({ queryKey: ['mail', 'drafts'] }); notify('Entwurf gelöscht.', 'success'); navigate('/mail/sent?view=drafts', { replace: true }) },
  })

  const busy = save.isPending || send.isPending || discard.isPending
  const error = send.error ?? save.error
  const submit = () => {
    const found = sendProblem(fields)
    setProblem(found)
    if (found) return
    save.reset()
    send.mutate()
  }

  return (
    <div className="module-ui">
      <MailNav view="compose" title={title} hint="Nur-Text-E-Mail über eines deiner Postfächer senden." mayLeave={() => { if (dirty) setLeaving(true); return !dirty }} />
      {notice && <p className="module-hint" role="status">{notice}</p>}
      {mailboxes.length === 0 && <p className="module-alert" role="alert">Zum Senden fehlt ein Postfach. <Link to="/settings/email-accounts">Postfach einrichten</Link></p>}
      <form className="module-card" noValidate onSubmit={event => { event.preventDefault(); submit() }}>
        <Select id="mail-from" label="Von" placeholder="Postfach wählen" value={fields.mailboxId} disabled={busy} options={mailboxes.map(mailbox => ({ value: mailbox.id, label: `${mailbox.label} (${mailbox.email})` }))} onChange={event => edit({ mailboxId: event.target.value })} />
        <RecipientField id="mail-to" label="An" value={fields.to} disabled={busy} onChange={to => edit({ to })} />
        <RecipientField id="mail-cc" label="Kopie (CC)" value={fields.cc} disabled={busy} onChange={cc => edit({ cc })} />
        <Input id="mail-subject" label="Betreff" value={fields.subject} disabled={busy} maxLength={400} onChange={event => edit({ subject: event.target.value })} />
        <TextArea id="mail-text" label="Nachricht" rows={14} value={fields.text} disabled={busy} onChange={event => edit({ text: event.target.value })} />
        <details open={!!fields.project}>
          <summary>Projekt zuordnen{fields.project && `: ${fields.project.name}`}</summary>
          <ProjectSelect id="mail-compose-project" label="Projekt" value={fields.project} onChange={project => edit({ project })} />
        </details>
        <AttachmentField kept={fields.kept} files={fields.files} disabled={busy} onChange={(kept, files) => edit({ kept, files })} />

        {problem && <p className="module-alert" role="alert">{problem}</p>}
        {!problem && error && (
          <p className="module-alert" role="alert">
            {mailError(error)}
            {isConflict(error) && <> <button type="button" className="btn btn--secondary btn--sm" onClick={() => navigate(`/mail/compose?draft=${stored.id}`, { replace: true })}>Gespeicherten Stand öffnen</button></>}
            {send.error && !isConflict(error) && ' Du kannst es gefahrlos erneut versuchen: Dieselbe E-Mail wird nicht doppelt gesendet.'}
          </p>
        )}
        <div className="module-actions">
          {stored.revision !== null && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => { discard.reset(); setDiscarding(true) }}>Entwurf löschen</button>}
          <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => { if (dirty) setLeaving(true); else navigate('/mail/inbox') }}>Abbrechen</button>
          <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => { setProblem(''); send.reset(); save.mutate() }}>{save.isPending ? 'Wird gespeichert…' : 'Als Entwurf speichern'}</button>
          <button type="submit" className="btn btn--primary" disabled={busy || mailboxes.length === 0}>{send.isPending ? 'Wird gesendet…' : 'Senden'}</button>
        </div>
      </form>
      <ConfirmationDialog isOpen={leaving} title="Änderungen verwerfen?" confirmLabel="Verwerfen" danger onClose={() => setLeaving(false)} onConfirm={() => navigate('/mail/inbox')}>
        <p>Diese E-Mail wurde noch nicht gespeichert. Beim Verlassen gehen die Eingaben verloren.</p>
      </ConfirmationDialog>
      <ConfirmationDialog isOpen={discarding} title="Entwurf löschen?" confirmLabel="Löschen" danger busy={discard.isPending} onClose={() => setDiscarding(false)} onConfirm={() => discard.mutate()}>
        <p>Der gespeicherte Entwurf und seine Anhänge werden endgültig gelöscht.</p>
        {discard.error && <p className="module-alert" role="alert">Nicht gelöscht: {mailError(discard.error)}</p>}
      </ConfirmationDialog>
    </div>
  )
}
