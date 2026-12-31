import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ConfirmationDialog } from '../../../components/Modal/Modal'
import { apiErrorMessage } from '../../../services/apiError'
import { displayName, type ManagedUser } from '../../../services/auth'
import { twoFactorApi } from '../../../services/twoFactor'

/** Vorgabe der Firma, dass Administratoren und Manager den zweiten Schritt nutzen. */
export function TwoFactorPolicyCard() {
  const queryClient = useQueryClient()
  const policy = useQuery({ queryKey: ['two-factor-policy'], queryFn: twoFactorApi.policy })
  const [asking, setAsking] = useState(false)
  const save = useMutation({
    mutationFn: twoFactorApi.setPolicy,
    onSuccess: () => {
      setAsking(false)
      void queryClient.invalidateQueries({ queryKey: ['two-factor-policy'] })
      void queryClient.invalidateQueries({ queryKey: ['two-factor'] })
    },
  })
  const failure = save.error ?? policy.error
  const mandatory = policy.data === true
  return (
    <section className="sp-card" aria-label="Anmeldung in zwei Schritten">
      <h2 className="sp-card__title">Anmeldung in zwei Schritten</h2>
      <label className="sp-toggle" style={{ gap: 'var(--spacing-4)' }}>
        <span className="sp-toggle__label">
          <strong>Für Administratoren und Manager vorschreiben</strong>
          <span>Neben dem Passwort ist dann ein Code vom Handy nötig. Wer ihn noch nicht nutzt, richtet ihn bei der nächsten Anmeldung ein. Alle anderen können ihn freiwillig im eigenen Profil einschalten.</span>
        </span>
        <input type="checkbox" checked={mandatory} disabled={policy.data === undefined || save.isPending} onChange={() => { save.reset(); setAsking(true) }} />
      </label>
      {failure && !asking && <p style={{ color: 'var(--color-danger-text)' }} role="alert">{apiErrorMessage(failure, 'Die Vorgabe konnte nicht geladen werden.')}</p>}
      <ConfirmationDialog
        isOpen={asking}
        title={mandatory ? 'Vorgabe aufheben?' : 'Zweiten Schritt vorschreiben?'}
        confirmLabel={mandatory ? 'Aufheben' : 'Vorschreiben'}
        busy={save.isPending}
        onConfirm={() => save.mutate(!mandatory)}
        onClose={() => setAsking(false)}
      >
        <p>{mandatory
          ? 'Administratoren und Manager dürfen den zweiten Schritt danach im eigenen Profil ausschalten. Wer ihn nutzt, behält ihn zunächst.'
          : 'Administratoren und Manager ohne zweiten Schritt brauchen bei der nächsten Anmeldung ihr Handy. Am Scanner melden sie sich dann per QR-Code aus dem eigenen Profil an. Laufende Sitzungen bleiben bestehen.'}</p>
        {save.isError && <p style={{ color: 'var(--color-danger-text)' }} role="alert">{apiErrorMessage(save.error, 'Die Vorgabe wurde nicht gespeichert.')}</p>}
      </ConfirmationDialog>
    </section>
  )
}

/** Hilft einer Person, deren Handy verloren ist. */
export function TwoFactorResetDialog({ user, onClose }: { user: ManagedUser; onClose: () => void }) {
  const queryClient = useQueryClient()
  const [password, setPassword] = useState('')
  const reset = useMutation({
    mutationFn: () => twoFactorApi.reset(user.id, password),
    onSuccess: () => { void queryClient.invalidateQueries({ queryKey: ['two-factor-users'] }); onClose() },
  })
  return (
    <ConfirmationDialog isOpen danger title="Zweiten Schritt zurücksetzen?" confirmLabel="Zurücksetzen" busy={reset.isPending} incomplete={password === ''} onConfirm={() => reset.mutate()} onClose={onClose}>
      <p><strong>{displayName(user)}</strong> meldet sich danach nur mit dem Passwort an und kann den zweiten Schritt neu einrichten. Alle Sitzungen der Person werden beendet.</p>
      <p>Bitte vergewissern Sie sich persönlich oder am Telefon, dass die Bitte wirklich von dieser Person kommt.</p>
      <div className="sp-field">
        <label className="sp-label" htmlFor="two-factor-admin-password">Ihr eigenes Passwort</label>
        <input id="two-factor-admin-password" className="sp-input" type="password" autoComplete="current-password" value={password} onChange={event => { reset.reset(); setPassword(event.target.value) }} />
      </div>
      {reset.isError && <p style={{ color: 'var(--color-danger-text)' }} role="alert">{apiErrorMessage(reset.error, 'Das Zurücksetzen ist fehlgeschlagen.')}</p>}
    </ConfirmationDialog>
  )
}
