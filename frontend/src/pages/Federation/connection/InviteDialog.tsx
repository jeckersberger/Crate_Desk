import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Select } from '../../../components/Form/Select'
import { TextArea } from '../../../components/Form/TextArea'
import { Modal } from '../../../components/Modal/Modal'
import { connectionKeys, federationConnections } from '../../../services/federationConnections'
import { formatDateTime, wireError } from '../../../services/moduleWire'
import type { Partner } from '../../../types/federation'
import type { NewInvitation, OwnProfile } from '../../../types/federationConnection'
import { toast } from '../../../utils/toasts'
import { OwnProfileForm } from './OwnProfileForm'
import { ProfileGate } from './ProfileGate'

interface Props {
  /** Aktive Partnerfirmen ohne Verbindung. */
  free: Partner[]
  partnerId: string
  onJoin: () => void
  onClose: () => void
}

export function InviteDialog({ free, partnerId, onJoin, onClose }: Props) {
  return (
    <Modal isOpen onClose={onClose} title="Partner einladen">
      <ProfileGate onClose={onClose}>{profile => <Invite profile={profile} free={free} partnerId={partnerId} onJoin={onJoin} onClose={onClose} />}</ProfileGate>
    </Modal>
  )
}

function Invite({ profile, free, partnerId, onJoin, onClose }: Props & { profile: OwnProfile }) {
  const client = useQueryClient()
  const [selected, setSelected] = useState(partnerId)
  const [editing, setEditing] = useState(false)
  const [invitation, setInvitation] = useState<NewInvitation | null>(null)
  const create = useMutation({
    mutationFn: () => federationConnections.invite(selected || null),
    onSuccess: async created => { setInvitation(created); await client.invalidateQueries({ queryKey: connectionKeys.invitations }) },
  })
  if (invitation) return <Code invitation={invitation} onClose={onClose} />
  if (editing) return <OwnProfileForm profile={profile} submitLabel="Weiter" onCancel={() => setEditing(false)} onSaved={() => setEditing(false)} />
  if (!profile.address) {
    return (
      <div className="module-ui">
        <p><strong>Einladen kann nur ein CrateDesk, das von außen erreichbar ist.</strong> Für Ihres ist keine solche Adresse eingetragen.</p>
        <p>Bitten Sie die andere Firma, Sie einzuladen, und fügen Sie deren Code hier ein. Danach arbeiten beide Seiten gleich gut zusammen.</p>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={() => setEditing(true)}>Adresse eintragen</button>
          <button type="button" className="btn btn--primary" onClick={onJoin}>Einladung einfügen</button>
        </div>
      </div>
    )
  }
  return (
    <div className="module-ui">
      <p>CrateDesk erzeugt einen Code. Die andere Firma fügt ihn in ihrem CrateDesk ein, dann sind beide verbunden.</p>
      {create.error && <div className="module-alert" role="alert">{wireError(create.error)}</div>}
      <Select label="Wen möchten Sie einladen?" value={selected} onChange={event => setSelected(event.target.value)} options={[{ value: '', label: 'Neue Partnerfirma' }, ...free.map(partner => ({ value: partner.id, label: partner.partner_name }))]} />
      {!selected && <p className="module-hint">Die Partnerfirma wird beim Verbinden angelegt.</p>}
      <p className="module-hint">Der Partner sieht Sie als „{profile.name}“ unter {profile.address}. <button type="button" className="btn btn--secondary btn--sm" onClick={() => setEditing(true)}>Ändern</button></p>
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button>
        <button type="button" className="btn btn--primary" disabled={create.isPending} onClick={() => create.mutate()}>{create.isPending ? 'Wird erzeugt…' : 'Code erzeugen'}</button>
      </div>
    </div>
  )
}

function Code({ invitation, onClose }: { invitation: NewInvitation; onClose: () => void }) {
  const copy = async () => {
    try { await navigator.clipboard.writeText(invitation.code); toast.success('Code kopiert') } catch { toast.info('Bitte den angezeigten Code von Hand kopieren') }
  }
  return (
    <div className="module-ui">
      <p>Schicken Sie diesen Code direkt an Ihre Ansprechperson{invitation.partner_name && <> bei <strong>{invitation.partner_name}</strong></>}. Er gilt einmal und bis {formatDateTime(invitation.expires_at)}.</p>
      <div className="partner-code"><TextArea label="Einladungscode" readOnly rows={5} value={invitation.code} onFocus={event => event.target.select()} /></div>
      <p className="module-hint">Der Code wird nur jetzt angezeigt. Wer ihn hat, kann sich verbinden: nicht öffentlich teilen. Sobald die andere Firma ihn eingefügt hat, erscheint die Verbindung in Ihrer Liste. Vergleichen Sie dann am Telefon die Prüfzahl.</p>
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onClose}>Schließen</button>
        <button type="button" className="btn btn--primary" onClick={() => void copy()}>Code kopieren</button>
      </div>
    </div>
  )
}
