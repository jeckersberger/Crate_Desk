import { useLayoutEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { passwordProblem, passwordRecovery, recoveryError } from '../services/passwordRecovery'
import { Input } from '../components/Form/Input'
import './Login.scss'
export default function ResetPasswordPage() {
  const params = useParams<{ token: string }>()
  const [token] = useState(() => new URLSearchParams(window.location.hash.slice(1)).get('token') || params.token || '')
  const [password, setPassword] = useState(''), [confirm, setConfirm] = useState(''), [error, setError] = useState(''), [busy, setBusy] = useState(false), [success, setSuccess] = useState(false), lock = useRef(false)
  useLayoutEffect(() => { window.history.replaceState(window.history.state, '', '/reset-password') }, [])
  const validToken = /^[0-9a-f]{64}$/i.test(token)
  async function submit(e: React.FormEvent) {
    e.preventDefault(); if (lock.current) return
    const problem = passwordProblem(password) || (password !== confirm ? 'Die Passwörter stimmen nicht überein.' : '')
    if (problem) { setError(problem); return }
    lock.current = true; setBusy(true); setError('')
    try { await passwordRecovery.reset(token, password); setPassword(''); setConfirm(''); setSuccess(true) } catch (e) { setError(recoveryError(e)) } finally { lock.current = false; setBusy(false) }
  }
  return <div className="login-page"><div className="login-card"><header className="login-card__header"><h1 className="login-card__title">Neues Passwort</h1><p className="login-card__subtitle">Mindestens 8 Zeichen. Dieser Link kann nur einmal verwendet werden.</p></header>
    {success ? <div className="login-form"><p role="status">Ihr Passwort wurde geändert. Melden Sie sich mit dem neuen Passwort an.</p><Link to="/login">Zur Anmeldung</Link></div> : !validToken ? <div className="login-form"><p role="alert">Kein gültiger Reset-Link vorhanden.</p><Link to="/forgot-password">Neuen Reset-Link anfordern</Link></div> : <form className="login-form" onSubmit={submit}>{error && <p className="login-form__error" role="alert">{error}</p>}<Input id="new-password" label="Neues Passwort" type="password" value={password} onChange={e => setPassword(e.target.value)} disabled={busy} autoComplete="new-password" autoFocus /><Input id="confirm-password" label="Passwort bestätigen" type="password" value={confirm} onChange={e => setConfirm(e.target.value)} disabled={busy} autoComplete="new-password" /><button className="login-form__submit" disabled={busy}>{busy ? 'Passwort wird geändert…' : 'Passwort zurücksetzen'}</button><Link to="/forgot-password">Neuen Reset-Link anfordern</Link></form>}
  </div></div>
}
