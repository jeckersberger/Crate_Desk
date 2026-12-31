import { useState } from 'react'
import { StockLocationSelect } from '../Warehouse/StockLocationSelect'
import { equipmentStock } from '../../services/equipmentStock'
import { stockConditions, conditionValid, serviceState, type EquipmentStock, type ServiceState } from '../../types/equipmentStock'

export function EquipmentStockForm({ stock, disabled, run }: { stock: EquipmentStock; disabled: boolean; run: (action: () => Promise<void>) => Promise<boolean> }) {
  const [action, setAction] = useState('reconcile')
  const [source, setSource] = useState('')
  const [available, setAvailable] = useState('')
  const [blocked, setBlocked] = useState('')
  const [quantity, setQuantity] = useState('1')
  const [condition, setCondition] = useState(conditionValid(stock.condition) ? stock.condition : '')
  const [state, setState] = useState<ServiceState>(serviceState(stock))
  const [reason, setReason] = useState('')
  const [confirmed, setConfirmed] = useState(false)
  const validCount = (value: string) => /^\d+$/.test(value) && Number.isSafeInteger(Number(value))
  const total = Number(available) + Number(blocked) + stock.quantity_outstanding + stock.quantity_in_transit
  const valid = action === 'reconcile' ? validCount(available) && validCount(blocked) && Number.isSafeInteger(total) && confirmed && conditionValid(condition) :
    validCount(quantity) && Number(quantity) > 0 && Number(quantity) <= stock.quantity_blocked
  const releasable = stock.is_active && ['operational', 'good', 'fair'].includes(stock.condition) && serviceState(stock) === 'ready' && !stock.reconciliation_required
  return <details className="stockEditor"><summary>Bestand prüfen / nach Reparatur freigeben</summary>
    <form onSubmit={event => {
      event.preventDefault()
      if (!valid || !reason.trim() || !conditionValid(condition)) return
      void run(() => action === 'reconcile' ? equipmentStock.reconcile(stock, { quantity_total: total, quantity_available: Number(available), quantity_blocked: Number(blocked), condition, service_state: state, reason }) : equipmentStock.release(stock, Number(quantity), reason, source && source !== 'unassigned' ? source : undefined))
    }}><fieldset disabled={disabled}>
      <label>Bestandsaktion <select value={action} onChange={event => { setAction(event.target.value); setConfirmed(false) }}>
        <option value="reconcile">Bestand prüfen/korrigieren</option><option value="release" disabled={!releasable}>Nach Reparatur freigeben</option>
      </select></label>
      {action === 'reconcile' ? <>
        <label>Gezählt verfügbar <input type="number" min={0} step={1} required value={available} onChange={event => { setAvailable(event.target.value); setConfirmed(false) }} /></label>
        <label>Gezählt gesperrt <input type="number" min={0} step={1} required value={blocked} onChange={event => { setBlocked(event.target.value); setConfirmed(false) }} /></label>
        <label>Geprüfter Gesamtzustand <select value={condition} onChange={event => { setCondition(event.target.value); setConfirmed(false) }}>
          <option value="" disabled>Zustand ausdrücklich auswählen</option>
          {Object.entries(stockConditions).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
        </select></label>
        <label>Einsatzstatus <select value={state} onChange={event => { setState(event.target.value as ServiceState); setConfirmed(false) }}>
          <option value="ready">Bereit</option><option value="maintenance">In Wartung</option><option value="retired">Ausgemustert</option>
        </select></label>
        <p className="stockWide">{stock.quantity_outstanding} ausgegeben und {stock.quantity_in_transit} im Transport bleiben unverändert. Neuer Gesamtbestand: <strong>{validCount(available) && validCount(blocked) ? total : '–'}</strong>. Reservierungen und vorbereitete Mengen werden beim Speichern geprüft. Lagerortzuordnungen bleiben erhalten; die Zählung darf ihre Summe nicht unterschreiten.</p>
        <label className="stockCheck stockWide"><input type="checkbox" checked={confirmed} onChange={event => setConfirmed(event.target.checked)} />Ich habe verfügbare und gesperrte Mengen gezählt sowie Gesamtzustand und Einsatzstatus geprüft.</label>
      </> : <>
        {stock.locations && <StockLocationSelect equipmentId={stock.equipment_id} kind="repair" value={source} onChange={setSource} />}
        <label>Reparierte Menge <input type="number" min={1} max={stock.quantity_blocked} step={1} required value={quantity} onChange={event => setQuantity(event.target.value)} /></label>
        <p className="stockWide">Nach Bestätigung: verfügbar {validCount(quantity) ? stock.quantity_available + Number(quantity) : '–'}, gesperrt {validCount(quantity) ? stock.quantity_blocked - Number(quantity) : '–'}. Gesamtbestand und ausgegebene Menge bleiben unverändert.</p>
      </>}
      {!releasable && <p className="stockWide">Eine Reparaturfreigabe erfordert einen geprüften, aktiven und einsatzbereiten Bestand. Bei ungeklärtem Gesamtzustand zuerst den vollständigen Bestand prüfen.</p>}
      <label className="stockWide">Grund / Prüfvermerk <textarea required rows={2} value={reason} onChange={event => setReason(event.target.value)} /></label>
      <button className="stockPrimary" disabled={!valid || !reason.trim() || action === 'release' && (!releasable || !!stock.locations && !source)}>{action === 'reconcile' ? 'Geprüften Bestand bestätigen' : 'Reparaturfreigabe bestätigen'}</button>
    </fieldset></form>
  </details>
}
