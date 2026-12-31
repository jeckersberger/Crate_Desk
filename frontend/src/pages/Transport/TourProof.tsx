import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { SignatureCanvas } from '../../components/SignatureCanvas/SignatureCanvas'
import { fromLocalInput, toLocalInput, transportApi, transportError } from '../../services/transport'
import type { DeliveryProof, Tour } from '../../types/transport'
import { formatDateTime } from './transportFormat'
import { Card, DetailRow, QueryNotice } from './transportViews'
import { useTransportMutation } from './useTransport'

interface DeliveryDialogProps { tour: Tour; km?: { km_start?: number; km_end?: number }; onClose: () => void; onSaved: () => void }

export function DeliveryDialog({ tour, km, onClose, onSaved }: DeliveryDialogProps) {
  const [recipient, setRecipient] = useState(''), [notes, setNotes] = useState('')
  const [time, setTime] = useState(() => toLocalInput(new Date().toISOString()))
  const [signature, setSignature] = useState('')
  // Das Zeichenfeld passt sich dem Handy an, damit die Unterschrift nicht verzerrt gespeichert wird.
  const [padWidth] = useState(() => Math.min(500, window.innerWidth - 110))
  const deliveredAt = fromLocalInput(time)
  const save = useTransportMutation(
    () => transportApi.recordDelivery(tour.id, { recipient_name: recipient, delivered_at: deliveredAt!, notes, signature, ...km }),
    'Liefernachweis gespeichert', onSaved,
  )
  return (
    <Modal isOpen title="Liefernachweis" size="lg" onClose={save.isPending ? () => undefined : onClose}>
      <form aria-label="Liefernachweis erfassen" onSubmit={event => { event.preventDefault(); if (recipient.trim() && deliveredAt && signature) save.mutate() }}>
        <div className="form-grid">
          <Input id="proof-recipient" label="Name des Empfängers *" required maxLength={255} autoComplete="off" value={recipient} onChange={event => setRecipient(event.target.value)} />
          <Input id="proof-time" label="Zeitpunkt der Übergabe *" type="datetime-local" required max={toLocalInput(new Date().toISOString())} value={time} onChange={event => setTime(event.target.value)} />
        </div>
        <TextArea id="proof-notes" label="Bemerkung (optional)" maxLength={2000} rows={2} value={notes} onChange={event => setNotes(event.target.value)} />
        {!signature ? <SignatureCanvas width={padWidth} onConfirm={setSignature} onCancel={onClose} /> : (
          <>
            <img className="signature-image" src={signature} alt="Unterschrift des Empfängers" />
            <p className="transport-hint">Nach dem Speichern kann der Liefernachweis nicht mehr geändert oder gelöscht werden.</p>
            {!!save.error && <p role="alert" className="transport-notice transport-notice--danger">{transportError(save.error)}</p>}
            <div className="action-buttons">
              <button type="submit" className="btn btn--primary" disabled={save.isPending || !recipient.trim() || !deliveredAt}>Liefernachweis speichern</button>
              <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={() => setSignature('')}>Neu unterschreiben</button>
              <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onClose}>Abbrechen</button>
            </div>
          </>
        )}
      </form>
    </Modal>
  )
}

export const useProof = (tour: Tour) =>
  useQuery({ queryKey: ['transport', 'proof', tour.id], queryFn: () => transportApi.getProof(tour.id), enabled: tour.has_delivery_proof })

export function ProofData({ proof }: { proof: DeliveryProof }) {
  return (
    <>
      <dl className="detail-card__content">
        <DetailRow label="Empfänger">{proof.recipient_name}</DetailRow>
        <DetailRow label="Übergeben">{formatDateTime(proof.delivered_at)}</DetailRow>
        {proof.notes && <DetailRow label="Bemerkung"><span className="transport-text">{proof.notes}</span></DetailRow>}
        <DetailRow label="Erfasst">{formatDateTime(proof.created_at)}{proof.recorded_by_email && ` · ${proof.recorded_by_email}`}</DetailRow>
      </dl>
      <img className="signature-image" src={proof.signature} alt={`Unterschrift von ${proof.recipient_name}`} />
    </>
  )
}

export function TourProof({ tour, canRun }: { tour: Tour; canRun: boolean }) {
  const [open, setOpen] = useState(false)
  const query = useProof(tour)
  if (!tour.has_delivery_proof && tour.status !== 'delivered' && tour.status !== 'completed') return null
  return (
    <Card title="Liefernachweis">
      <QueryNotice query={query} loading="Liefernachweis wird geladen…" />
      {query.data && <ProofData proof={query.data} />}
      {!tour.has_delivery_proof && <p className="transport-hint">Es ist kein Liefernachweis erfasst.</p>}
      {!tour.has_delivery_proof && canRun && <button type="button" className="btn btn--secondary" onClick={() => setOpen(true)}>Liefernachweis erfassen</button>}
      {open && <DeliveryDialog tour={tour} onClose={() => setOpen(false)} onSaved={() => setOpen(false)} />}
    </Card>
  )
}
