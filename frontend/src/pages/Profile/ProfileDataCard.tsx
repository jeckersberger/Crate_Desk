import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Lock, Mail, Phone, Save, Shield, User } from 'lucide-react'
import { apiErrorMessage } from '../../services/apiError'
import { authApi, displayName, type Account } from '../../services/auth'
import { ROLE_LABELS } from '../../services/roles'
import { useAuthStore } from '../../stores/authStore'

export default function ProfileDataCard({ account }: { account: Account }) {
  const queryClient = useQueryClient()
  const setUser = useAuthStore(state => state.setUser)
  const [form, setForm] = useState({ first_name: account.first_name, last_name: account.last_name, email: account.email, phone: account.phone })
  const [password, setPassword] = useState('')
  const newAddress = form.email.trim() !== account.email
  const save = useMutation({
    mutationFn: () => authApi.updateProfile({ ...form, ...(newAddress && { current_password: password }) }),
    onSuccess: saved => {
      queryClient.setQueryData(['profile'], saved)
      setPassword('')
      setForm({ first_name: saved.first_name, last_name: saved.last_name, email: saved.email, phone: saved.phone })
      setUser({ id: saved.id, email: saved.email, name: displayName(saved) })
    },
  })
  const change = (key: keyof typeof form, value: string) => { save.reset(); setForm(previous => ({ ...previous, [key]: value })) }
  const submit = (event: FormEvent) => { event.preventDefault(); save.mutate() }

  return (
    <div className="profile__card">
      <div className="profile__cardHeader"><User size={20} /><h2>Persönliche Daten</h2></div>
      <form onSubmit={submit} className="profile__form">
        <div className="profile__formRow">
          <div className="profile__formGroup">
            <label className="profile__label" htmlFor="profile-first-name">Vorname</label>
            <input id="profile-first-name" className="profile__input" value={form.first_name} maxLength={100} autoComplete="given-name" onChange={event => change('first_name', event.target.value)} />
          </div>
          <div className="profile__formGroup">
            <label className="profile__label" htmlFor="profile-last-name">Nachname</label>
            <input id="profile-last-name" className="profile__input" value={form.last_name} maxLength={100} autoComplete="family-name" onChange={event => change('last_name', event.target.value)} />
          </div>
        </div>
        <div className="profile__formGroup">
          <label className="profile__label" htmlFor="profile-email"><Mail size={14} />E-Mail</label>
          <input id="profile-email" type="email" required className="profile__input" value={form.email} maxLength={255} autoComplete="email" onChange={event => change('email', event.target.value)} />
          <span className="profile__hint">Mit dieser Adresse melden Sie sich an. Eine Änderung gilt sofort.</span>
        </div>
        {newAddress && (
          <div className="profile__formGroup">
            <label className="profile__label" htmlFor="profile-current-password"><Lock size={14} />Aktuelles Passwort</label>
            <input id="profile-current-password" type="password" required className="profile__input" value={password} autoComplete="current-password" onChange={event => { save.reset(); setPassword(event.target.value) }} />
            <span className="profile__hint">Zur Sicherheit nötig, weil Sie die Anmeldeadresse ändern. Die bisherige Adresse bekommt eine Nachricht.</span>
          </div>
        )}
        <div className="profile__formGroup">
          <label className="profile__label" htmlFor="profile-phone"><Phone size={14} />Telefon</label>
          <input id="profile-phone" type="tel" className="profile__input" value={form.phone} maxLength={50} autoComplete="tel" onChange={event => change('phone', event.target.value)} />
        </div>
        <div className="profile__formGroup">
          <span className="profile__label"><Shield size={14} />Rolle</span>
          <span>{ROLE_LABELS[account.role]}</span>
          <span className="profile__hint">Die Rolle vergibt ein Administrator.</span>
        </div>
        {save.isError && <span className="profile__error" role="alert">{apiErrorMessage(save.error, 'Das Profil konnte nicht gespeichert werden.')}</span>}
        {save.isSuccess && <span className="profile__hint" role="status">Profil gespeichert.</span>}
        <button type="submit" className="profile__btn" disabled={save.isPending}><Save size={16} />{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
      </form>
    </div>
  )
}
