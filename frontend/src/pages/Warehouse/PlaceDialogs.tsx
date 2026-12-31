import { useState, type FormEvent, type ReactNode } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { warehousePlaces, type Place, type Placement, type Rack, type Warehouse, type WarehouseTree, type Zone } from '../../services/warehousePlaces'
import { usePlaceChange } from './usePlaceChange'

function DialogForm({ title, change, onClose, onSubmit, children }: { title: string; change: ReturnType<typeof usePlaceChange>; onClose: () => void; onSubmit: () => void; children: ReactNode }) {
  const submit = (event: FormEvent) => { event.preventDefault(); onSubmit() }
  return (
    <Modal isOpen onClose={change.busy ? () => undefined : onClose} title={title}>
      <form className="module-ui" onSubmit={submit} noValidate>
        {change.problem && <div className="module-alert" role="alert">{change.problem}</div>}
        <div>{children}</div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={change.busy}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={change.busy}>{change.busy ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}

export function ZoneDialog({ warehouse, zone, onClose }: { warehouse: Warehouse; zone?: Zone; onClose: () => void }) {
  const change = usePlaceChange(onClose), [name, setName] = useState(zone?.name ?? '')
  const submit = () => {
    if (!name.trim()) return change.setProblem('Bitte der Zone einen Namen geben.')
    change.save(zone ? 'Zone gespeichert' : 'Zone angelegt', () => zone ? warehousePlaces.renameZone(zone.id, name.trim()) : warehousePlaces.createZone(warehouse.id, name.trim()))
  }
  return <DialogForm title={zone ? 'Zone bearbeiten' : `Zone in ${warehouse.name} anlegen`} change={change} onClose={onClose} onSubmit={submit}>
    <Input label="Name der Zone *" maxLength={255} placeholder="z. B. Lichttechnik" value={name} onChange={event => setName(event.target.value)} />
  </DialogForm>
}

export function RackDialog({ zone, rack, onClose }: { zone: Zone; rack?: Rack; onClose: () => void }) {
  const change = usePlaceChange(onClose), [name, setName] = useState(rack?.name ?? '')
  const submit = () => {
    if (!name.trim()) return change.setProblem('Bitte dem Regal einen Namen geben.')
    change.save(rack ? 'Regal gespeichert' : 'Regal angelegt', () => rack ? warehousePlaces.renameRack(rack.id, name.trim()) : warehousePlaces.createRack(zone.id, name.trim()))
  }
  return <DialogForm title={rack ? 'Regal bearbeiten' : `Regal in ${zone.name} anlegen`} change={change} onClose={onClose} onSubmit={submit}>
    <Input label="Name des Regals *" maxLength={255} placeholder="z. B. Regal A" value={name} onChange={event => setName(event.target.value)} />
  </DialogForm>
}

export function PlaceDialog({ tree, place, start, onClose }: { tree: WarehouseTree; place?: Place; start: Placement; onClose: () => void }) {
  const change = usePlaceChange(onClose)
  const [code, setCode] = useState(place?.code ?? ''), [barcode, setBarcode] = useState(place?.barcode ?? ''), [placement, setPlacement] = useState(start)
  const zones = tree.zones.filter(row => row.warehouse_id === placement.warehouse_id), racks = tree.racks.filter(row => row.zone_id === placement.zone_id)
  const submit = () => {
    if (!code.trim()) return change.setProblem('Bitte dem Platz eine Bezeichnung geben.')
    change.save(place ? 'Lagerplatz gespeichert' : 'Lagerplatz angelegt', () => place
      ? warehousePlaces.updatePlace(place.id, code.trim(), barcode.trim(), placement)
      : warehousePlaces.createPlace(code.trim(), barcode.trim(), placement))
  }
  return <DialogForm title={place ? 'Lagerplatz bearbeiten' : 'Lagerplatz anlegen'} change={change} onClose={onClose} onSubmit={submit}>
    <div className="module-grid">
      <Input label="Bezeichnung *" maxLength={100} placeholder="z. B. A-01" value={code} onChange={event => setCode(event.target.value)} />
      <Input label="Barcode" maxLength={255} placeholder="Optional" value={barcode} onChange={event => setBarcode(event.target.value)} />
      <Select label="Lager" placeholder="Ohne Lager" value={placement.warehouse_id ?? ''} onChange={event => setPlacement({ warehouse_id: event.target.value || null, zone_id: null, rack_id: null })}
        options={tree.warehouses.map(row => ({ value: row.id, label: row.name }))} />
      <Select label="Zone" placeholder="Direkt im Lager" disabled={!zones.length} value={placement.zone_id ?? ''} onChange={event => setPlacement({ ...placement, zone_id: event.target.value || null, rack_id: null })}
        options={zones.map(row => ({ value: row.id, label: row.name }))} />
      <Select label="Regal" placeholder="Ohne Regal" disabled={!racks.length} value={placement.rack_id ?? ''} onChange={event => setPlacement({ ...placement, rack_id: event.target.value || null })}
        options={racks.map(row => ({ value: row.id, label: row.name }))} />
    </div>
  </DialogForm>
}

/** Sperrt ein Lager oder einen Platz für neue Buchungen. Liegt dort noch etwas, lehnt der Server ab und sagt, wie viel. */
export function DeactivateDialog({ target, onClose }: { target: { warehouse: Warehouse } | { place: Place }; onClose: () => void }) {
  const change = usePlaceChange(onClose)
  const warehouse = 'warehouse' in target
  const confirm = () => change.save(warehouse ? 'Lager deaktiviert' : 'Lagerplatz deaktiviert', () => warehouse
    ? warehousePlaces.setWarehouseActive(target.warehouse.id, false) : warehousePlaces.setPlaceActive(target.place.id, false))
  return (
    <ConfirmationDialog isOpen danger title={warehouse ? `${target.warehouse.name} deaktivieren?` : `Platz ${target.place.code} deaktivieren?`} confirmLabel="Deaktivieren" busy={change.busy} onConfirm={confirm} onClose={onClose}>
      <p>{warehouse ? 'Das Lager und alle seine Plätze stehen danach nicht mehr zur Auswahl.' : 'Der Platz steht danach nicht mehr zur Auswahl.'} Das geht nur, wenn dort nichts mehr liegt. Sie können es jederzeit wieder aktivieren.</p>
      {change.problem && <p className="form-error" role="alert">{change.problem}</p>}
    </ConfirmationDialog>
  )
}
