import { useState, type FormEvent } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Input } from '../components/Form/Input'
import { apiErrorMessage } from '../services/apiError'
import { authApi, signOut } from '../services/auth'
import { passwordProblem } from '../services/passwordRecovery'
import { useAuthStore } from '../stores/authStore'
import './Login.scss'

/** First sign-in with a password chosen by the administrator. */
export default function StartPasswordPage() {
  const user = useAuthStore(state => state.user)
  const setUser = useAuthStore(state => state.setUser)
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirmation, setConfirmation] = useState('')
  const [checked, setChecked] = useState(false)
  const save = useMutation({
    mutationFn: () => authApi.changePassword(current, next),
    onSuccess: () => { if (user) setUser({ id: user.id, email: user.email, name: user.name }) },
  })
  const problems = {
    current: current ? '' : 'Bitte das Startpasswort eingeben.',
    next: passwordProblem(next) || (next === current ? 'Bitte ein anderes Passwort als das Startpasswort wählen.' : ''),
    confirmation: next === confirmation ? '' : 'Die Passwörter stimmen nicht überein.',
  }
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setChecked(true)
    if (!Object.values(problems).some(Boolean)) save.mutate()
  }
  const field = (id: keyof typeof problems, label: string, value: string, set: (value: string) => void, autoComplete: string) => (
    <Input id={`start-password-${id}`} label={label} type="password" value={value} autoComplete={autoComplete} disabled={save.isPending}
      error={checked && problems[id] ? problems[id] : undefined} onChange={event => { save.reset(); set(event.target.value) }} />
  )

  return (
    <div className="login-page">
      <main className="login-shell login-shell--single">
        <section className="login-card" aria-label="Eigenes Passwort festlegen">
          <div className="login-card__header">
            <p className="login-card__eyebrow">Erste Anmeldung</p>
            <h1 className="login-card__title">Eigenes Passwort festlegen</h1>
            <p className="login-card__subtitle">Sie sind mit einem Startpasswort angemeldet. Bitte wählen Sie jetzt ein eigenes, das nur Sie kennen.</p>
          </div>
          <form className="login-form" onSubmit={submit} noValidate>
            {save.isError && <div className="login-form__error" role="alert">{apiErrorMessage(save.error, 'Das Passwort konnte nicht geändert werden.')}</div>}
            {field('current', 'Startpasswort', current, setCurrent, 'current-password')}
            {field('next', 'Neues Passwort', next, setNext, 'new-password')}
            {field('confirmation', 'Neues Passwort bestätigen', confirmation, setConfirmation, 'new-password')}
            <button type="submit" className="login-form__submit" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Passwort speichern'}</button>
            <button type="button" className="login-form__cancel" onClick={signOut}>Abmelden</button>
          </form>
        </section>
      </main>
    </div>
  )
}
