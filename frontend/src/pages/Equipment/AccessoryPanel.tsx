import { useState, type FormEvent } from 'react'
import { Link } from 'react-router-dom'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { EquipmentThumb } from '../../components/Photos/EquipmentThumb'
import type { PickerItem } from '../../components/SearchPicker/SearchPicker'
import { accessoryApi, accessoryKey, accessoryLabels, type Accessory } from '../../services/accessories'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { EquipmentPicker } from '../Projects/tabs/EquipmentPicker'
import '../../styles/modulePage.scss'

const amount = (item: Accessory) => `${item.quantity} ${item.unit}`

/** Was zu einem Gerät gehört und beim Zuweisen zu einem Projekt mit angeboten wird. */
export function AccessoryPanel({ equipmentId }: { equipmentId: string }) {
  const { manage } = usePermissions()
  const client = useQueryClient()
  const list = useQuery({ queryKey: [...accessoryKey, equipmentId], queryFn: () => accessoryApi.list(equipmentId), retry: false, staleTime: 0 })
  const [editing, setEditing] = useState(false)
  const [chosen, setChosen] = useState<PickerItem | null>(null)
  const [quantity, setQuantity] = useState(1)
  const [required, setRequired] = useState(true)
  const start = (item?: Accessory) => {
    setChosen(item ? { id: item.equipment_id, name: item.name } : null)
    setQuantity(item?.quantity ?? 1)
    setRequired(item?.required ?? true)
    setEditing(true)
    change.reset()
  }
  const change = useMutation({
    mutationFn: (work: () => Promise<unknown>) => work(),
    onSuccess: () => client.invalidateQueries({ queryKey: accessoryKey }),
  })
  const save = (event: FormEvent) => {
    event.preventDefault()
    if (chosen) change.mutate(() => accessoryApi.save(equipmentId, chosen.id, quantity, required), { onSuccess: () => setEditing(false) })
  }
  const items = list.data ?? []

  return (
    <section className="detail-card module-ui" aria-label="Zubehör">
      <div className="module-head"><h2>Zubehör</h2>{manage && !editing && <button type="button" className="btn btn--secondary btn--sm" onClick={() => start()}>Zubehör hinzufügen</button>}</div>
      <p className="module-hint">Wird beim Zuweisen dieses Geräts zu einem Projekt gleich mit angeboten. Fertige Zusammenstellungen für Angebote sind dagegen <Link to="/equipment/bundles">Equipment-Sets</Link>.</p>
      {change.error && <p role="alert" className="module-alert">{wireError(change.error)}</p>}
      {list.isLoading && <p role="status">Zubehör wird geladen…</p>}
      {list.error && <p role="alert" className="module-alert">Das Zubehör konnte nicht geladen werden. <button type="button" className="btn btn--sm btn--secondary" onClick={() => void list.refetch()}>Erneut laden</button></p>}
      {list.data?.length === 0 && !editing && <p className="module-hint">Noch kein Zubehör eingetragen.</p>}
      {items.length > 0 && <ul className="accessory-list">
        {items.map(item => <li key={item.equipment_id}>
          <EquipmentThumb equipmentId={item.equipment_id} />
          <div>
            <Link to={`/equipment/${item.equipment_id}`}>{item.name}</Link>
            <small>{amount(item)} · {item.required ? accessoryLabels.required : accessoryLabels.suggested}{!item.is_active && ' · Nicht mehr im Bestand, wird nicht angeboten'}</small>
          </div>
          {manage && <div className="module-actions">
            <button type="button" className="btn btn--sm btn--secondary" aria-label={`${item.name} ändern`} disabled={change.isPending} onClick={() => start(item)}>Ändern</button>
            <button type="button" className="btn btn--sm btn--secondary" aria-label={`${item.name} entfernen`} disabled={change.isPending} onClick={() => change.mutate(() => accessoryApi.remove(equipmentId, item.equipment_id))}>Entfernen</button>
          </div>}
        </li>)}
      </ul>}
      {editing && <form onSubmit={save} className="accessory-form" aria-label="Zubehör eintragen">
        <EquipmentPicker id="accessory-equipment" label="Artikel" value={chosen} onChange={setChosen} />
        <div className="module-grid">
          <Input id="accessory-quantity" label="Menge je Stück" type="number" min={1} max={1000} step={1} required value={quantity} onChange={event => setQuantity(Number(event.target.value))} />
          <Select id="accessory-required" label="Zuordnung" value={required ? 'required' : 'suggested'} onChange={event => setRequired(event.target.value === 'required')}
            options={Object.entries(accessoryLabels).map(([value, label]) => ({ value, label }))} />
        </div>
        <p className="module-hint">{required ? 'Ist beim Zuweisen schon ausgewählt und lässt sich abwählen.' : 'Wird beim Zuweisen vorgeschlagen, aber nicht ausgewählt.'}</p>
        <div className="module-actions">
          <button type="submit" className="btn btn--primary" disabled={!chosen || change.isPending}>{change.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
          <button type="button" className="btn btn--secondary" disabled={change.isPending} onClick={() => { setEditing(false); change.reset() }}>Abbrechen</button>
        </div>
      </form>}
    </section>
  )
}
