import { useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { mailApi, mailError } from '../../services/mail'
import { formatDateTime } from '../../services/moduleWire'
import type { MailListFilter, MailMessage } from '../../types/mail'
import { MailDetail } from './MailDetail'
import { MAILS_PER_PAGE, MailList } from './MailList'
import { MailNav } from './MailNav'
import { useDebounced } from '../../hooks/useDebounced'

function SentMails() {
  const [params, setParams] = useSearchParams()
  const selectedId = params.get('id')
  const [term, setTerm] = useState('')
  const [page, setPage] = useState(1)
  const search = useDebounced(term.trim())
  const filter: MailListFilter = { direction: 'outbound', ...(search && { q: search }) }
  const mails = useQuery({ queryKey: ['mail', 'list', filter, page], queryFn: () => mailApi.list(filter, page, MAILS_PER_PAGE), refetchOnMount: 'always', placeholderData: keepPreviousData })
  return (
    <>
      <div className="module-filters">
        <Input id="mail-search" type="search" label="Suche" placeholder="Empfänger, Betreff oder Text" value={term} maxLength={200} onChange={event => { setTerm(event.target.value); setPage(1) }} />
      </div>
      <div className={`mail-layout ${selectedId ? 'mail-layout--open' : ''}`}>
        <MailList query={mails} page={page} onPage={setPage} selectedId={selectedId} onSelect={mail => setParams({ id: mail.id })}
          empty={<EmptyState compact title={search ? 'Keine passenden E-Mails' : 'Noch keine E-Mails gesendet'} />} />
        {selectedId ? <MailDetail key={selectedId} id={selectedId} onClose={() => setParams({})} /> : <p className="mail-detail mail-detail--none">Wähle eine E-Mail aus der Liste.</p>}
      </div>
    </>
  )
}

function Drafts() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)
  const [doomed, setDoomed] = useState<MailMessage | null>(null)
  const drafts = useQuery({ queryKey: ['mail', 'drafts', page], queryFn: () => mailApi.drafts(page, MAILS_PER_PAGE), refetchOnMount: 'always', placeholderData: keepPreviousData })
  const remove = useMutation({
    mutationFn: (id: string) => mailApi.deleteDraft(id),
    onSuccess: async () => { setDoomed(null); await queryClient.invalidateQueries({ queryKey: ['mail', 'drafts'] }) },
  })
  return (
    <>
      <MailList query={drafts} page={page} onPage={setPage} selectedId={null} onSelect={mail => navigate(`/mail/compose?draft=${mail.id}`)}
        onDelete={mail => { remove.reset(); setDoomed(mail) }} empty={<EmptyState compact title="Keine Entwürfe" description="Beim Verfassen lässt sich jede E-Mail als Entwurf speichern." />} />
      <ConfirmationDialog isOpen={!!doomed} title="Entwurf löschen?" confirmLabel="Löschen" danger busy={remove.isPending} onClose={() => setDoomed(null)} onConfirm={() => { if (doomed) remove.mutate(doomed.id) }}>
        {doomed && <p>Der Entwurf „{doomed.subject || '(Kein Betreff)'}“ vom {formatDateTime(doomed.updated_at)} wird endgültig gelöscht.</p>}
        {remove.error && <p className="module-alert" role="alert">Nicht gelöscht: {mailError(remove.error)}</p>}
      </ConfirmationDialog>
    </>
  )
}

function MailSentPage() {
  const [params] = useSearchParams()
  const drafts = params.get('view') === 'drafts'
  return (
    <div className="module-ui">
      <MailNav view={drafts ? 'drafts' : 'sent'} title={drafts ? 'Entwürfe' : 'Gesendet'}
        hint={drafts ? 'Deine gespeicherten, noch nicht gesendeten E-Mails. Nur du siehst sie.' : 'Aus CrateDesk gesendete E-Mails mit dem Status, den der Mailserver gemeldet hat.'} />
      {drafts ? <Drafts /> : <SentMails />}
    </div>
  )
}

export default MailSentPage
