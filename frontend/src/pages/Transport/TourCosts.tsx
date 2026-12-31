import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { euroToCents, transportApi } from '../../services/transport'
import { COST_TYPE_LABELS, type CostType, type Tour, type TourCost } from '../../types/transport'
import { formatCents } from './transportFormat'
import { Card, QueryNotice } from './transportViews'
import { useTransportMutation } from './useTransport'

function CostForm({ tourId }: { tourId: string }) {
  const [type, setType] = useState<CostType>('fuel'), [amount, setAmount] = useState(''), [notes, setNotes] = useState('')
  const add = useTransportMutation(
    async () => transportApi.addCost(tourId, { cost_type: type, amount_cents: euroToCents(amount), notes }),
    'Kosten erfasst', () => { setAmount(''); setNotes('') },
  )
  return (
    <form aria-label="Kosten erfassen" onSubmit={event => { event.preventDefault(); add.mutate() }}>
      <Select id="cost-type" label="Kostenart" value={type} onChange={event => setType(event.target.value as CostType)}
        options={Object.entries(COST_TYPE_LABELS).map(([value, label]) => ({ value, label }))} />
      <Input id="cost-amount" label="Betrag (€)" required inputMode="decimal" pattern="\d+([.,]\d{1,2})?" title="Betrag mit höchstens zwei Nachkommastellen, zum Beispiel 84,50"
        value={amount} onChange={event => setAmount(event.target.value)} />
      <Input id="cost-notes" label="Bemerkung" maxLength={2000} value={notes} onChange={event => setNotes(event.target.value)} />
      <button type="submit" className="btn btn--secondary" disabled={add.isPending}>Kosten hinzufügen</button>
    </form>
  )
}

export function TourCosts({ tour, canManage }: { tour: Tour; canManage: boolean }) {
  const [removing, setRemoving] = useState<TourCost | null>(null)
  const costs = useQuery({ queryKey: ['transport', 'costs', tour.id], queryFn: () => transportApi.listCosts(tour.id) })
  const remove = useTransportMutation((costId: string) => transportApi.removeCost(tour.id, costId), 'Kosten entfernt')
  return (
    <Card title="Eigene Kosten">
      <p className="transport-hint">Nur intern: Was die Fahrt Sie selbst kostet. Erscheint nicht auf Angebot oder Rechnung.</p>
      <QueryNotice query={costs} loading="Kosten werden geladen…" />
      {costs.data && !costs.data.length && <p className="transport-hint">Es sind noch keine Kosten erfasst.</p>}
      {!!costs.data?.length && (
        <>
          <ul className="equipment-list" aria-label="Erfasste Kosten">
            {costs.data.map(cost => (
              <li key={cost.id} className="equipment-item">
                <div><strong>{COST_TYPE_LABELS[cost.cost_type]}: {formatCents(cost.amount_cents)}</strong>{cost.notes && <div className="transport-hint">{cost.notes}</div>}</div>
                {canManage && <button type="button" className="btn btn--sm btn--secondary" aria-label={`${COST_TYPE_LABELS[cost.cost_type]} ${formatCents(cost.amount_cents)} entfernen`} onClick={() => setRemoving(cost)}>Entfernen</button>}
              </li>
            ))}
          </ul>
          <p><strong>Gesamt: {formatCents(tour.total_cost_cents)}</strong></p>
        </>
      )}
      {canManage && <CostForm tourId={tour.id} />}
      <ConfirmationDialog isOpen={!!removing} title="Kosten entfernen" confirmLabel="Entfernen" danger onClose={() => setRemoving(null)}
        onConfirm={() => { if (removing) remove.mutate(removing.id); setRemoving(null) }}>
        {removing && `${COST_TYPE_LABELS[removing.cost_type]} über ${formatCents(removing.amount_cents)} wird gelöscht.`}
      </ConfirmationDialog>
    </Card>
  )
}
