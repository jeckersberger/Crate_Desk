import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Select } from '../../components/Form/Select'
import { displayName, userApi, type ManagedUser } from '../../services/auth'
import { crewAccountApi } from '../../services/crewAccount'
import { usePermissions } from '../../services/roles'
import { transportError as errorText } from '../../services/transport'
import { toast } from '../../utils/toasts'

const accountLabel = (user: ManagedUser) => `${displayName(user)} (${user.email})${user.is_active ? '' : ' – deaktiviert'}`

function AccountForm({ memberId, linked, users }: { memberId: string; linked: string | null; users: ManagedUser[] }) {
  const client = useQueryClient()
  const [selected, setSelected] = useState(linked ?? '')
  const save = useMutation({
    mutationFn: () => crewAccountApi.set(memberId, selected || null),
    onSuccess: async result => {
      client.setQueryData(['crew-account', memberId], result)
      toast.success(result ? 'Benutzerkonto verknüpft' : 'Verknüpfung gelöst')
      await Promise.all([
        client.invalidateQueries({ queryKey: ['crew-account', memberId] }),
        client.invalidateQueries({ queryKey: ['transport'] }),
      ])
    },
  })
  const name = (id: string | null) => {
    if (!id) return 'kein Konto'
    const user = users.find(entry => entry.id === id)
    return user ? accountLabel(user) : 'nicht mehr vorhandenes Konto'
  }
  const options = users.filter(user => user.is_active || user.id === linked).map(user => ({ value: user.id, label: accountLabel(user) }))
  if (linked && !options.some(option => option.value === linked)) options.push({ value: linked, label: name(linked) })
  const history = useQuery({ queryKey: ['crew-account', memberId, 'history'], queryFn: () => crewAccountApi.history(memberId) })

  return (
    <>
      <form aria-label="Benutzerkonto verknüpfen" onSubmit={event => { event.preventDefault(); save.mutate() }}>
        <Select id="crew-account" label="Benutzerkonto" value={selected} disabled={save.isPending}
          options={[{ value: '', label: 'Kein Benutzerkonto' }, ...options]} onChange={event => { save.reset(); setSelected(event.target.value) }} />
        {save.error && <p role="alert" className="form-error">{errorText(save.error)}</p>}
        <button type="submit" className="btn btn--primary" disabled={save.isPending || selected === (linked ?? '')}>
          {save.isPending ? 'Wird gespeichert…' : selected || !linked ? 'Konto verknüpfen' : 'Verknüpfung lösen'}
        </button>
      </form>
      <p className="crew-account__hint">
        Mit diesem Konto bedient ein Fahrer seine eigenen Touren. Nach einer Änderung müssen bereits geplante Touren dieser Person einmal neu gespeichert werden.
      </p>
      {history.error && <p role="alert" className="form-error">Protokoll konnte nicht geladen werden: {errorText(history.error)}</p>}
      {!!history.data?.length && (
        <details>
          <summary>Änderungen ({history.data.length})</summary>
          <ul className="crew-account__history" aria-label="Änderungen der Verknüpfung">
            {history.data.map(event => (
              <li key={event.id}>
                {name(event.old_user_id)} → {name(event.new_user_id)}
                <div className="crew-account__hint">{new Date(event.created_at).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' })} · {event.actor_email}</div>
              </li>
            ))}
          </ul>
        </details>
      )}
    </>
  )
}

/** Karte auf der Crew-Seite; nur Administratoren sehen und ändern die Verknüpfung. */
export function CrewAccount({ memberId }: { memberId: string }) {
  const { admin } = usePermissions()
  const linked = useQuery({ queryKey: ['crew-account', memberId], queryFn: () => crewAccountApi.get(memberId), enabled: admin })
  const users = useQuery({ queryKey: ['users'], queryFn: userApi.list, enabled: admin })
  if (!admin) return null
  const error = linked.error ?? users.error
  return (
    <section className="detail-card crew-account" aria-label="Benutzerkonto">
      <h2 className="detail-card__title">Benutzerkonto</h2>
      {error ? (
        <p role="alert" className="form-error">
          {errorText(error)}{' '}
          <button type="button" className="btn btn--sm btn--secondary" onClick={() => { void linked.refetch(); void users.refetch() }}>Erneut laden</button>
        </p>
      ) : linked.data === undefined || !users.data
        ? <p role="status" className="crew-account__hint">Benutzerkonto wird geladen…</p>
        : <AccountForm key={linked.data ?? ''} memberId={memberId} linked={linked.data} users={users.data} />}
    </section>
  )
}
