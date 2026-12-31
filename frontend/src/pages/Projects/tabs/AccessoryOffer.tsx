import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { EquipmentThumb } from '../../../components/Photos/EquipmentThumb'
import { accessoryApi, accessoryKey, type Accessory } from '../../../services/accessories'
import { projectRental, rentalError, type ProjectAllocation } from '../../../services/projectRental'
import type { Project } from '../../../types/project'
import './AccessoryOffer.scss'

export interface OfferedAccessory extends Accessory { selected: boolean; pieces: number }
interface Choice { selected?: boolean; pieces?: number }

/** Zubehör für die neu dazukommenden Stück eines Geräts; „immer dazu“ ist vorausgewählt. */
export function useAccessoryOffer(equipmentId: string | undefined, added: number) {
  const offer = useQuery({ queryKey: [...accessoryKey, equipmentId, 'offer'], queryFn: () => accessoryApi.offer(equipmentId!), enabled: !!equipmentId, retry: false, staleTime: 0 })
  const [choices, setChoices] = useState<{ equipmentId?: string; items: Record<string, Choice> }>({ items: {} })
  const own = choices.equipmentId === equipmentId ? choices.items : {}
  const rows = !equipmentId || !Number.isInteger(added) || added < 1 ? [] : (offer.data ?? []).map((item): OfferedAccessory => ({
    ...item, selected: own[item.equipment_id]?.selected ?? item.required, pieces: own[item.equipment_id]?.pieces ?? item.quantity * added,
  }))
  const selected = rows.filter(row => row.selected)
  return {
    rows, selected, error: offer.error,
    ready: !equipmentId || !offer.isLoading && selected.every(row => Number.isInteger(row.pieces) && row.pieces > 0),
    choose: (id: string, choice: Choice) => setChoices({ equipmentId, items: { ...own, [id]: { ...own[id], ...choice } } }),
    reset: () => setChoices({ items: {} }),
  }
}

export function AccessoryOffer({ offer }: { offer: ReturnType<typeof useAccessoryOffer> }) {
  if (offer.error) return <p role="alert">Das Zubehör konnte nicht geladen werden. Das Gerät lässt sich trotzdem zuweisen.</p>
  if (!offer.rows.length) return null
  return (
    <div className="accessory-offer" role="group" aria-label="Zubehör gleich mit zuweisen">
      <strong>Zubehör gleich mit zuweisen</strong>
      <ul>
        {offer.rows.map(row => (
          <li key={row.equipment_id}>
            <label>
              <input type="checkbox" checked={row.selected} onChange={event => offer.choose(row.equipment_id, { selected: event.target.checked })} />
              <EquipmentThumb equipmentId={row.equipment_id} />
              <span>{row.name}<small>{row.required ? 'Gehört immer dazu' : 'Vorschlag'}</small></span>
            </label>
            <input type="number" className="form-input" aria-label={`Menge ${row.name}`} min={1} step={1} disabled={!row.selected} value={row.pieces || ''}
              onChange={event => offer.choose(row.equipment_id, { pieces: Number(event.target.value) })} />
            <span>{row.unit}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

/** Weist das Zubehör nach dem Gerät zu. Was nicht verfügbar ist, wird genannt und hält den Rest nicht auf. */
export async function allocateAccessories(project: Project, accessories: OfferedAccessory[], allocations: ProjectAllocation[]): Promise<string[]> {
  const problems: string[] = []
  for (const [index, item] of accessories.entries()) {
    // Die Buchung ersetzt die bisherige Menge, das Zubehör kommt aber dazu.
    const before = allocations.find(row => row.equipment_id === item.equipment_id && (!row.source_kind || row.source_kind === 'manual') && row.status !== 'released')?.quantity ?? 0
    try { await projectRental.allocate(project, item.equipment_id, before + item.pieces) }
    catch (error) {
      if (projectRental.pending(project.id)) {
        const rest = accessories.slice(index + 1).map(row => row.name)
        return [...problems, `${item.name}: Die Zuweisung ist noch unbestätigt.`, ...(rest.length ? [`Noch nicht zugewiesen: ${rest.join(', ')}.`] : [])]
      }
      problems.push(`${item.name} wurde nicht zugewiesen: ${rentalError(error)}`)
    }
  }
  return problems
}
