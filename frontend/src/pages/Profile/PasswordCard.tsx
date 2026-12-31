import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Lock } from 'lucide-react'
import { apiErrorMessage } from '../../services/apiError'
import { authApi } from '../../services/auth'
import { passwordProblem } from '../../services/passwordRecovery'
import PasswordInput from './PasswordInput'

function strengthOf(password: string): { score: number; label: string; color: string } {
  const score = [password.length >= 8, password.length >= 12, /[a-z]/.test(password) && /[A-Z]/.test(password), /\d/.test(password), /[^a-zA-Z0-9]/.test(password)].filter(Boolean).length
  const [label, color] = score <= 1 ? ['Sehr schwach', 'danger'] : score === 2 ? ['Schwach', 'warning'] : score === 3 ? ['Mittel', 'yellow'] : score === 4 ? ['Stark', 'success'] : ['Sehr stark', 'cyan']
  return { score, label, color }
}

export default function PasswordCard() {
  const queryClient = useQueryClient()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const change = useMutation({
    mutationFn: () => authApi.changePassword(current, next),
    onSuccess: () => {
      setCurrent(''); setNext(''); setConfirmation('')
      void queryClient.invalidateQueries({ queryKey: ['sessions'] })
    },
  })
  const strength = strengthOf(next)
  const problem = next ? passwordProblem(next) : ''
  const mismatch = confirmation !== '' && next !== confirmation
  const ready = current !== '' && next !== '' && !problem && next === confirmation
  const submit = (event: FormEvent) => { event.preventDefault(); if (ready) change.mutate() }
  const edit = (set: (value: string) => void) => (value: string) => { change.reset(); set(value) }

  return (
    <div className="profile__card">
      <div className="profile__cardHeader"><Lock size={20} /><h2>Passwort ändern</h2></div>
      <form onSubmit={submit} className="profile__form">
        <div className="profile__formGroup"><PasswordInput id="password-current" label="Aktuelles Passwort" value={current} onChange={edit(setCurrent)} autoComplete="current-password" /></div>
        <div className="profile__formGroup">
          <PasswordInput id="password-next" label="Neues Passwort" value={next} onChange={edit(setNext)} autoComplete="new-password" invalid={problem !== ''} />
          {next && (
            <div className="profile__strengthBar">
              <div className="profile__strengthTrack"><div className={`profile__strengthFill profile__strengthFill--${strength.color}`} style={{ width: `${strength.score * 20}%` }} /></div>
              <span className={`profile__strengthLabel profile__strengthLabel--${strength.color}`}>{strength.label}</span>
            </div>
          )}
          <span className="profile__hint">{problem || 'Mindestens 8 Zeichen. Groß- und Kleinbuchstaben, Zahlen und Sonderzeichen machen es stärker.'}</span>
        </div>
        <div className="profile__formGroup">
          <PasswordInput id="password-confirm" label="Neues Passwort bestätigen" value={confirmation} onChange={edit(setConfirmation)} autoComplete="new-password" invalid={mismatch} />
          {mismatch && <span className="profile__error"><AlertTriangle size={12} />Die Passwörter stimmen nicht überein.</span>}
        </div>
        {change.isError && <span className="profile__error" role="alert">{apiErrorMessage(change.error, 'Das Passwort konnte nicht geändert werden.')}</span>}
        {change.isSuccess && <span className="profile__hint" role="status">Passwort geändert. Alle anderen Sitzungen wurden beendet.</span>}
        <button type="submit" className="profile__btn" disabled={!ready || change.isPending}><Lock size={16} />{change.isPending ? 'Wird geändert…' : 'Passwort ändern'}</button>
      </form>
    </div>
  )
}
