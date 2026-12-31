import { useId, useState } from 'react'
import { Input } from '../../components/Form/Input'
import { useEquipment } from './useMaintenance'

/** Zu sperrende Stückzahl eines Artikels; vorbelegt ist der ganze Bestand. */
export function useHoldQuantity(equipmentId: string, initial = 0) {
  const equipment = useEquipment(equipmentId ? [equipmentId] : []).find(equipmentId)
  const total = equipment?.quantity_total ?? 0
  const [typed, setTyped] = useState<{ equipmentId: string; value: string }>()
  const value = typed?.equipmentId === equipmentId ? typed.value : String(initial || total)
  const valid = /^\d{1,9}$/.test(value) && Number(value) >= 1 && Number(value) <= total
  // Bei Einzelstücken und unbekanntem Bestand sperrt der Dienst alles.
  const choice = total > 1
  return {
    total, choice, value, change: (next: string) => setTyped({ equipmentId, value: next }),
    error: choice && !valid ? `Bitte 1 bis ${total} Stück angeben.` : undefined,
    quantity: choice && valid ? Number(value) : undefined,
  }
}

export function HoldQuantityField({ hold }: { hold: ReturnType<typeof useHoldQuantity> }) {
  const id = useId()
  if (!hold.choice) return null
  return (
    <div className="module-grid">
      <Input id={id} type="number" min={1} max={hold.total} step={1} label="Gesperrte Stückzahl" helperText={`Gesamtbestand: ${hold.total} Stück`}
        value={hold.value} onChange={event => hold.change(event.target.value)} error={hold.error} />
    </div>
  )
}
