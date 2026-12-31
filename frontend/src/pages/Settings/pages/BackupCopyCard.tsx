import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { CloudUpload } from 'lucide-react'
import { ConfirmationDialog } from '../../../components/Modal/Modal'
import { apiErrorMessage } from '../../../services/apiError'
import { backupCopyApi, copyFailed, unknownCertificate, type BackupCopy, type CopyKind } from '../../../services/backupCopy'
import { formatDateTime } from '../../../services/moduleWire'
import { BackupCopyFiles } from './BackupCopyFiles'

const KEY = ['system', 'backup-copy']
const KEEP = [[7, '7 Tage'], [30, '30 Tage'], [90, '90 Tage'], [365, '1 Jahr'], [0, 'Unbegrenzt']] as const

function CopyForm({ copy, onDone }: { copy: BackupCopy; onDone: () => void }) {
  const client = useQueryClient()
  const [kind, setKind] = useState<CopyKind>(copy.kind || 'webdav')
  const [url, setUrl] = useState(copy.url), [username, setUsername] = useState(copy.username), [password, setPassword] = useState('')
  const [encrypt, setEncrypt] = useState(copy.kind === '' || copy.encrypted), [passphrase, setPassphrase] = useState('')
  const [keep, setKeep] = useState(copy.kind ? copy.keep_days : 90), [trusted, setTrusted] = useState(copy.fingerprint)
  const save = useMutation({
    mutationFn: (fingerprint: string) => backupCopyApi.save({
      kind, url, username, fingerprint, keep_days: keep,
      password: password || !copy.has_password ? password : null,
      passphrase: !encrypt ? '' : passphrase || !copy.encrypted ? passphrase : null,
    }),
    onSuccess: saved => { client.setQueryData(KEY, saved); onDone() },
  })
  const certificate = unknownCertificate(save.error)
  const submit = (event: FormEvent) => { event.preventDefault(); save.mutate(kind === 'webdav' ? trusted : '') }
  const change = (set: (value: string) => void) => (event: { target: { value: string } }) => { set(event.target.value); setTrusted('') }
  return (
    <form onSubmit={submit}>
      <div className="sp-grid">
        <div className="sp-field">
          <label className="sp-label" htmlFor="copy-kind">Art</label>
          <select id="copy-kind" className="sp-select" value={kind} onChange={event => { setKind(event.target.value as CopyKind); save.reset() }}>
            <option value="webdav">Online-Speicher oder NAS über WebDAV</option>
            <option value="folder">Ordner am Server (NAS oder USB-Platte)</option>
          </select>
        </div>
        <div className="sp-field">
          <label className="sp-label" htmlFor="copy-keep">Kopien aufbewahren</label>
          <select id="copy-keep" className="sp-select" value={keep} onChange={event => setKeep(Number(event.target.value))}>
            {KEEP.map(([days, label]) => <option key={days} value={days}>{label}</option>)}
            {!KEEP.some(([days]) => days === keep) && <option value={keep}>{`${keep} Tage`}</option>}
          </select>
        </div>
        {kind === 'webdav' && <>
          <div className="sp-field">
            <label className="sp-label" htmlFor="copy-url">Adresse des Ordners</label>
            <input id="copy-url" className="sp-input" type="url" required maxLength={500} placeholder="https://nas.example.de:5006/sicherung/cratedesk" value={url} onChange={change(setUrl)} />
          </div>
          <div className="sp-field">
            <label className="sp-label" htmlFor="copy-user">Benutzername</label>
            <input id="copy-user" className="sp-input" autoComplete="off" maxLength={200} value={username} onChange={event => setUsername(event.target.value)} />
          </div>
          <div className="sp-field">
            <label className="sp-label" htmlFor="copy-password">Kennwort des Speichers</label>
            <input id="copy-password" className="sp-input" type="password" autoComplete="new-password" maxLength={500} placeholder={copy.has_password ? 'Gespeichert, leer lassen zum Behalten' : ''} value={password} onChange={event => setPassword(event.target.value)} />
          </div>
        </>}
      </div>
      {kind === 'webdav' && <p className="sp-hint">Bei Nextcloud steht die Adresse unter „Dateien“ → „Einstellungen“ → „WebDAV“. Bei Synology das Paket „WebDAV Server“ einschalten. Bitte einen eigenen Ordner und, wenn möglich, ein eigenes Konto nur für die Sicherungen nehmen.</p>}
      {kind === 'webdav' && url.trim().startsWith('http://') && <p role="status">Bei http:// geht das Kennwort unverschlüsselt durchs Netz. Nur im eigenen Netzwerk verwenden.</p>}
      {kind === 'folder' && !copy.folder_available && <p role="alert">Es ist noch kein Ordner eingebunden. Das NAS oder die USB-Platte am Server einbinden, den Pfad in der Datei .env als BACKUP_COPY_PATH eintragen (zum Beispiel /mnt/nas/cratedesk) und CrateDesk neu starten.</p>}
      {kind === 'folder' && copy.folder_available && copy.same_drive && <p role="alert">Der Ordner liegt auf demselben Laufwerk wie CrateDesk. Geht das Laufwerk kaputt, ist auch die Kopie weg.</p>}
      <label className="sp-check"><input type="checkbox" checked={encrypt} onChange={event => setEncrypt(event.target.checked)} /> Kopien verschlüsseln (empfohlen, sie enthalten alle Kunden- und Firmendaten)</label>
      {encrypt && (
        <div className="sp-field">
          <label className="sp-label" htmlFor="copy-passphrase">Kennwort für die Verschlüsselung</label>
          <input id="copy-passphrase" className="sp-input" type="password" autoComplete="new-password" minLength={12} maxLength={200} required={!copy.encrypted} placeholder={copy.encrypted ? 'Gespeichert, leer lassen zum Behalten' : 'Mindestens 12 Zeichen'} value={passphrase} onChange={event => setPassphrase(event.target.value)} />
          <span className="sp-hint">Bitte außerhalb von CrateDesk aufbewahren. Ohne dieses Kennwort lassen sich die Kopien nicht mehr öffnen. Nach einer Änderung brauchen ältere Kopien weiter das alte.</span>
        </div>
      )}
      {certificate && <div role="alert">
        <p>Der Speicherort nutzt ein eigenes Zertifikat. Das ist bei einem NAS im eigenen Netz üblich. Vertrauen Sie ihm nur, wenn dieser Fingerabdruck mit dem am Gerät übereinstimmt:</p>
        <p style={{ overflowWrap: 'anywhere' }}><code>{certificate.replace(/(..)(?!$)/g, '$1:')}</code></p>
        <button type="button" className="sp-btn sp-btn--secondary" onClick={() => { setTrusted(certificate); save.mutate(certificate) }}>Diesem Zertifikat vertrauen</button>
      </div>}
      <div className="sp-footer">
        {save.error && !certificate && <span className="sp-msg--error" role="alert">{apiErrorMessage(save.error, 'Der Speicherort konnte nicht geprüft werden.')}</span>}
        <button type="button" className="sp-btn sp-btn--secondary" disabled={save.isPending} onClick={onDone}>Abbrechen</button>
        <button type="submit" className="sp-btn sp-btn--primary" disabled={save.isPending || kind === 'folder' && !copy.folder_available}>{save.isPending ? 'Wird geprüft…' : 'Prüfen und speichern'}</button>
      </div>
    </form>
  )
}

/** Zweiter Speicherort, damit ein Defekt oder Diebstahl des Servers nicht alle Sicherungen mitnimmt. */
export function BackupCopyCard() {
  const client = useQueryClient()
  const [editing, setEditing] = useState(false), [removing, setRemoving] = useState(false)
  const { data: copy, error, refetch } = useQuery({ queryKey: KEY, queryFn: backupCopyApi.get, refetchInterval: 15_000 })
  const run = useMutation({ mutationFn: backupCopyApi.run, onSuccess: saved => { client.setQueryData(KEY, saved) } })
  const remove = useMutation({
    mutationFn: () => backupCopyApi.save({ kind: '', url: '', username: '', password: null, fingerprint: '', passphrase: null, keep_days: 0 }),
    onSuccess: saved => { client.setQueryData(KEY, saved); setRemoving(false) },
  })
  const rows: Array<[string, string]> = copy ? [
    ['Speicherort', copy.kind === 'folder' ? 'Eingebundener Ordner am Server' : copy.url],
    ['Letzte Kopie', copy.running ? 'wird gerade übertragen' : copy.last_success_at ? formatDateTime(copy.last_success_at) : 'noch keine'],
    ['Aufbewahrung', copy.keep_days ? `${copy.keep_days} Tage` : 'Unbegrenzt'],
    ['Verschlüsselung', copy.encrypted ? 'eingeschaltet' : 'ausgeschaltet'],
  ] : []
  return (
    <section className="sp-card" aria-label="Zweiter Speicherort">
      <h3 className="sp-card__title"><CloudUpload size={18} aria-hidden /> Zweiter Speicherort</h3>
      {error ? <p role="alert">{apiErrorMessage(error, 'Der zweite Speicherort konnte nicht geladen werden.')} <button className="sp-btn sp-btn--secondary" onClick={() => void refetch()}>Erneut versuchen</button></p>
        : !copy ? <p>Stand wird geladen …</p>
        : editing ? <CopyForm copy={copy} onDone={() => setEditing(false)} />
        : copy.kind === '' ? <>
          <p>Bisher liegen alle Sicherungen nur auf diesem Server. Geht er kaputt oder wird er gestohlen, sind auch die Sicherungen weg. CrateDesk kann jede Sicherung automatisch zusätzlich auf ein NAS oder in einen Online-Speicher kopieren.</p>
          <button className="sp-btn sp-btn--primary" onClick={() => setEditing(true)}>Zweiten Speicherort einrichten</button>
        </> : <>
          {copyFailed(copy) && <p role="alert" style={{ color: 'var(--color-danger-text)' }}>Die letzte Kopie ist fehlgeschlagen: {copy.last_error} CrateDesk versucht es stündlich erneut.</p>}
          {copy.kind === 'folder' && copy.same_drive && <p role="alert">Der Ordner liegt auf demselben Laufwerk wie CrateDesk. Geht das Laufwerk kaputt, ist auch die Kopie weg.</p>}
          <p>Nach jeder Sicherung wird die neueste automatisch hierher kopiert.</p>
          <div className="sp-grid">
            {rows.map(([label, value]) => <div className="sp-field" key={label}><span className="sp-label">{label}</span><span style={{ overflowWrap: 'anywhere' }}>{value}</span></div>)}
          </div>
          <div className="sp-footer">
            {run.isSuccess && !copy.running && <span role="status">Eine fehlende Kopie wird in der nächsten Minute übertragen.</span>}
            {run.error && <span className="sp-msg--error" role="alert">{apiErrorMessage(run.error, 'Die Kopie konnte nicht gestartet werden.')}</span>}
            <button className="sp-btn sp-btn--secondary" onClick={() => setRemoving(true)}>Abschalten</button>
            <button className="sp-btn sp-btn--secondary" onClick={() => setEditing(true)}>Ändern</button>
            <button className="sp-btn sp-btn--primary" disabled={run.isPending || copy.running} onClick={() => run.mutate()}>Jetzt kopieren</button>
          </div>
          <BackupCopyFiles />
        </>}
      <ConfirmationDialog isOpen={removing} title="Zweiten Speicherort abschalten" confirmLabel="Abschalten" danger busy={remove.isPending} onClose={() => setRemoving(false)} onConfirm={() => remove.mutate()}>
        Neue Sicherungen liegen danach nur noch auf diesem Server. Vorhandene Kopien am zweiten Speicherort bleiben dort liegen.
      </ConfirmationDialog>
    </section>
  )
}
