import { useEffect, useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useAuthStore } from '../../../stores/authStore'
import { configApi } from '../../../services/api'
import { countSelectionServer } from '../../../services/countEquipment'
import { rentalError } from '../../../services/projectRental'
import { smtpAdmin, smtpOwner, assertSmtpOwner, smtpSettings, pendingSmtpTest, type SmtpConfig, type SmtpSave, type SmtpTestResult } from '../../../services/smtpSettings'
import '../Settings.scss'
import './EmailSettingsPage.scss'
const draftFor = (c: SmtpConfig): SmtpSave => ({ expected_revision: c.revision, host: c.host, port: c.port, username: c.username, sender_name: c.sender_name, sender_email: c.sender_email, bcc_email: c.bcc_email, tls_mode: c.tls_mode as SmtpSave['tls_mode'], password_action: 'keep' })
export default function EmailSettingsPage() {
  const session = useAuthStore(s => `${s.sessionId}:${s.tenantId}:${s.user?.id}`)
  return <Content key={`${session}:${countSelectionServer()}`} />
}
function Content() {
  const [scope] = useState(smtpOwner), admin = smtpAdmin(), [form, setForm] = useState<SmtpSave | null>(null), [baseline, setBaseline] = useState<SmtpConfig | null>(null)
  const [dirty, setDirty] = useState(false), changed = useRef(false), [busy, setBusy] = useState(false), lock = useRef(false), [error, setError] = useState(''), [notice, setNotice] = useState(''), [to, setTo] = useState(''), [version, setVersion] = useState(0), [result, setResult] = useState<SmtpTestResult | null>(null)
  const [signature, setSignature] = useState(''), [signatureLoaded, setSignatureLoaded] = useState(false), [signatureDirty, setSignatureDirty] = useState(false)
  const current = useQuery({ queryKey: ['smtp-settings', scope], queryFn: () => smtpSettings.get(scope), enabled: admin, retry: false })
  const sig = useQuery({ queryKey: ['smtp-signature', scope], queryFn: async () => { const v: unknown = await configApi.get('email.signature'); assertSmtpOwner(scope); if (typeof v === 'string') return v; if (v && typeof v === 'object' && ('text' in v ? typeof v.text === 'string' : !Object.keys(v).length)) return 'text' in v ? String(v.text) : ''; throw new Error('Gespeicherte E-Mail-Signatur ist ungültig.') }, enabled: admin, retry: false })
  useEffect(() => { if (current.data && !changed.current) { setBaseline(current.data); setForm(draftFor(current.data)) } }, [current.data])
  useEffect(() => { if (sig.data !== undefined && !signatureLoaded) { setSignature(sig.data); setSignatureLoaded(true) } }, [sig.data, signatureLoaded])
  useEffect(() => { try { setResult(smtpSettings.last(scope)) } catch (e) { setError(rentalError(e)) } }, [scope, version])
  useEffect(() => { const changed = () => setVersion(n => n + 1); window.addEventListener('storage', changed); return () => window.removeEventListener('storage', changed) }, [])
  let pending: ReturnType<typeof pendingSmtpTest> = null, storageError = ''; try { pending = pendingSmtpTest(scope) } catch (e) { storageError = rentalError(e) }
  function update(patch: Partial<SmtpSave>) { changed.current = true; setDirty(true); setNotice(''); setForm(f => f ? { ...f, ...patch } : null) }
  async function run(work: () => Promise<void>) { if (lock.current) return; lock.current = true; setBusy(true); setError(''); setNotice(''); try { await work(); assertSmtpOwner(scope) } catch (e) { try { assertSmtpOwner(scope); setError(rentalError(e)) } catch { /* Old session may not publish results. */ } } finally { lock.current = false; setBusy(false); setVersion(n => n + 1) } }
  async function save() { if (!form) return; const c: SmtpSave = { ...form, host: form.host.trim(), username: form.username.trim(), sender_name: form.sender_name.trim(), sender_email: form.sender_email.trim(), bcc_email: form.bcc_email.trim() }; const next = await smtpSettings.save(scope, c); assertSmtpOwner(scope); changed.current = false; setDirty(false); setBaseline(next); setForm(draftFor(next)); setNotice('SMTP-Einstellungen gespeichert. Das Kennwort wird nicht zurückgelesen.'); void current.refetch() }
  const disabled = busy || !admin
  if (!admin) return <div className="sp-page smtp-settings"><h1>E-Mail (SMTP)</h1><p>Nur Administratoren dürfen Versandkonten verwalten oder Testnachrichten senden.</p></div>
  return <div className="sp-page smtp-settings"><header className="sp-header"><h1>E-Mail (SMTP)</h1><p>Verschlüsselten Versand konfigurieren und die gespeicherte Konfiguration gezielt testen.</p></header>
    {(error || storageError) && <p role="alert" className="sp-msg--error">{storageError || error}</p>}{notice && <p role="status">{notice}</p>}
    {pending && <section className="sp-card"><h2>Unbestätigter SMTP-Test</h2><p>Empfänger {pending.to} · Konfigurationsstand {pending.expected_revision}. Eine fehlende Antwort bedeutet nicht, dass keine Nachricht versandt wurde.</p><button className="sp-btn" disabled={busy} onClick={() => void run(async () => { const r = await smtpSettings.retry(scope); assertSmtpOwner(scope); setResult(r) })}>Gespeicherten Teststatus erneut abrufen</button></section>}
    {current.isLoading && <p>SMTP-Einstellungen werden geladen…</p>}{current.error && <p role="alert">SMTP-Einstellungen konnten nicht geladen werden: {rentalError(current.error)}</p>}
    <button className="sp-btn" disabled={busy || current.isFetching} onClick={() => void current.refetch()}>Gespeicherte Einstellungen laden</button>
    {dirty && <p>Ungespeicherte Änderungen bleiben in diesem geöffneten Formular. Kennwörter werden nicht lokal gespeichert.</p>}
    {dirty && current.data && <div><p>Geladener Serverstand {current.data.revision}; Ihr Entwurf basiert auf Stand {form?.expected_revision}.</p><button className="sp-btn" disabled={busy} onClick={() => { if (window.confirm('Ungespeicherte SMTP-Eingaben einschließlich eingegebenem Kennwort verwerfen und den geladenen Serverstand übernehmen?')) { changed.current = false; setDirty(false); setBaseline(current.data); setForm(draftFor(current.data)) } }}>Geladenen Stand bewusst übernehmen</button></div>}
    {form && baseline && <section className="sp-card"><h2 className="sp-card__title">SMTP-Server · Stand {baseline.revision}</h2><div className="sp-grid">
      <label className="sp-field">Host<input className="sp-input" value={form.host} maxLength={253} disabled={disabled} onChange={e => update({ host: e.target.value })} /></label>
      <label className="sp-field">Port<input className="sp-input" type="number" min="1" max="65535" value={form.port || ''} disabled={disabled} onChange={e => update({ port: Number(e.target.value) })} /></label>
      <label className="sp-field">Verbindung<select className="sp-input" value={form.tls_mode} disabled={disabled} onChange={e => update({ tls_mode: e.target.value as SmtpSave['tls_mode'] })}><option value="starttls">STARTTLS (meist Port 587)</option><option value="implicit">TLS direkt (meist Port 465)</option></select></label>
      <label className="sp-field">Benutzername<input className="sp-input" value={form.username} maxLength={320} disabled={disabled} autoComplete="off" onChange={e => update({ username: e.target.value })} /></label>
      <label className="sp-field">SMTP-Passwort<select className="sp-input" value={form.password_action} disabled={disabled} onChange={e => update({ password_action: e.target.value as SmtpSave['password_action'], password: undefined })}><option value="keep">Gespeichertes Kennwort beibehalten</option><option value="replace">Kennwort ersetzen</option><option value="clear">Gespeichertes Kennwort löschen</option></select><span>{baseline.password_set ? 'Ein Kennwort ist gespeichert.' : 'Kein Kennwort gespeichert.'}</span></label>
      {form.password_action === 'replace' && <label className="sp-field">Neues SMTP-Kennwort<input className="sp-input" type="password" autoComplete="new-password" maxLength={4096} value={form.password || ''} disabled={disabled} onChange={e => update({ password: e.target.value })} /></label>}
      {form.password_action === 'clear' && <p>Beim Speichern wird das bisherige Kennwort gelöscht.</p>}
      <label className="sp-field">Absendername<input className="sp-input" value={form.sender_name} maxLength={200} disabled={disabled} onChange={e => update({ sender_name: e.target.value })} /></label>
      <label className="sp-field">Absender-E-Mail<input className="sp-input" type="email" value={form.sender_email} maxLength={254} disabled={disabled} onChange={e => update({ sender_email: e.target.value })} /></label>
      <label className="sp-field">BCC-E-Mail (optional)<input className="sp-input" type="email" value={form.bcc_email} maxLength={254} disabled={disabled} onChange={e => update({ bcc_email: e.target.value })} /></label>
    </div><button className="sp-btn sp-btn--primary" disabled={disabled || !dirty} onClick={() => void run(save)}>SMTP-Einstellungen speichern</button></section>}
    <section className="sp-card"><h2>Gespeicherte Einstellungen testen</h2><p>Eine einzelne Testnachricht senden. SMTP-Annahme bestätigt keine Zustellung im Postfach.</p><label className="sp-field">Testempfänger<input className="sp-input" type="email" value={to} maxLength={254} disabled={disabled || !!pending} onChange={e => setTo(e.target.value)} /></label>{dirty && <p>Zuerst die SMTP-Änderungen speichern oder bewusst verwerfen.</p>}<button className="sp-btn" disabled={disabled || dirty || !baseline?.configured || !to.trim() || !!pending || !!storageError} onClick={() => void run(async () => { const r = await smtpSettings.test(scope, baseline!.revision, to); assertSmtpOwner(scope); setResult(r) })}>Test-E-Mail senden</button>
      {result && <div role={result.status === 'failure' ? 'alert' : 'status'}><p>{result.status === 'accepted' ? 'Vom SMTP-Server angenommen. Die Zustellung im Postfach ist nicht bestätigt.' : result.status === 'unknown' ? 'Versandstatus unbekannt. Die Nachricht kann angenommen worden sein; der gespeicherte Auftrag wird nicht erneut versandt.' : 'SMTP-Versuch fehlgeschlagen. Bitte Konfiguration prüfen.'}</p><p>{result.to} · Stand {result.revision} · {new Date(result.attempted_at).toLocaleString('de-DE')}</p><details><summary>Technische Testangaben</summary>{result.operation_id}<br />{result.code}</details></div>}
    </section>
    <section className="sp-card"><h2>E-Mail-Signatur</h2>{sig.error && <p role="alert">{rentalError(sig.error)}</p>}<label className="sp-field">Signatur<textarea className="sp-textarea" value={signature} disabled={disabled || !signatureLoaded} onChange={e => { setSignature(e.target.value); setSignatureDirty(true) }} /></label><button className="sp-btn" disabled={disabled || !signatureLoaded || !signatureDirty} onClick={() => void run(async () => { await configApi.set('email.signature', { text: signature }); assertSmtpOwner(scope); setSignatureDirty(false); setNotice('E-Mail-Signatur gespeichert.') })}>Signatur separat speichern</button></section>
  </div>
}
