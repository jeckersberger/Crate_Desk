import { useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useAuthStore } from '../../stores/authStore'
import { canManageRfid, equipmentRfid, normalizeRfidTag } from '../../services/equipmentRfid'
import type { EquipmentRfidSnapshot } from '../../types/equipmentRfid'
import { rentalError } from '../../services/projectRental'
import { Modal } from '../../components/Modal/Modal'
import { Input } from '../../components/Form/Input'

type Action = 'bind' | 'unbind'

export function EquipmentRfidPanel({ equipmentId, equipmentName }: { equipmentId: string; equipmentName: string }) {
  const session = useAuthStore(state => state.sessionId)
  return <RfidContent key={`${session}:${equipmentId}`} equipmentId={equipmentId} equipmentName={equipmentName} session={session} />
}

function RfidContent({ equipmentId, equipmentName, session }: { equipmentId: string; equipmentName: string; session: string }) {
  const token = useAuthStore(state => state.token)
  const manager = canManageRfid(token)
  const queryClient = useQueryClient()
  const data = useQuery({ queryKey: ['equipment-rfid', session, equipmentId], queryFn: () => equipmentRfid.snapshot(equipmentId), retry: false })
  const [action, setAction] = useState<Action | null>(null)
  const [selected, setSelected] = useState<EquipmentRfidSnapshot | null>(null)
  const [tag, setTag] = useState('')
  const [reason, setReason] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const [error, setError] = useState('')
  const [success, setSuccess] = useState('')
  const [busy, setBusy] = useState(false)
  const [refreshFailed, setRefreshFailed] = useState(false)
  const lock = useRef(false)
  let pending = false
  let storageError = ''
  try { pending = !!equipmentRfid.pending(equipmentId) } catch (failure) { storageError = rentalError(failure) }
  const current = data.data
  const disabled = busy || pending || !!storageError || data.isFetching || !!data.error || refreshFailed
  let canonicalTag = ''
  let tagError = ''
  if (action === 'bind') {
    try { canonicalTag = normalizeRfidTag(tag) } catch (failure) { tagError = rentalError(failure) }
  }
  const changedSinceOpen = !!current && !!selected && (current.rfid_revision !== selected.rfid_revision || current.rfid_tag !== selected.rfid_tag)
  const unchanged = action === 'bind' && canonicalTag === selected?.rfid_tag
  const canSubmit = !!selected && !disabled && !changedSinceOpen && !!action && !!reason.trim() && new TextEncoder().encode(reason.trim()).length <= 2000 &&
    confirmed && (action === 'unbind' ? selected.rfid_tag !== null : !!canonicalTag && !unchanged)

  function close() {
    if (busy) return
    setAction(null); setSelected(null); setTag(''); setReason(''); setConfirmed(false)
  }
  function open(next: Action) {
    if (disabled || !manager || !current) return
    setError(''); setSuccess(''); setTag(''); setReason(''); setConfirmed(false); setSelected({ ...current }); setAction(next)
  }
  async function refresh() {
    const result = await data.refetch()
    setRefreshFailed(!!result.error)
    if (result.error) throw result.error
  }
  async function run(write: () => Promise<void>) {
    if (lock.current) return
    lock.current = true; setBusy(true); setError(''); setSuccess('')
    try {
      await write()
      // An idempotent replay may return an old receipt. Only a fresh GET is current.
      setRefreshFailed(true)
      await refresh()
      await queryClient.invalidateQueries({ queryKey: ['equipment', equipmentId] })
      setAction(null); setSelected(null); setTag(''); setReason(''); setConfirmed(false)
      setSuccess('RFID-Änderung bestätigt. Die aktuelle Zuordnung wurde neu geladen.')
    } catch (failure) {
      setRefreshFailed(true)
      setError(rentalError(failure))
      // Expose the saved retry and reload controls; a modal must not cover them.
      setAction(null); setSelected(null)
    } finally { lock.current = false; setBusy(false) }
  }
  function submit() {
    if (!canSubmit || !selected || !action) return
    const before = selected
    const why = reason.trim()
    void run(() => action === 'bind' ? equipmentRfid.bind(before, canonicalTag, why) : equipmentRfid.unbind(before, why))
  }

  return <section className="detail-card" style={{ marginTop: 'var(--spacing-4)' }} aria-label="RFID-Zuordnung">
    <div className="detail-card__content">
      <h2 className="detail-card__title">RFID-Zuordnung</h2>
      {(error || storageError) && <p role="alert">{error || storageError}</p>}
      {success && <p role="status">{success}</p>}
      {(data.error || refreshFailed) && <p role="alert">Die aktuelle RFID-Zuordnung muss vor weiteren Änderungen erfolgreich neu geladen werden.</p>}
      {data.isLoading && <p>RFID-Zuordnung wird geladen…</p>}
      {current && <p>Aktueller RFID-Tag: <strong style={{ fontFamily: 'monospace' }}>{current.rfid_tag || 'Keiner'}</strong></p>}
      <button type="button" className="btn btn--secondary btn--sm" style={{ alignSelf: 'flex-start' }} disabled={busy || data.isFetching} onClick={() => void refresh().catch(failure => setError(rentalError(failure)))}>RFID neu laden</button>
      {pending && <div role="alert"><p>Eine RFID-Änderung ist unbestätigt. Der gespeicherte Befehl bleibt für die Wiederholung unverändert.</p>
        {manager && <button type="button" className="btn btn--secondary btn--sm" disabled={busy} onClick={() => void run(() => equipmentRfid.retry(equipmentId))}>RFID-Änderung erneut senden</button>}</div>}
      {current && (manager ? <div style={{ display: 'flex', gap: 'var(--spacing-2)', flexWrap: 'wrap', marginTop: 'var(--spacing-3)' }}>
        <button type="button" className="btn btn--secondary btn--sm" disabled={disabled} onClick={() => open('bind')}>{current.rfid_tag ? 'RFID ersetzen' : 'RFID binden'}</button>
        {current.rfid_tag && <button type="button" className="btn btn--secondary btn--sm" disabled={disabled} onClick={() => open('unbind')}>RFID lösen</button>}
      </div> : <p>RFID-Änderungen können Administratoren und Manager bestätigen.</p>)}
    </div>
    <Modal isOpen={!!action} onClose={close} title={action === 'unbind' ? 'RFID-Tag lösen' : selected?.rfid_tag ? 'RFID-Tag ersetzen' : 'RFID-Tag binden'} size="sm"
      footer={<div style={{ display: 'flex', gap: 'var(--spacing-3)' }}>
        <button type="button" className="btn btn--secondary" onClick={close} disabled={busy}>Abbrechen</button>
        <button type="button" className="btn btn--primary" disabled={!canSubmit} onClick={submit}>{busy ? 'Wird geprüft…' : 'RFID-Änderung bestätigen'}</button>
      </div>}>
      <p><strong>Gerät:</strong> {equipmentName} <small>({equipmentId})</small></p>
      <p><strong>Bisheriger RFID-Tag:</strong> <code>{selected?.rfid_tag || 'Keiner'}</code></p>
      {changedSinceOpen && <p role="alert">Die RFID-Zuordnung hat sich seit dem Öffnen geändert. Bitte den Dialog schließen und erneut öffnen.</p>}
      {action === 'bind' && <><Input label="Neuer EPC (Hex)" value={tag} onChange={event => { setTag(event.target.value); setConfirmed(false) }} placeholder="z.B. E28011606000020…" />
        {tag && tagError && <p role="alert">{tagError}</p>}
        {unchanged && <p role="alert">Dieser RFID-Tag ist bereits zugeordnet.</p>}
        {canonicalTag && <p><strong>Zu bindender EPC:</strong> <code>{canonicalTag}</code></p>}</>}
      <Input label="Grund der RFID-Änderung" value={reason} onChange={event => { setReason(event.target.value); setConfirmed(false) }} placeholder="z.B. neues RFID-Etikett angebracht" />
      <label style={{ display: 'flex', gap: 'var(--spacing-2)', alignItems: 'flex-start', marginTop: 'var(--spacing-3)' }}>
        <input type="checkbox" style={{ width: 16, height: 16, padding: 0, flex: '0 0 16px', marginTop: 4 }} checked={confirmed} onChange={event => setConfirmed(event.target.checked)} />
        <span>Ich bestätige die RFID-Änderung für {equipmentName} ({equipmentId}){action === 'bind' ? ` auf EPC ${canonicalTag || '—'}` : ` und das Lösen von EPC ${selected?.rfid_tag || '—'}`}.</span>
      </label>
    </Modal>
  </section>
}
