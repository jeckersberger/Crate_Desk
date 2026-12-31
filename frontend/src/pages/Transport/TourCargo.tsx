import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { transportApi } from '../../services/transport'
import type { EquipmentChoice, Tour, TourItem, TourItemInput } from '../../types/transport'
import { formatKg, formatM3, numberInput, parseNumber } from './transportFormat'
import { Card, QueryNotice } from './transportViews'
import { PacklistImport } from './PacklistImport'
import { useTransportMutation } from './useTransport'

function CapacityBar({ label, used, limit, format }: { label: string; used: number; limit: number; format: (value: number) => string }) {
  const percent = limit > 0 ? used / limit * 100 : 0
  const level = percent > 100 ? 'danger' : percent > 85 ? 'warning' : 'ok'
  return (
    <div className="capacity-bar">
      <div className="capacity-bar__label"><span>{label}</span><span>{format(used)}{limit > 0 ? ` von ${format(limit)}` : ' (keine Grenze hinterlegt)'}</span></div>
      {limit > 0 && (
        <div className="capacity-bar__track" role="meter" aria-label={label} aria-valuemin={0} aria-valuemax={limit} aria-valuenow={used}>
          <div className={`capacity-bar__fill capacity-bar__fill--${level}`} style={{ width: `${Math.min(percent, 100)}%` }} />
        </div>
      )}
    </div>
  )
}

const positions = (count: number) => count === 1 ? '1 Position' : `${count} Positionen`

function Capacity({ tour }: { tour: Tour }) {
  const query = useQuery({ queryKey: ['transport', 'capacity', tour.id], queryFn: () => transportApi.capacity(tour.id), enabled: !!tour.vehicle_id })
  if (!tour.vehicle_id) return <p className="transport-hint">Die Kapazität wird geprüft, sobald ein Fahrzeug zugewiesen ist.</p>
  const { data } = query
  if (!data) return <QueryNotice query={query} loading="Kapazität wird geprüft…" />
  const unknown = [
    data.items_without_weight && `Gewicht bei ${positions(data.items_without_weight)}`,
    data.items_without_volume && `Volumen bei ${positions(data.items_without_volume)}`,
  ].filter(Boolean).join(', ')
  return (
    <>
      <CapacityBar label="Gewicht" used={data.used_kg} limit={data.payload_kg} format={formatKg} />
      <CapacityBar label="Volumen" used={data.used_m3} limit={data.volume_m3} format={formatM3} />
      {!data.fits_weight && <p role="alert" className="transport-notice transport-notice--danger">Die Ladung ist zu schwer für das Fahrzeug. Die Abfahrt ist gesperrt.</p>}
      {!data.fits_volume && <p role="alert" className="transport-notice transport-notice--warning">Das Volumen übersteigt den Laderaum. Bitte prüfen, ob alles passt.</p>}
      {unknown && <p className="transport-notice transport-notice--warning">Berechnung unvollständig, es fehlt: {unknown}.</p>}
    </>
  )
}

interface ItemFormProps { initial: TourItemInput; name: string; busy: boolean; submitLabel: string; onSubmit: (input: TourItemInput) => void; onCancel: () => void }

function ItemForm({ initial, name, busy, submitLabel, onSubmit, onCancel }: ItemFormProps) {
  const [quantity, setQuantity] = useState(String(initial.quantity))
  const [weight, setWeight] = useState(numberInput(initial.weight_kg)), [volume, setVolume] = useState(numberInput(initial.volume_m3))
  return (
    <form className="cargo-form" aria-label={`Ladung ${name}`} onSubmit={event => {
      event.preventDefault()
      onSubmit({ quantity: Number(quantity), weight_kg: parseNumber(weight), volume_m3: parseNumber(volume) })
    }}>
      <strong>{name}</strong>
      <div className="form-grid form-grid--three">
        <Input id="cargo-quantity" label="Menge" type="number" min={1} max={100000} step={1} required value={quantity} onChange={event => setQuantity(event.target.value)} />
        <Input id="cargo-weight" label="Gewicht je Stück (kg)" type="number" min={0} max={100000} step={0.001} value={weight} onChange={event => setWeight(event.target.value)} />
        <Input id="cargo-volume" label="Volumen je Stück (m³)" type="number" min={0} max={100000} step={0.001} value={volume} onChange={event => setVolume(event.target.value)} />
      </div>
      <div className="action-buttons">
        <button type="submit" className="btn btn--primary" disabled={busy}>{submitLabel}</button>
        <button type="button" className="btn btn--secondary" disabled={busy} onClick={onCancel}>Abbrechen</button>
      </div>
    </form>
  )
}

function AddItem({ tour, loaded }: { tour: Tour; loaded: TourItem[] }) {
  const [text, setText] = useState(''), [search, setSearch] = useState('')
  const [selected, setSelected] = useState<EquipmentChoice | null>(null)
  useEffect(() => {
    const timer = setTimeout(() => setSearch(text.trim()), 300)
    return () => clearTimeout(timer)
  }, [text])
  const results = useQuery({ queryKey: ['transport', 'equipment', search], queryFn: ({ signal }) => transportApi.searchEquipment(search, signal), enabled: search.length >= 2 })
  const add = useTransportMutation(
    ({ equipment, input }: { equipment: EquipmentChoice; input: TourItemInput }) => transportApi.addItem(tour.id, equipment, input),
    'Ladung hinzugefügt', () => { setSelected(null); setText('') },
  )
  if (selected) {
    return <ItemForm initial={{ quantity: 1, weight_kg: selected.weight_kg, volume_m3: selected.volume_m3 }} name={selected.name} busy={add.isPending}
      submitLabel="Zur Ladung hinzufügen" onSubmit={input => add.mutate({ equipment: selected, input })} onCancel={() => setSelected(null)} />
  }
  return (
    <div>
      <Input id="cargo-search" label="Gerät hinzufügen" type="search" placeholder="Name, Artikelnummer oder Barcode" value={text} onChange={event => setText(event.target.value)} />
      {search.length >= 2 && <QueryNotice query={results} loading="Geräte werden gesucht…" />}
      {search.length >= 2 && results.data && (results.data.length
        ? (
          <ul className="equipment-list" aria-label="Gefundene Geräte">
            {results.data.map(equipment => {
              const present = loaded.some(item => item.equipment_id === equipment.id)
              return (
                <li key={equipment.id}>
                  <button type="button" className="equipment-item" disabled={present} onClick={() => setSelected(equipment)}>
                    <span>{equipment.name}</span><span className="transport-hint">{present ? 'Bereits geladen' : equipment.code}</span>
                  </button>
                </li>
              )
            })}
          </ul>
        )
        : <p className="transport-hint">Kein passendes Gerät gefunden.</p>)}
    </div>
  )
}

export function TourCargo({ tour, canManage }: { tour: Tour; canManage: boolean }) {
  const [editing, setEditing] = useState<string | null>(null)
  const items = useQuery({ queryKey: ['transport', 'items', tour.id], queryFn: () => transportApi.listItems(tour.id) })
  const update = useTransportMutation(({ item, input }: { item: TourItem; input: TourItemInput }) => transportApi.updateItem(tour.id, item, input), 'Ladung gespeichert', () => setEditing(null))
  const remove = useTransportMutation((itemId: string) => transportApi.removeItem(tour.id, itemId), 'Ladung entfernt')
  const editable = canManage && (tour.status === 'planned' || tour.status === 'loading')
  return (
    <Card title="Ladung">
      <Capacity tour={tour} />
      <QueryNotice query={items} loading="Ladung wird geladen…" />
      {items.data && !items.data.length && <p className="transport-hint">Es ist noch keine Ladung erfasst.</p>}
      {!!items.data?.length && (
        <ul className="equipment-list" aria-label="Geladene Geräte">
          {items.data.map(item => (
            <li key={item.id}>
              {editing === item.id
                ? <ItemForm initial={item} name={item.equipment_name || 'Gerät ohne Namen'} busy={update.isPending} submitLabel="Position speichern"
                    onSubmit={input => update.mutate({ item, input })} onCancel={() => setEditing(null)} />
                : (
                  <div className="equipment-item">
                    <div>
                      <strong>{item.quantity} × {item.equipment_name || 'Gerät ohne Namen'}</strong>
                      <div className="transport-hint">je Stück: {formatKg(item.weight_kg)}, {formatM3(item.volume_m3)}</div>
                      {item.notes && <div className="transport-hint">{item.notes}</div>}
                    </div>
                    {editable && (
                      <div className="transport-actions">
                        <button type="button" className="btn btn--sm btn--secondary" aria-label={`${item.equipment_name} bearbeiten`} onClick={() => setEditing(item.id)}>Bearbeiten</button>
                        <button type="button" className="btn btn--sm btn--secondary" aria-label={`${item.equipment_name} entfernen`} disabled={remove.isPending} onClick={() => remove.mutate(item.id)}>Entfernen</button>
                      </div>
                    )}
                  </div>
                )}
            </li>
          ))}
        </ul>
      )}
      {editable && !editing && tour.project_id && <PacklistImport tourId={tour.id} projectId={tour.project_id} />}
      {editable && !editing && items.data && <AddItem tour={tour} loaded={items.data} />}
      {canManage && !editable && <p className="transport-hint">Nach der Abfahrt ist die Ladeliste festgeschrieben.</p>}
    </Card>
  )
}
