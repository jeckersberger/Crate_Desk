import { useState } from 'react'
import { StockLocationSelect } from '../../Warehouse/StockLocationSelect'
import { packingStatus, packingSource } from '../../../services/packingTypes'
import { projectPacking, type PackItem, type PackingEquipment } from '../../../services/projectPacking'
import type { DamagedReturn } from '../../../services/damagedReturns'
import type { ProjectAllocation } from '../../../services/projectRental'

export function PackingItemCard({ item, equipment, projectId, allocations, disabled, run }: {
  item: PackItem; equipment?: PackingEquipment; projectId: string; allocations: ProjectAllocation[]; disabled: boolean
  run: (operation: () => Promise<DamagedReturn | null | void>) => Promise<boolean>
}) {
  const [packed, setPacked] = useState(item.quantity_packed)
  const [quantity, setQuantity] = useState(1)
  const [action, setAction] = useState<'checkout' | 'checkin'>('checkout')
  const [disposition, setDisposition] = useState<'serviceable' | 'damaged'>('serviceable')
  const [notes, setNotes] = useState('')
  const [location, setLocation] = useState('')
  const [allocationId, setAllocationId] = useState('')
  const maximum = action === 'checkout' ? item.quantity_packed - item.quantity_checked_out : item.outstanding + item.quantity_consumed
  const usedUp = item.quantity_consumed > 0
  const ended = ['removed', 'cancelled'].includes(item.status)
  return <article className="packingPosition" aria-label={`Packposition ${equipment?.name || item.equipment_id}`}>
    <h4>{equipment?.name || item.equipment_id}</h4>
    <p>Barcode: {equipment?.barcode || 'Nicht hinterlegt'} · {equipment?.location || 'Lagerort wird geladen'}</p>
    <p>Status: <strong>{usedUp && item.status === 'returned' ? 'Verbraucht' : packingStatus(item.status)}</strong> · {packingSource(item.source_kind)}</p>
    <dl className="packingCounters">
      <div><dt>Geplant</dt><dd>{item.quantity_planned}</dd></div><div><dt>Vorbereitet</dt><dd>{item.quantity_packed}</dd></div>
      <div><dt>Ausgegeben</dt><dd>{item.quantity_checked_out}</dd></div><div><dt>Zurück OK</dt><dd>{item.quantity_returned - item.quantity_consumed}</dd></div>
      {usedUp && <div><dt>Verbraucht</dt><dd>{item.quantity_consumed}</dd></div>}
      <div><dt>Beschädigt zurück</dt><dd>{item.quantity_damaged}</dd></div><div><dt>Ausstehend</dt><dd>{item.outstanding}</dd></div>
    </dl>
    {item.reconciliation_required ? <fieldset disabled={disabled}>
      <legend>Abgleich erforderlich</legend>
      <p>Die angezeigten Altbestandswerte bestätigen keine Bestandsbewegung. Bitte die passende Zuweisung ausdrücklich abgleichen.</p>
      <label>Passende Zuweisung <select aria-label="Passende Zuweisung" value={allocationId} onChange={event => setAllocationId(event.target.value)}>
        <option value="">Bitte auswählen</option>
        {allocations.filter(row => row.equipment_id === item.equipment_id && row.status !== 'released').map(row =>
          <option key={row.id} value={row.id}>{packingSource(row.source_kind)} · {row.quantity} Stück · {row.id.slice(0, 8)}</option>)}
      </select></label>
      <button className="btn btn--primary" disabled={!allocationId} onClick={() => {
        const allocation = allocations.find(row => row.id === allocationId)
        if (allocation) void run(() => projectPacking.bind(projectId, item.packlist_id, allocation, item))
      }}>Mit Zuweisung abgleichen</button>
    </fieldset> : !ended && <details className="packingEdit"><summary>Packen und Bewegungen bearbeiten</summary>
      <form onSubmit={event => { event.preventDefault(); void run(() => projectPacking.packed(projectId, item, packed)) }}>
        <fieldset disabled={disabled}>
          <legend>Packmenge bestätigen</legend>
          <label>Gepackte Gesamtmenge <input type="number" required min={item.quantity_checked_out} max={item.quantity_planned} step={1}
            value={Number.isNaN(packed) ? '' : packed} onChange={event => setPacked(event.target.value === '' ? NaN : Number(event.target.value))} /></label>
          <button className="btn btn--primary" disabled={!Number.isSafeInteger(packed) || packed < item.quantity_checked_out || packed > item.quantity_planned}>Packmenge speichern</button>
          {item.quantity_checked_out === 0 && item.quantity_packed === 0 && <button className="btn btn--secondary" type="button"
            onClick={() => void run(() => projectPacking.remove(projectId, item))}>Position entfernen</button>}
        </fieldset>
      </form>
      <form onSubmit={event => { event.preventDefault(); void run(() => projectPacking.move(projectId, item, action, quantity, disposition, notes, location === 'unassigned' ? null : location)) }}>
        <fieldset disabled={disabled}>
          <legend>Physische Bewegung buchen</legend>
          <label>Bewegungsart <select aria-label="Bewegungsart" value={action} onChange={event => { setAction(event.target.value === 'checkin' ? 'checkin' : 'checkout'); setQuantity(1); setLocation('') }}>
            <option value="checkout">Ausgabe</option><option value="checkin">{usedUp ? 'Rest zurücklegen' : 'Rücknahme'}</option>
          </select></label>
          <label>Bewegungsmenge <input required type="number" min={1} max={maximum} step={1} value={Number.isNaN(quantity) ? '' : quantity}
            onChange={event => setQuantity(event.target.value === '' ? NaN : Number(event.target.value))} /></label>
          <StockLocationSelect equipmentId={item.equipment_id} kind={action} value={location} onChange={setLocation} />
          {action === 'checkin' && <label>Rückgabezustand <select aria-label="Rückgabezustand" value={disposition}
            onChange={event => setDisposition(event.target.value === 'damaged' ? 'damaged' : 'serviceable')}>
            <option value="serviceable">OK – wieder verfügbar</option><option value="damaged">Beschädigt – gesperrt</option>
          </select></label>}
          <label>Buchungsnotiz <input value={notes} onChange={event => setNotes(event.target.value)} /></label>
          <p>{action === 'checkout' ? `${maximum} Stück können jetzt ausgegeben werden.` : `${maximum} Stück können jetzt zurückgenommen werden.`}</p>
          <button className="btn btn--primary" disabled={!location || !Number.isSafeInteger(quantity) || quantity < 1 || quantity > maximum}>
            {action === 'checkout' ? 'Ausgabe buchen' : usedUp ? 'Rest zurücklegen' : 'Rücknahme buchen'}
          </button>
        </fieldset>
      </form>
    </details>}
  </article>
}
