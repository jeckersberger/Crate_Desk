import { useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import ErrorState from '../../components/ErrorState/ErrorState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { mailApi, mailError } from '../../services/mail'
import { useNotificationStore } from '../../stores/notificationStore'
import { MAILBOX_TYPE_LABELS, type Mailbox, type MailboxType, type MailListFilter } from '../../types/mail'
import { MailDetail } from './MailDetail'
import { MAILS_PER_PAGE, MailList } from './MailList'
import { MailNav } from './MailNav'
import { useDebounced } from '../../hooks/useDebounced'

type State = 'all' | 'unread' | 'archived'
const TYPES = Object.keys(MAILBOX_TYPE_LABELS) as MailboxType[]

/** Ruft alle Postfächer nacheinander ab, damit ein Fehler die übrigen nicht aufhält. */
async function fetchAll(mailboxes: Mailbox[]) {
  let received = 0
  const failures: string[] = []
  for (const mailbox of mailboxes) {
    try { received += await mailApi.syncMailbox(mailbox.id) } catch (error) { failures.push(`${mailbox.label}: ${mailError(error)}`) }
  }
  return { received, failures }
}

function MailInboxPage() {
  const queryClient = useQueryClient()
  const notify = useNotificationStore(store => store.addNotification)
  const [params, setParams] = useSearchParams()
  const selectedId = params.get('id')
  const [type, setType] = useState<MailboxType | null>(null)
  const [mailboxId, setMailboxId] = useState('')
  const [state, setState] = useState<State>('all')
  const [term, setTerm] = useState('')
  const [page, setPage] = useState(1)
  const search = useDebounced(term.trim())
  const project = params.get('project')

  const mailboxes = useQuery({ queryKey: ['mail', 'mailboxes'], queryFn: mailApi.mailboxes, refetchInterval: 60_000 })
  const unread = useQuery({ queryKey: ['mail', 'unread'], queryFn: mailApi.unreadCounts, refetchInterval: 60_000 })
  const filter: MailListFilter = {
    direction: 'inbound', archived: state === 'archived', ...(state === 'unread' && { is_read: false }),
    ...(type && { mailbox_type: type }), ...(mailboxId && { mailbox_id: mailboxId }), ...(project && { project_id: project }), ...(search && { q: search }),
  }
  const mails = useQuery({ queryKey: ['mail', 'list', filter, page], queryFn: () => mailApi.list(filter, page, MAILS_PER_PAGE), refetchInterval: 60_000, placeholderData: keepPreviousData })

  const choices = (mailboxes.data ?? []).filter(mailbox => !type || mailbox.type === type)
  const affected = choices.filter(mailbox => !mailboxId || mailbox.id === mailboxId)
  const sync = useMutation({
    mutationFn: () => fetchAll(affected),
    onSuccess: async ({ received, failures }) => {
      if (failures.length < affected.length) notify(received === 0 ? 'Keine neuen E-Mails.' : received === 1 ? 'Eine neue E-Mail abgerufen.' : `${received} neue E-Mails abgerufen.`, 'success')
      await Promise.all([queryClient.invalidateQueries({ queryKey: ['mail'] }), queryClient.invalidateQueries({ queryKey: ['badge-counts'] })])
    },
  })

  const select = (id: string | null) => setParams(current => { const next = new URLSearchParams(current); if (id) next.set('id', id); else next.delete('id'); return next })
  const narrow = (apply: () => void) => { apply(); setPage(1); select(null) }
  const setProject = (id: string | null) => { setPage(1); setParams(id ? { project: id } : {}) }

  const broken = (mailboxes.data ?? []).filter(mailbox => mailbox.sync_error)
  const filtered = !!(search || project || mailboxId || type || state !== 'all')
  const selected = mails.data?.items.find(mail => mail.id === selectedId)
  const projectName = mails.data?.items.find(mail => mail.project_id === project)?.project_name

  return (
    <div className="module-ui">
      <MailNav view="inbox" title="Posteingang" hint="Eingehende E-Mails deiner Postfächer lesen und Projekten zuordnen." unread={unread.data?.total}
        actions={!!mailboxes.data?.length && <button type="button" className="btn btn--secondary" disabled={sync.isPending} onClick={() => sync.mutate()}>{sync.isPending ? 'Wird abgerufen…' : 'Abrufen'}</button>} />

      {mailboxes.error && !mailboxes.data && <ErrorState compact title="Postfächer konnten nicht geladen werden" description={mailError(mailboxes.error)} onRetry={() => void mailboxes.refetch()} />}
      {broken.map(mailbox => (
        <p key={mailbox.id} className="module-alert" role="alert">Das Postfach „{mailbox.label}“ kann gerade nicht abgerufen werden: {mailbox.sync_error_text} {mailbox.can_manage && <Link to="/settings/email-accounts">Einstellungen prüfen</Link>}</p>
      ))}
      {sync.data?.failures.map(failure => <p key={failure} className="module-alert" role="alert">Abruf fehlgeschlagen – {failure}</p>)}

      {mailboxes.data?.length === 0 && (mails.data?.total ?? 0) === 0 && !filtered ? (
        <EmptyState title="Noch kein Postfach eingerichtet" description="Lege ein Postfach mit IMAP- und SMTP-Zugang an, um E-Mails hier zu empfangen und zu senden." action={{ label: 'Postfach einrichten', href: '/settings/email-accounts' }} />
      ) : (
        <>
          <div className="mail-types" role="group" aria-label="Postfachart">
            {[null, ...TYPES].map(key => {
              const count = key ? unread.data?.[key] : unread.data?.total
              return (
                <button key={key ?? 'all'} type="button" aria-pressed={type === key} className={`mail-type ${type === key ? 'mail-type--active' : ''}`} onClick={() => narrow(() => { setType(key); setMailboxId('') })}>
                  {key ? MAILBOX_TYPE_LABELS[key] : 'Alle'}{!!count && <span className="mail-count">{count}</span>}
                </button>
              )
            })}
          </div>
          <div className="module-filters">
            <Input id="mail-search" type="search" label="Suche" placeholder="Absender, Betreff oder Text" value={term} maxLength={200} onChange={event => { setTerm(event.target.value); setPage(1) }} />
            <Select id="mail-mailbox" label="Postfach" placeholder="Alle Postfächer" value={mailboxId} options={choices.map(mailbox => ({ value: mailbox.id, label: mailbox.label }))} onChange={event => { const { value } = event.target; narrow(() => setMailboxId(value)) }} />
            <Select id="mail-state" label="Anzeigen" value={state} options={[{ value: 'all', label: 'Posteingang' }, { value: 'unread', label: 'Nur ungelesene' }, { value: 'archived', label: 'Archiv' }]} onChange={event => { const value = event.target.value as State; narrow(() => setState(value)) }} />
          </div>
          {project
            ? <p className="mail-chip">Nur Projekt: {projectName || 'ausgewähltes Projekt'} <button type="button" className="btn btn--secondary btn--sm" onClick={() => setProject(null)}>Filter entfernen</button></p>
            : selected?.project_id && <p className="mail-chip"><button type="button" className="btn btn--secondary btn--sm" onClick={() => setProject(selected.project_id)}>Alle E-Mails zu „{selected.project_name || 'diesem Projekt'}“ zeigen</button></p>}
          <div className={`mail-layout ${selectedId ? 'mail-layout--open' : ''}`}>
            <MailList query={mails} page={page} onPage={setPage} selectedId={selectedId} onSelect={mail => select(mail.id)}
              empty={<EmptyState compact title={filtered ? 'Keine passenden E-Mails' : 'Keine E-Mails im Posteingang'} description={filtered ? 'Filter oder Suche anpassen.' : 'Neue E-Mails werden regelmäßig automatisch abgerufen.'} />} />
            {selectedId ? <MailDetail key={selectedId} id={selectedId} onClose={() => select(null)} /> : <p className="mail-detail mail-detail--none">Wähle eine E-Mail aus der Liste.</p>}
          </div>
        </>
      )}
    </div>
  )
}

export default MailInboxPage
