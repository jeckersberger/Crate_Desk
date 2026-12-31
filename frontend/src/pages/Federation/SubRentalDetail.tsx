import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import ErrorState from '../../components/ErrorState/ErrorState'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { SkeletonText } from '../../components/Skeleton/SkeletonLoader'
import { StatusBadge } from '../../components/StatusBadge/StatusBadge'
import { canManageStock } from '../../services/equipmentStock'
import { federationService, formatPrice, isClosed, isOverdue } from '../../services/federation'
import { requestMailLink } from '../../services/outgoingMail'
import { formatDateTime, isConflict, wireError } from '../../services/moduleWire'
import { useAuthStore } from '../../stores/authStore'
import { subRentalStatusLabels, type SubRental, type SubRentalStatus } from '../../types/federation'
import { toast } from '../../utils/toasts'
import { rentalPeriod } from './rentalPeriod'
import { SubRentalForm } from './SubRentalForm'

// Entspricht den im Dienst erlaubten Übergängen.
const nextSteps: Record<SubRentalStatus, { status: SubRentalStatus; label: string; style: 'primary' | 'secondary' | 'danger' }[]> = {
  pending: [
    { status: 'approved', label: 'Als bestätigt markieren', style: 'primary' },
    { status: 'rejected', label: 'Partner hat abgesagt', style: 'secondary' },
    { status: 'canceled', label: 'Stornieren', style: 'danger' },
  ],
  approved: [
    { status: 'received', label: 'Material erhalten', style: 'primary' },
    { status: 'canceled', label: 'Stornieren', style: 'danger' },
  ],
  received: [{ status: 'returned', label: 'Material zurückgegeben', style: 'primary' }],
  returned: [], rejected: [], canceled: [],
}

export function SubRentalDetail({ id, onClose }: { id: string; onClose: () => void }) {
  const client = useQueryClient()
  const canManage = canManageStock(useAuthStore(state => state.token))
  const detail = useQuery({ queryKey: ['federation', 'rental', id], queryFn: () => federationService.subRental(id) })
  const partners = useQuery({ queryKey: ['federation', 'partners'], queryFn: federationService.partners })
  const [note, setNote] = useState('')
  const [editing, setEditing] = useState(false)
  const [problem, setProblem] = useState('')
  const change = useMutation({
    mutationFn: ({ rental, status }: { rental: SubRental; status: SubRentalStatus }) => federationService.changeStatus(rental, status, note),
    onMutate: () => setProblem(''),
    onSuccess: async saved => {
      setNote('')
      toast.success(`Zumietung: ${subRentalStatusLabels[saved.status]}`, saved.item_description)
      await client.invalidateQueries({ queryKey: ['federation'] })
    },
    onError: async error => {
      setProblem(wireError(error))
      if (isConflict(error)) await client.invalidateQueries({ queryKey: ['federation'] })
    },
  })

  const rental = detail.data
  if (rental && editing) return <SubRentalForm rental={rental} onClose={() => setEditing(false)} onSaved={() => { setEditing(false); setProblem('') }} />
  const partner = partners.data?.find(item => item.id === rental?.partner_id)
  return (
    <Modal isOpen onClose={change.isPending ? () => undefined : onClose} title="Zumietung" size="lg">
      <div className="module-ui">
        {detail.isPending && <SkeletonText lines={6} />}
        {detail.error && <ErrorState compact title="Zumietung konnte nicht geladen werden" description={wireError(detail.error)} onRetry={() => void detail.refetch()} />}
        {rental && <>
          <div className="module-head">
            <h2>{rental.quantity} × {rental.item_description || 'Material ohne Bezeichnung'}</h2>
            <StatusBadge status={rental.status} label={subRentalStatusLabels[rental.status]} />
          </div>
          {isOverdue(rental) && <div className="module-alert">Die Rückgabe an die Partnerfirma ist überfällig.</div>}
          <dl className="module-facts">
            <div><dt>Partnerfirma</dt><dd>{rental.partner_name || 'Nicht zugeordnet'}</dd></div>
            {partner?.contact_name && <div><dt>Ansprechpartner</dt><dd>{partner.contact_name}</dd></div>}
            {partner?.phone && <div><dt>Telefon</dt><dd>{partner.phone}</dd></div>}
            <div><dt>Zeitraum</dt><dd>{rentalPeriod(rental)}</dd></div>
            <div><dt>Gesamtpreis netto</dt><dd>{formatPrice(rental.total_cost)}</dd></div>
            <div><dt>Projekt</dt><dd>{rental.project_name || 'Kein Projekt'}</dd></div>
            {rental.notes && <div><dt>Notizen</dt><dd className="module-text">{rental.notes}</dd></div>}
          </dl>
          {canManage && !isClosed(rental.status) && <>
            {problem && <div className="module-alert" role="alert">{problem}</div>}
            {rental.status === 'pending' && <p className="module-hint">
              CrateDesk sendet die Anfrage nicht selbst. Fragen Sie den Partner per Telefon oder E-Mail an und halten Sie die Antwort hier fest.
              {rental.total_cost === null && ' Zum Bestätigen muss ein Preis eingetragen sein.'}
            </p>}
            {rental.status === 'approved' && <p className="module-hint">Zugemietetes Material wird nicht in den eigenen Bestand gebucht.</p>}
            <TextArea id="rental-note" label="Bemerkung zum nächsten Schritt" rows={2} maxLength={5000} value={note} onChange={event => setNote(event.target.value)} />
            <div className="module-actions">
              {rental.status === 'pending' && partner?.email && <a className="btn btn--secondary" href={requestMailLink(rental, partner, rentalPeriod(rental))}>E-Mail-Entwurf öffnen</a>}
              <button type="button" className="btn btn--secondary" disabled={change.isPending} onClick={() => setEditing(true)}>Bearbeiten</button>
              {nextSteps[rental.status].map(step => (
                <button key={step.status} type="button" className={`btn btn--${step.style}`} onClick={() => change.mutate({ rental, status: step.status })}
                  disabled={change.isPending || (step.status === 'approved' && rental.total_cost === null)}>{step.label}</button>
              ))}
            </div>
          </>}
          <h2>Verlauf</h2>
          {rental.events.length === 0 && <p className="module-hint">Für diese ältere Zumietung gibt es keinen Verlauf.</p>}
          <ol className="module-history" aria-label="Verlauf">
            {rental.events.map(event => (
              <li key={event.id}>
                <strong>{event.from_status ? subRentalStatusLabels[event.to_status] : 'Angelegt'}</strong>
                {event.note && <p className="module-text">{event.note}</p>}
                <span>{formatDateTime(event.created_at)}{event.actor_name && ` · ${event.actor_name}`}</span>
              </li>
            ))}
          </ol>
        </>}
      </div>
    </Modal>
  )
}
