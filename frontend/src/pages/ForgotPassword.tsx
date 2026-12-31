import { useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { passwordRecovery, recoveryError } from '../services/passwordRecovery'
import { usePublicCompany } from '../services/publicCompany'
import { Input } from '../components/Form/Input'
import './Login.scss'
export default function ForgotPasswordPage() {
  const [email, setEmail] = useState(''), [typedTenant, setTenant] = useState(() => localStorage.getItem('cd_tenant')), [error, setError] = useState(''), [success, setSuccess] = useState(false), [busy, setBusy] = useState(false), lock = useRef(false)
  const known = usePublicCompany().data?.slug ?? '', tenant = typedTenant ?? known
  async function submit(e: React.FormEvent) {
    e.preventDefault(); if (lock.current) return; lock.current = true; setBusy(true); setError('')
    try { await passwordRecovery.request(email, tenant); setSuccess(true) } catch (e) { setError(recoveryError(e)) } finally { lock.current = false; setBusy(false) }
  }
  return <div className="login-page"><div className="login-card"><header className="login-card__header"><h1 className="login-card__title">Passwort vergessen</h1><p className="login-card__subtitle">Reset-Link für Ihr Firmenkonto anfordern.</p></header>
    {success ? <div className="login-form"><p role="status">Anfrage angenommen. Falls ein aktives Konto zu dieser Firmenkennung und E-Mail-Adresse besteht, erhalten Sie einen Link zum Zurücksetzen. Bitte auch den Spamordner prüfen.</p><Link to="/login">Zurück zur Anmeldung</Link></div> : <form className="login-form" onSubmit={submit}>{error && <p className="login-form__error" role="alert">{error}</p>}<Input id="recovery-company" label="Firmenkennung" value={tenant} onChange={e => setTenant(e.target.value)} disabled={busy} autoComplete="organization" autoFocus /><Input id="recovery-email" label="E-Mail-Adresse" type="email" value={email} onChange={e => setEmail(e.target.value)} disabled={busy} autoComplete="email" /><button className="login-form__submit" disabled={busy}>{busy ? 'Anfrage wird gesendet…' : 'Reset-Link anfordern'}</button><Link to="/login">Zurück zur Anmeldung</Link></form>}
  </div></div>
}
