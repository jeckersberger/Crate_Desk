import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Select } from '../../../components/Form/Select'
import { TextArea } from '../../../components/Form/TextArea'
import { Modal } from '../../../components/Modal/Modal'
import { connectionKeys, federationConnections } from '../../../services/federationConnections'
import { wireError } from '../../../services/moduleWire'
import type { Partner } from '../../../types/federation'
import type { Connection, InvitationPreview } from '../../../types/federationConnection'
import { CheckNumber } from './CheckNumber'
import { ProfileGate } from './ProfileGate'

interface Props {
  /** Aktive Partnerfirmen ohne Verbindung. */
  free: Partner[]
  onClose: () => void
}

export function JoinDialog({ free, onClose }: Props) {
  return (
    <Modal isOpen onClose={onClose} title="Einladung einfügen">
      <ProfileGate onClose={onClose}>{() => <Join free={free} onClose={onClose} />}</ProfileGate>
    </Modal>
  )
}

const sameName = (a: string, b: string) => a.trim().toLocaleLowerCase('de') === b.trim().toLocaleLowerCase('de')

function Join({ free, onClose }: Props) {
  const client = useQueryClient()
  const [code, setCode] = useState('')
  const [selected, setSelected] = useState('')
  const [preview, setPreview] = useState<InvitationPreview | null>(null)
  const [connection, setConnection] = useState<Connection | null>(null)
  const look = useMutation({
    mutationFn: () => federationConnections.preview(code.trim()),
    onSuccess: found => { setPreview(found); setSelected(free.find(partner => sameName(partner.partner_name, found.name))?.id ?? '') },
  })
  const connect = useMutation({
    mutationFn: async () => {
      const id = await federationConnections.connect(code.trim(), selected || null)
      await client.invalidateQueries({ queryKey: ['federation'] })
      const all = await client.fetchQuery({ queryKey: connectionKeys.list, queryFn: federationConnections.list })
      const made = all.find(item => item.id === id)
      if (!made) throw new Error('Die Verbindung besteht, konnte aber nicht angezeigt werden. Bitte die Seite neu laden.')
      return made
    },
    onSuccess: setConnection,
  })
  const submit = (event: FormEvent) => { event.preventDefault(); if (code.trim()) look.mutate() }

  if (connection) {
    return (
      <div className="module-ui">
        <p role="status"><strong>Sie sind mit {connection.peer_name} verbunden.</strong> Es ist noch nichts freigegeben: Keine Seite sieht Daten der anderen.</p>
        <CheckNumber value={connection.check_code} large />
        <div className="module-actions"><button type="button" className="btn btn--primary" onClick={onClose}>Fertig</button></div>
      </div>
    )
  }
  if (preview) {
    return (
      <div className="module-ui">
        <p>Diese Einladung stammt von:</p>
        <dl className="module-facts">
          <div><dt>Firma</dt><dd>{preview.name}</dd></div>
          <div><dt>Adresse</dt><dd>{preview.address}</dd></div>
        </dl>
        <p className="module-hint">Haben Sie diese Einladung erwartet? Wenn nicht, brechen Sie ab. Beim Verbinden erfährt die andere Firma nur Ihren Firmennamen und Ihre Adresse.</p>
        {connect.error && <div className="module-alert" role="alert">{wireError(connect.error)}</div>}
        <Select label="Zu welcher Partnerfirma gehört sie?" value={selected} disabled={connect.isPending} onChange={event => setSelected(event.target.value)} options={[{ value: '', label: `„${preview.name}“ neu anlegen` }, ...free.map(partner => ({ value: partner.id, label: partner.partner_name }))]} />
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={connect.isPending} onClick={() => { connect.reset(); setPreview(null) }}>Zurück</button>
          <button type="button" className="btn btn--primary" disabled={connect.isPending} onClick={() => connect.mutate()}>{connect.isPending ? 'Wird verbunden…' : 'Verbinden'}</button>
        </div>
      </div>
    )
  }
  return (
    <form className="module-ui" onSubmit={submit}>
      <p>Fügen Sie den Code ein, den Sie von der anderen Firma bekommen haben. Sie sehen zuerst, von wem er stammt.</p>
      {look.error && <div className="module-alert" role="alert">{wireError(look.error)}</div>}
      <div className="partner-code"><TextArea label="Einladungscode" rows={5} maxLength={4000} autoComplete="off" spellCheck={false} value={code} onChange={event => setCode(event.target.value)} /></div>
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={!code.trim() || look.isPending}>{look.isPending ? 'Wird geprüft…' : 'Prüfen'}</button>
      </div>
    </form>
  )
}
