import { useEffect, useState } from 'react'
import { projectPacking, type PackItem, type PackingEquipment } from '../../../services/projectPacking'
export type PackingVerify = (barcode: string) => Promise<{ id: string; name: string; status: string }>

export function PackingBarcodeForm({ projectId, items, equipment, disabled, run, onVerifyReady }: {
  projectId: string; packlistId: string; items: PackItem[]; equipment: Map<string, PackingEquipment>; disabled: boolean
  run: (operation: () => Promise<void>) => Promise<boolean>; onVerifyReady?: (verify: PackingVerify | null) => void
}) {
  const [selected, setSelected] = useState('')
  const [barcode, setBarcode] = useState('')
  const [quantity, setQuantity] = useState(1)
  const item = items.find(row => row.id === selected)
  const valid = item && !item.reconciliation_required && Number.isSafeInteger(quantity) && quantity >= item.quantity_checked_out && quantity <= item.quantity_planned
  useEffect(() => {
    onVerifyReady?.(async code => {
      if (disabled || !valid || !item) throw new Error('Bitte eine Packposition und gültige Gesamtmenge auswählen.')
      const detail = equipment.get(item.equipment_id)
      if (!detail?.barcode || detail.barcode !== code.trim()) throw new Error('Barcode passt nicht zur ausgewählten Packposition.')
      const accepted = await run(() => projectPacking.packed(projectId, item, quantity))
      if (!accepted) throw new Error('Packbestätigung fehlt. Bitte die angezeigte Packänderung prüfen.')
      return { id: detail.id, name: detail.name, status: 'packed' }
    })
    return () => onVerifyReady?.(null)
  }, [onVerifyReady, disabled, valid, item, equipment, run, projectId, quantity])
  return <form onSubmit={event => {
    event.preventDefault()
    if (!item || !valid) return
    void run(async () => {
      if (!equipment.get(item.equipment_id)?.barcode || equipment.get(item.equipment_id)?.barcode !== barcode.trim()) throw new Error('Barcode passt nicht zur ausgewählten Packposition.')
      await projectPacking.packed(projectId, item, quantity)
    })
  }}><fieldset disabled={disabled}><legend>Mit Barcode prüfen</legend>
    <label>Scanposition <select aria-label="Scanposition" value={selected} onChange={event => setSelected(event.target.value)}><option value="">Position auswählen</option>
      {items.filter(row => !row.reconciliation_required && !['removed', 'cancelled'].includes(row.status)).map(row => <option key={row.id} value={row.id}>{equipment.get(row.equipment_id)?.name || row.equipment_id} · {row.id.slice(0, 8)}</option>)}
    </select></label>
    <label>Barcode zur Prüfung <input value={barcode} onChange={event => setBarcode(event.target.value)} /></label>
    <label>Bestätigte Gesamtmenge <input type="number" min={item?.quantity_checked_out || 0} max={item?.quantity_planned} step={1} required value={Number.isNaN(quantity) ? '' : quantity} onChange={event => setQuantity(event.target.value === '' ? NaN : Number(event.target.value))} /></label>
    <button className="btn btn--secondary" disabled={!valid || !barcode.trim()}>Barcode und Packmenge bestätigen</button>
    <p>Die Gesamtmenge wird ausdrücklich bestätigt. Wiederholte Scans erhöhen sie nicht.</p>
  </fieldset></form>
}
