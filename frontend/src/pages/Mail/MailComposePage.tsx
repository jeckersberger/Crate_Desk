import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Navigate, useLocation, useNavigate } from 'react-router-dom'
import ErrorState from '../../components/ErrorState/ErrorState'
import { SkeletonCard } from '../../components/Skeleton/SkeletonLoader'
import { mailApi, mailError, mailSignature } from '../../services/mail'
import { object } from '../../services/equipmentWire'
import { ComposeForm } from './ComposeForm'
import { MailNav } from './MailNav'
import { startCompose, type ComposeSource, type ComposeStart } from './composeStart'

const TITLES: Record<ComposeSource, string> = { new: 'Neue E-Mail', draft: 'Entwurf bearbeiten', reply: 'Antworten', forward: 'Weiterleiten', copy: 'Neue E-Mail' }

function readSource(search: string): { source: ComposeSource; id: string | null } {
  const params = new URLSearchParams(search)
  for (const source of ['draft', 'reply', 'forward', 'copy'] as const) {
    const id = params.get(source)
    if (id) return { source, id }
  }
  return { source: 'new', id: null }
}

function ComposeLoader({ formKey }: { formKey: string }) {
  const navigate = useNavigate()
  const location = useLocation()
  // Beim Öffnen festgehalten: Nach dem Speichern ändert sich die Adresse, das Formular bleibt.
  const [{ source, id }] = useState(() => readSource(location.search))
  const mailboxes = useQuery({ queryKey: ['mail', 'mailboxes'], queryFn: mailApi.mailboxes })
  const original = useQuery({ queryKey: ['mail', 'compose', formKey, id], queryFn: () => mailApi.message(id ?? ''), enabled: !!id, staleTime: Infinity, gcTime: 0 })
  const signed = source !== 'draft' && source !== 'copy'
  const signature = useQuery({ queryKey: ['mail', 'signature'], queryFn: mailSignature, enabled: signed, retry: false })

  // Einmal vorbereitet: Spätere Aktualisierungen im Hintergrund dürfen das begonnene Formular nicht ersetzen.
  const [start, setStart] = useState<ComposeStart | null>(null)
  if (!start && mailboxes.data && (!id || original.data) && (!signed || !signature.isPending)) {
    const prepared = startCompose(source, original.data ?? null, signature.data ?? '')
    const known = mailboxes.data.some(mailbox => mailbox.id === prepared.fields.mailboxId)
    if (!known) prepared.fields.mailboxId = source === 'draft' ? '' : mailboxes.data[0]?.id ?? ''
    setStart(prepared)
  }

  const error = mailboxes.error ?? original.error
  if (!start && error) return (
    <div className="module-ui">
      <MailNav view="compose" title={TITLES[source]} hint="" />
      <ErrorState title={original.error ? 'E-Mail konnte nicht geöffnet werden' : 'Postfächer konnten nicht geladen werden'} description={mailError(error)} onRetry={() => { void mailboxes.refetch(); if (id) void original.refetch() }} />
    </div>
  )
  if (!start || !mailboxes.data) return <div className="module-ui" aria-busy="true"><MailNav view="compose" title={TITLES[source]} hint="Wird geladen…" /><SkeletonCard count={2} /></div>
  if (start.locked) return <Navigate to={`/mail/sent?id=${start.id}`} replace />
  return <ComposeForm start={start} title={TITLES[source]} mailboxes={mailboxes.data} notice={signature.error ? 'Die Signatur konnte nicht geladen werden und fehlt in dieser E-Mail.' : ''}
    onSaved={savedId => navigate(`/mail/compose?draft=${savedId}`, { replace: true, state: { keep: formKey } })} />
}

function MailComposePage() {
  const location = useLocation()
  const state: unknown = location.state
  const key = object(state) && typeof state.keep === 'string' ? state.keep : location.key
  return <ComposeLoader key={key} formKey={key} />
}

export default MailComposePage
