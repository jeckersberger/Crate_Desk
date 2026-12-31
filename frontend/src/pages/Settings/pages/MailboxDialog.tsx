import { useState } from 'react'
import { Input } from '../../../components/Form/Input'
import { Select } from '../../../components/Form/Select'
import { Modal } from '../../../components/Modal/Modal'
import { MAILBOX_TYPE_LABELS, MAIL_TLS_LABELS, type Mailbox, type MailboxInput, type MailboxType, type MailTlsMode } from '../../../types/mail'

const EMPTY: MailboxInput = {
  type: 'personal', label: '', email: '', sender_name: '', imap_host: '', imap_port: 993, imap_tls_mode: 'implicit',
  smtp_host: '', smtp_port: 465, smtp_tls_mode: 'implicit', username: '', password: '',
}
const USUAL_PORTS = { imap: { implicit: 993, starttls: 143 }, smtp: { implicit: 465, starttls: 587 } } as const
const TLS_OPTIONS = (Object.keys(MAIL_TLS_LABELS) as MailTlsMode[]).map(value => ({ value, label: MAIL_TLS_LABELS[value] }))

interface MailboxDialogProps {
  /** Null legt ein neues Postfach an. */
  mailbox: Mailbox | null
  shared: boolean
  busy: boolean
  error: string
  onSave: (input: MailboxInput) => void
  onClose: () => void
}

function initial(mailbox: Mailbox | null): MailboxInput {
  if (!mailbox?.connection) return EMPTY
  return { ...mailbox.connection, type: mailbox.type, label: mailbox.label, email: mailbox.email, sender_name: mailbox.sender_name, password: '' }
}

export function MailboxDialog({ mailbox, shared, busy, error, onSave, onClose }: MailboxDialogProps) {
  const [form, setForm] = useState(() => initial(mailbox))
  const [missing, setMissing] = useState('')
  const edit = (change: Partial<MailboxInput>) => { setForm(current => ({ ...current, ...change })); setMissing('') }
  const text = (key: 'label' | 'email' | 'sender_name' | 'imap_host' | 'smtp_host' | 'username') => ({ value: form[key], disabled: busy, onChange: (event: React.ChangeEvent<HTMLInputElement>) => edit({ [key]: event.target.value }) })

  // Persönliche und gemeinsame Postfächer lassen sich nicht ineinander umwandeln.
  const types = (Object.keys(MAILBOX_TYPE_LABELS) as MailboxType[]).filter(type => mailbox ? (type === 'personal') === (mailbox.type === 'personal') : shared || type === 'personal')
  const old = mailbox?.connection
  const serverChanged = !!old && (['imap_host', 'imap_port', 'smtp_host', 'smtp_port', 'username'] as const).some(key => old[key] !== form[key])

  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    const input = { ...form, label: form.label.trim(), email: form.email.trim(), sender_name: form.sender_name.trim(), imap_host: form.imap_host.trim(), smtp_host: form.smtp_host.trim(), username: form.username.trim() || form.email.trim() }
    const problem = !input.label ? 'Bitte eine Bezeichnung angeben.' : !input.email ? 'Bitte die E-Mail-Adresse angeben.' : !input.imap_host || !input.smtp_host ? 'Bitte beide Server angeben.'
      : ![input.imap_port, input.smtp_port].every(port => Number.isInteger(port) && port > 0 && port < 65536) ? 'Bitte gültige Ports angeben.'
        : !input.password && !mailbox ? 'Bitte das Passwort angeben.' : !input.password && serverChanged ? 'Nach einer Änderung von Server oder Benutzername bitte das Passwort erneut eingeben.' : ''
    setMissing(problem)
    if (!problem) onSave(input)
  }

  const server = (protocol: 'imap' | 'smtp', title: string) => (
    <fieldset style={{ border: 'none', margin: 0, padding: 0 }}>
      <legend className="sp-label">{title}</legend>
      <Input id={`mailbox-${protocol}-host`} label={`${protocol.toUpperCase()}-Server`} placeholder={`${protocol}.beispiel.de`} {...text(`${protocol}_host`)} />
      <div className="sp-grid">
        <Select id={`mailbox-${protocol}-tls`} label={`${protocol.toUpperCase()}-Verschlüsselung`} options={TLS_OPTIONS} value={form[`${protocol}_tls_mode`]} disabled={busy}
          onChange={event => { const mode = event.target.value as MailTlsMode; edit({ [`${protocol}_tls_mode`]: mode, [`${protocol}_port`]: USUAL_PORTS[protocol][mode] }) }} />
        <Input id={`mailbox-${protocol}-port`} label={`${protocol.toUpperCase()}-Port`} type="number" min={1} max={65535} value={form[`${protocol}_port`] || ''} disabled={busy} onChange={event => edit({ [`${protocol}_port`]: Number(event.target.value) })} />
      </div>
    </fieldset>
  )

  return (
    <Modal isOpen onClose={busy ? () => undefined : onClose} title={mailbox ? 'Postfach bearbeiten' : 'Postfach hinzufügen'} footer={(
      <>
        <button type="button" className="sp-btn sp-btn--secondary" disabled={busy} onClick={onClose}>Abbrechen</button>
        <button type="submit" form="mailbox-form" className="sp-btn sp-btn--primary" disabled={busy}>{busy ? 'Wird gespeichert…' : 'Speichern und testen'}</button>
      </>
    )}>
      <form id="mailbox-form" noValidate autoComplete="off" onSubmit={submit}>
        <Select id="mailbox-type" label="Art" options={types.map(value => ({ value, label: value === 'personal' ? 'Persönlich – nur für dich sichtbar' : `${MAILBOX_TYPE_LABELS[value]} – für alle in der Firma` }))} value={form.type} disabled={busy || types.length === 1} onChange={event => edit({ type: event.target.value as MailboxType })} />
        <Input id="mailbox-label" label="Bezeichnung" maxLength={200} placeholder="z. B. Büro" {...text('label')} />
        <div className="sp-grid">
          <Input id="mailbox-email" label="E-Mail-Adresse" type="email" {...text('email')} />
          <Input id="mailbox-sender" label="Absendername" maxLength={200} {...text('sender_name')} />
        </div>
        {server('imap', 'Posteingang')}
        {server('smtp', 'Postausgang')}
        <div className="sp-grid">
          <Input id="mailbox-username" label="Benutzername" autoComplete="off" helperText="Leer lassen, wenn er der E-Mail-Adresse entspricht." {...text('username')} />
          <Input id="mailbox-password" label="Passwort" type="password" autoComplete="new-password" value={form.password} disabled={busy}
            helperText={mailbox ? 'Leer lassen, um das gespeicherte Passwort zu behalten.' : 'Wird verschlüsselt gespeichert und nie wieder angezeigt.'} onChange={event => edit({ password: event.target.value })} />
        </div>
        <p className="form-helper">Viele Anbieter verlangen für den Zugriff ein eigenes App-Passwort. Postfächer, die nur eine Anmeldung per OAuth erlauben (etwa Microsoft 365), werden nicht unterstützt.</p>
        {(missing || error) && <p role="alert" className="form-error">{missing || error}</p>}
      </form>
    </Modal>
  )
}
