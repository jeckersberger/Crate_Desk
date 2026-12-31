import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import EmptyState from '../../../components/EmptyState/EmptyState'
import ErrorState from '../../../components/ErrorState/ErrorState'
import { ConfirmationDialog } from '../../../components/Modal/Modal'
import { SkeletonCard } from '../../../components/Skeleton/SkeletonLoader'
import { mailApi, mailError, managesSharedMailboxes } from '../../../services/mail'
import { formatDateTime } from '../../../services/moduleWire'
import { useNotificationStore } from '../../../stores/notificationStore'
import { MAILBOX_TYPE_LABELS, MAIL_TLS_LABELS, type ConnectionResult, type Mailbox, type MailboxInput } from '../../../types/mail'
import { MailboxDialog } from './MailboxDialog'
import '../Settings.scss'
import '../../../styles/modulePage.scss'

const small = { margin: 0, fontSize: 'var(--font-size-sm)', color: 'var(--color-text-secondary)' } as const

function TestResult({ label, result }: { label: string; result: ConnectionResult }) {
  return <p style={{ ...small, color: result.ok ? 'var(--color-success)' : 'var(--color-danger)' }}>{label}: {result.message}</p>
}

function MailboxCard({ mailbox, savedRun, onEdit, onRemove }: { mailbox: Mailbox; savedRun: number; onEdit: () => void; onRemove: () => void }) {
  const queryClient = useQueryClient()
  const { connection } = mailbox
  // Nach dem Speichern läuft der Test von selbst; sonst nur auf Knopfdruck.
  const test = useQuery({ queryKey: ['mailbox-test', mailbox.id, savedRun], queryFn: () => mailApi.testMailbox(mailbox.id), enabled: savedRun > 0, retry: false, staleTime: Infinity, gcTime: 0 })
  const sync = useMutation({ mutationFn: () => mailApi.syncMailbox(mailbox.id), onSettled: () => queryClient.invalidateQueries({ queryKey: ['mail'] }) })
  return (
    <section className="module-card" aria-label={`Postfach ${mailbox.label}`}>
      <div>
        <h2>{mailbox.label}</h2>
        <p style={small}>{mailbox.email} · {MAILBOX_TYPE_LABELS[mailbox.type]}</p>
      </div>
      {connection && <p style={small}>IMAP {connection.imap_host}:{connection.imap_port} ({MAIL_TLS_LABELS[connection.imap_tls_mode]}) · SMTP {connection.smtp_host}:{connection.smtp_port} ({MAIL_TLS_LABELS[connection.smtp_tls_mode]})</p>}
      <p style={small}>{mailbox.last_sync_at ? `Zuletzt abgerufen: ${formatDateTime(mailbox.last_sync_at)}` : 'Noch nicht abgerufen'}</p>
      {mailbox.sync_error && <p className="module-alert" role="alert">Abruf fehlgeschlagen: {mailbox.sync_error_text}</p>}
      {test.isFetching && <p style={small} role="status">Verbindung wird getestet…</p>}
      {!test.isFetching && test.data && <div role="status"><TestResult label="Empfang (IMAP)" result={test.data.imap} /><TestResult label="Versand (SMTP)" result={test.data.smtp} /></div>}
      {!test.isFetching && test.error && <p className="module-alert" role="alert">Test nicht möglich: {mailError(test.error)}</p>}
      {sync.isSuccess && <p style={small} role="status">{sync.data === 0 ? 'Keine neuen E-Mails.' : `${sync.data} neue E-Mails abgerufen.`}</p>}
      {sync.error && <p className="module-alert" role="alert">{mailError(sync.error)}</p>}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary btn--sm" disabled={sync.isPending} onClick={() => sync.mutate()}>{sync.isPending ? 'Wird abgerufen…' : 'Jetzt abrufen'}</button>
        {mailbox.can_manage && (
          <>
            <button type="button" className="btn btn--secondary btn--sm" disabled={test.isFetching} onClick={() => void test.refetch()}>Verbindung testen</button>
            <button type="button" className="btn btn--secondary btn--sm" onClick={onEdit}>Bearbeiten</button>
            <button type="button" className="btn btn--danger btn--sm" onClick={onRemove}>Löschen</button>
          </>
        )}
      </div>
    </section>
  )
}

function EmailAccountsPage() {
  const queryClient = useQueryClient()
  const notify = useNotificationStore(store => store.addNotification)
  const [dialog, setDialog] = useState<{ mailbox: Mailbox | null } | null>(null)
  const [doomed, setDoomed] = useState<Mailbox | null>(null)
  const [saved, setSaved] = useState({ id: '', run: 0 })
  const shared = managesSharedMailboxes()
  const { data, error, isPending, refetch } = useQuery({ queryKey: ['mail', 'mailboxes'], queryFn: mailApi.mailboxes, refetchOnMount: 'always' })

  const save = useMutation({
    mutationFn: (input: MailboxInput) => dialog?.mailbox ? mailApi.updateMailbox(dialog.mailbox.id, input) : mailApi.createMailbox(input),
    onSuccess: async mailbox => {
      setDialog(null)
      setSaved(current => ({ id: mailbox.id, run: current.run + 1 }))
      notify('Postfach gespeichert. Die Verbindung wird jetzt getestet.', 'success')
      await queryClient.invalidateQueries({ queryKey: ['mail'] })
    },
  })
  const remove = useMutation({
    mutationFn: (id: string) => mailApi.removeMailbox(id),
    onSuccess: async () => { setDoomed(null); notify('Postfach gelöscht.', 'success'); await Promise.all([queryClient.invalidateQueries({ queryKey: ['mail'] }), queryClient.invalidateQueries({ queryKey: ['badge-counts'] })]) },
  })
  const open = (mailbox: Mailbox | null) => { save.reset(); setDialog({ mailbox }) }

  return (
    <div className="sp-page module-ui">
      <header className="module-head">
        <div>
          <h1>E-Mail-Konten</h1>
          <p className="module-hint">Postfächer für Empfang (IMAP) und Versand (SMTP). CrateDesk liest nur mit und ändert nichts im Postfach.</p>
        </div>
        <button type="button" className="btn btn--primary" onClick={() => open(null)}>Postfach hinzufügen</button>
      </header>
      {!shared && <p className="module-hint">Gemeinsame Postfächer richten Administratoren und Manager ein. Du kannst eigene, persönliche Postfächer anlegen.</p>}
      {isPending && <SkeletonCard count={2} />}
      {error && !data && <ErrorState title="Postfächer konnten nicht geladen werden" description={mailError(error)} onRetry={() => void refetch()} />}
      {data?.length === 0 && <EmptyState title="Noch kein Postfach eingerichtet" description="Mit einem Postfach kannst du E-Mails in CrateDesk empfangen, Projekten zuordnen und senden." />}
      {data?.map(mailbox => <MailboxCard key={mailbox.id} mailbox={mailbox} savedRun={saved.id === mailbox.id ? saved.run : 0} onEdit={() => open(mailbox)} onRemove={() => { remove.reset(); setDoomed(mailbox) }} />)}

      {dialog && <MailboxDialog mailbox={dialog.mailbox} shared={shared} busy={save.isPending} error={save.error ? mailError(save.error) : ''} onSave={input => save.mutate(input)} onClose={() => setDialog(null)} />}
      <ConfirmationDialog isOpen={!!doomed} title="Postfach löschen?" confirmLabel="Löschen" danger busy={remove.isPending} onClose={() => setDoomed(null)} onConfirm={() => { if (doomed) remove.mutate(doomed.id) }}>
        <p>{doomed?.type === 'personal'
          ? `„${doomed.label}“ und alle daraus in CrateDesk gespeicherten E-Mails werden gelöscht.`
          : `„${doomed?.label}“ wird nicht mehr abgerufen und das Passwort gelöscht. Bereits gespeicherte E-Mails bleiben in CrateDesk erhalten.`}</p>
        <p>Beim E-Mail-Anbieter bleibt alles unverändert.</p>
        {remove.error && <p className="module-alert" role="alert">Nicht gelöscht: {mailError(remove.error)}</p>}
      </ConfirmationDialog>
    </div>
  )
}

export default EmailAccountsPage
