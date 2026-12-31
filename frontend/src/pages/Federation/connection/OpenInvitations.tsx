import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { connectionKeys, federationConnections } from '../../../services/federationConnections'
import { formatDateTime, wireError } from '../../../services/moduleWire'
import { toast } from '../../../utils/toasts'

/** Einladungen, deren Code noch niemand eingelöst hat. */
export function OpenInvitations({ canChange }: { canChange: boolean }) {
  const client = useQueryClient()
  const invitations = useQuery({ queryKey: connectionKeys.invitations, queryFn: federationConnections.invitations, refetchInterval: 20_000 })
  const revoke = useMutation({
    mutationFn: federationConnections.revoke,
    onSuccess: () => { toast.success('Einladung zurückgezogen') },
    onSettled: () => client.invalidateQueries({ queryKey: connectionKeys.invitations }),
  })
  if (!invitations.data?.length) return null
  return (
    <section className="module-card" aria-label="Offene Einladungen">
      <h3>Offene Einladungen</h3>
      {revoke.error && <div className="module-alert" role="alert">{wireError(revoke.error)}</div>}
      <ul className="partner-invitations">
        {invitations.data.map(item => (
          <li key={item.id}>
            <span>{item.partner_name || 'Neue Partnerfirma'}<small>Erstellt {formatDateTime(item.created_at)}, gültig bis {formatDateTime(item.expires_at)}</small></span>
            {canChange && <button type="button" className="btn btn--secondary btn--sm" disabled={revoke.isPending} onClick={() => revoke.mutate(item.id)}>Zurückziehen</button>}
          </li>
        ))}
      </ul>
    </section>
  )
}
