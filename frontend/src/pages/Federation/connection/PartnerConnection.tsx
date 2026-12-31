import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ConfirmationDialog } from '../../../components/Modal/Modal'
import { StatusBadge } from '../../../components/StatusBadge/StatusBadge'
import { connectionKeys, federationConnections } from '../../../services/federationConnections'
import { formatDateTime, wireError } from '../../../services/moduleWire'
import type { Partner } from '../../../types/federation'
import { disconnectedByLabels, type Connection } from '../../../types/federationConnection'
import { toast } from '../../../utils/toasts'
import { CheckNumber } from './CheckNumber'

const badge = { connected: 'confirmed', unreachable: 'overdue', disconnected: 'archived', paused: 'pending' }

function stateText({ state, since, disconnected_by }: Connection): string {
  const when = formatDateTime(since)
  if (state === 'connected') return `Verbunden seit ${when}`
  if (state === 'unreachable') return `Nicht erreichbar seit ${when}`
  if (state === 'disconnected') return `Getrennt am ${when}${disconnected_by ? `, ${disconnectedByLabels[disconnected_by]}` : ''}`
  return 'Die Verbindung ruht, solange die Partnerfirma nicht aktiv ist.'
}

interface Props {
  partner: Partner
  /** undefined: nie verbunden */
  connection?: Connection
  canChange: boolean
  onInvite: () => void
}

/** Verbindungsteil einer Partnerkarte. */
export function PartnerConnection({ partner, connection, canChange, onInvite }: Props) {
  const client = useQueryClient()
  const [ending, setEnding] = useState(false)
  const [problem, setProblem] = useState('')
  const reload = () => client.invalidateQueries({ queryKey: connectionKeys.list })
  const test = useMutation({
    mutationFn: () => federationConnections.test(partner.id),
    onMutate: () => setProblem(''),
    onSuccess: async result => {
      if (result.ok) toast.success(partner.partner_name, result.message)
      else setProblem(result.message)
      await reload()
    },
    onError: error => setProblem(wireError(error)),
  })
  const disconnect = useMutation({
    mutationFn: () => federationConnections.disconnect(partner.id),
    onMutate: () => setProblem(''),
    onSuccess: async () => { toast.success('Verbindung getrennt', partner.partner_name); await reload(); setEnding(false) },
    onError: error => { setProblem(wireError(error)); setEnding(false) },
  })

  if (!connection || connection.state === 'disconnected') {
    return (
      <section className="partner-link" aria-label="Verbindung">
        <div><StatusBadge status="archived" label={connection ? 'Getrennt' : 'Nicht verbunden'} size="sm" /></div>
        {connection && <p className="module-hint">{stateText(connection)}</p>}
        {canChange && partner.status === 'active' && (
          <div className="module-actions"><button type="button" className="btn btn--secondary btn--sm" onClick={onInvite}>Zum Verbinden einladen</button></div>
        )}
      </section>
    )
  }
  const { state } = connection
  return (
    <section className="partner-link" aria-label="Verbindung">
      <div><StatusBadge status={badge[state]} label={state === 'connected' ? 'Verbunden' : state === 'unreachable' ? 'Nicht erreichbar' : 'Pausiert'} size="sm" /></div>
      <p className="module-hint">{stateText(connection)}</p>
      {connection.peer_name && connection.peer_name !== partner.partner_name && <p className="module-hint">Meldet sich als „{connection.peer_name}“</p>}
      <p className="module-hint">{connection.peer_address || 'Ohne eigene Adresse; der Partner holt Nachrichten selbst ab.'}</p>
      {connection.waiting > 0 && <p className="module-hint">{connection.waiting === 1 ? '1 Nachricht wartet' : `${connection.waiting} Nachrichten warten`} auf Zustellung.</p>}
      {state === 'unreachable' && connection.last_error && !problem && <p className="module-hint">Grund: {connection.last_error}</p>}
      {problem && <div className="module-alert" role="alert">{problem}</div>}
      <CheckNumber value={connection.check_code} />
      <div className="module-actions">
        {state !== 'paused' && <button type="button" className="btn btn--secondary btn--sm" disabled={test.isPending} onClick={() => test.mutate()}>{test.isPending ? 'Wird geprüft…' : 'Verbindung prüfen'}</button>}
        {canChange && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setEnding(true)}>Trennen</button>}
      </div>
      <ConfirmationDialog isOpen={ending} title="Verbindung trennen?" confirmLabel="Trennen" danger busy={disconnect.isPending} onConfirm={() => disconnect.mutate()} onClose={() => setEnding(false)}>
        <p>Die Verbindung mit <strong>{partner.partner_name}</strong> endet sofort auf beiden Seiten. {connection.waiting > 0 && 'Noch wartende Nachrichten werden nicht mehr zugestellt. '}Kontaktdaten und Zumietungen bleiben erhalten.</p>
        <p>Zum erneuten Verbinden ist eine neue Einladung nötig.</p>
      </ConfirmationDialog>
    </section>
  )
}
