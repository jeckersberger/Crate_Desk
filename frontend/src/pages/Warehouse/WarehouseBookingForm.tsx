import { useRef, useState } from 'react'
import { stockConditions, type StockCondition } from '../../types/equipmentStock'
import { bucket } from '../../services/locationStock'
import { caseCanonical } from '../../types/flightcases'
import { assertCountSelection, type CountSelectionOwner } from '../../services/countEquipment'
import { pendingWarehouse } from '../../services/warehouseBookings'
import { parseWarehouseCommand, validateWarehouseStock, warehouseClass, type WarehouseCommand } from '../../services/warehouseBookingProof'
import { parseWarehouseDraft, readWarehouseLocal, saveWarehouseLocal, warehouseLock, type WarehouseCopy, type WarehouseDraft } from '../../services/warehouseBookingStorage'
import { rentalError } from '../../services/projectRental'

export function WarehouseBookingForm({ scope, copy, disabled, offline, submit }: { scope: CountSelectionOwner; copy: WarehouseCopy; disabled: boolean; offline: boolean; submit: (command: Omit<WarehouseCommand, 'operation_id' | 'expected_revision'>) => Promise<void> }) {
  const id = copy.equipment.id, slot = `draft:${id}`
  const [initial] = useState(() => readWarehouseLocal(scope, slot, parseWarehouseDraft))
  const [draft, setDraft] = useState<WarehouseDraft>(initial || { action: 'receive_stock', location: '', quantity: '', condition: 'good', reason: '', reference: '' })
  const saved = useRef(initial), current = useRef(draft), [error, setError] = useState(''), [saving, setSaving] = useState(0), [review, setReview] = useState<WarehouseCommand | null>(null)
  const disabledForm = disabled || !!error
  function change(patch: Partial<WarehouseDraft>) {
    const next = { ...current.current, ...patch }; current.current = next; setDraft(next); setReview(null); setSaving(n => n + 1)
    void warehouseLock(scope, id, async () => {
      if (pendingWarehouse(scope, id)) throw new Error('Ein anderes Fenster hat bereits einen Auftrag gespeichert. Seite neu laden.')
      const stored = readWarehouseLocal(scope, slot, parseWarehouseDraft)
      if (caseCanonical(stored) !== caseCanonical(saved.current)) throw new Error('Der Entwurf wurde in einem anderen Fenster geändert. Diese Eingabe wurde nicht gespeichert; Seite neu laden.')
      saveWarehouseLocal(scope, slot, next); saved.current = next
    }).catch(e => setError(rentalError(e))).finally(() => setSaving(n => n - 1))
  }
  function preview() {
    try {
      assertCountSelection(scope)
      if (draft.location === '') throw new Error('Ziel beziehungsweise Schadensort ausdrücklich auswählen.')
      const c = parseWarehouseCommand({ operation_id: crypto.randomUUID(), action: draft.action, expected_revision: copy.stock.stock_revision, location_id: draft.location === 'unassigned' ? null : draft.location, quantity: Number(draft.quantity), condition: draft.condition, reason: draft.reason.trim(), reference: draft.reference.trim() })
      validateWarehouseStock(copy.stock, c)
      const location = copy.locations.find(l => l.id === c.location_id)
      if (c.location_id && (!location || c.action === 'receive_stock' && !location.is_active)) throw new Error('Für Wareneingang einen aktiven, bekannten Lagerort auswählen.')
      setReview(c)
    } catch (e) { setError(rentalError(e)) }
  }
  const receiptClass = warehouseClass(draft.condition as StockCondition)
  const location = review?.location_id ?? null, available = bucket(copy.stock, location, 'available'), blocked = bucket(copy.stock, location, 'blocked')
  return <section className="countPanel" aria-label="Lagerbuchung erfassen"><h2>Buchung erfassen</h2>
    {error && <p role="alert">{error} <button onClick={() => { setError(''); setReview(null) }}>Eingabe prüfen</button></p>}
    <div className="countActions"><label>Buchungsart<select disabled={disabledForm} value={draft.action} onChange={e => change({ action: e.target.value as WarehouseDraft['action'], condition: e.target.value === 'block_stock' ? 'damaged' : 'good' })}><option value="receive_stock">Wareneingang</option><option value="block_stock">Schadenssperre</option></select></label>
      <label>{draft.action === 'receive_stock' ? 'Zielort' : 'Schadensort'}<select disabled={disabledForm} value={draft.location} onChange={e => change({ location: e.target.value })}><option value="">Bitte auswählen</option><option value="unassigned">Nicht zugeordnet</option>{copy.locations.map(l => <option key={l.id} value={l.id} disabled={draft.action === 'receive_stock' && !l.is_active}>{l.code}{l.is_active ? '' : ' (inaktiv)'}</option>)}</select></label>
      <label>Ortkennung<input disabled={disabledForm} placeholder="loc:UUID" onChange={e => { const value = e.target.value.trim(); if (value.startsWith('loc:') && copy.locations.some(l => l.id === value.slice(4))) { change({ location: value.slice(4) }); e.target.value = '' } }} /></label>
      <label>Menge<input disabled={disabledForm} type="number" min="1" max="2147483647" step="1" value={draft.quantity} onChange={e => change({ quantity: e.target.value })} /></label>
      <label>Zustand dieser Menge<select disabled={disabledForm} value={draft.condition} onChange={e => change({ condition: e.target.value })}>{Object.entries(stockConditions).filter(([key]) => draft.action !== 'block_stock' || ['damaged', 'decommissioned'].includes(key)).map(([key, text]) => <option value={key} key={key}>{text}</option>)}</select></label>
    </div>
    <p>{draft.action === 'block_stock' ? 'Vorhandene Menge am gewählten Ort sperren. Gesamtbestand, ausgegebene und transportierte Mengen bleiben unverändert.' : `Die eingehende Menge wird ${receiptClass === 'available' ? 'als verfügbar' : 'als gesperrt'} erfasst.`} Der Gesamtzustand des Artikels bleibt unverändert.</p>
    <label>Belegreferenz<input disabled={disabledForm} value={draft.reference} maxLength={200} onChange={e => change({ reference: e.target.value })} placeholder="Lieferschein oder Schadensmeldung (optional)" /></label>
    <label>Grund<textarea disabled={disabledForm} value={draft.reason} maxLength={2000} onChange={e => change({ reason: e.target.value })} /></label>
    <p>{saving ? 'Entwurf wird lokal gespeichert…' : 'Eingaben werden auf diesem Gerät für dieses Konto gespeichert.'}</p>
    {!review ? <button disabled={disabledForm || saving > 0} onClick={preview}>Buchung prüfen</button> : <div role="region" aria-label="Buchungsvorschau"><h3>{review.action === 'receive_stock' ? `Wareneingang: ${review.quantity} Stück bestätigen` : `Schadenssperre: ${review.quantity} Stück bestätigen`}</h3>
      <p>{copy.equipment.name} · {review.location_id ? copy.locations.find(l => l.id === review.location_id)?.code : 'Nicht zugeordnet'} · Bestandsrevision {review.expected_revision}</p>
      <table><thead><tr><th>Bestand</th><th>Vorher</th><th>Nachher</th></tr></thead><tbody>
        <tr><td>Gesamt</td><td>{copy.stock.quantity_total}</td><td>{copy.stock.quantity_total + (review.action === 'receive_stock' ? review.quantity : 0)}</td></tr>
        <tr><td>Verfügbar am Ort</td><td>{available}</td><td>{available + (review.action === 'block_stock' ? -review.quantity : warehouseClass(review.condition) === 'available' ? review.quantity : 0)}</td></tr>
        <tr><td>Gesperrt am Ort</td><td>{blocked}</td><td>{blocked + (warehouseClass(review.condition) === 'blocked' ? review.quantity : 0)}</td></tr>
      </tbody></table><p>Vorschau auf Basis des geladenen Bestands. Reservierungen können die nutzbare Menge einschränken.</p>
      {offline && <p>Offline: Der genaue Auftrag wird gespeichert. Die Bestätigung erfolgt erst durch den Server.</p>}
      <button disabled={disabledForm || saving > 0} onClick={async () => { if (review.expected_revision !== copy.stock.stock_revision) { setError('Bestand hat sich geändert. Vorschau erneut prüfen.'); setReview(null); return } const { operation_id: _operation, expected_revision: _revision, ...fields } = review; void _operation; void _revision; await submit(fields); setReview(null) }}>Verbindlich buchen</button> <button disabled={disabled} onClick={() => setReview(null)}>Zurück zur Eingabe</button>
    </div>}
  </section>
}
