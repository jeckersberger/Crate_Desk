import { useState, type FormEvent } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { warehouseKindLabels, warehousePlaces, type Warehouse, type WarehouseInput, type WarehouseKind } from '../../services/warehousePlaces'
import { usePlaceChange } from './usePlaceChange'

export function WarehouseDialog({ warehouse, first, onClose }: { warehouse?: Warehouse; first: boolean; onClose: () => void }) {
  const { problem, setProblem, busy, save } = usePlaceChange(onClose)
  const [form, setForm] = useState<WarehouseInput>(() => ({
    name: warehouse?.name ?? '', kind: warehouse?.kind ?? (first ? 'main' : 'external'), address: warehouse?.address ?? '', contact_name: warehouse?.contact_name ?? '',
    contact_phone: warehouse?.contact_phone ?? '', contact_email: warehouse?.contact_email ?? '', capacity_description: warehouse?.capacity_description ?? '',
  }))
  const field = (name: keyof WarehouseInput) => ({
    value: form[name], onChange: (event: { target: { value: string } }) => { const { value } = event.target; setForm(current => ({ ...current, [name]: value })) },
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!form.name.trim()) return setProblem('Bitte dem Lager einen Namen geben.')
    save(warehouse ? 'Lager gespeichert' : 'Lager angelegt', () => warehousePlaces.saveWarehouse(form, warehouse?.id))
  }
  return (
    <Modal isOpen onClose={busy ? () => undefined : onClose} title={warehouse ? 'Lager bearbeiten' : 'Lager anlegen'} size="lg">
      <form className="module-ui" onSubmit={submit} noValidate>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        <div>
          <div className="module-grid">
            <Input label="Name *" maxLength={255} placeholder="z. B. Außenlager Nord" {...field('name')} />
            <Select label="Art" options={Object.entries(warehouseKindLabels).map(([value, label]) => ({ value, label }))} value={form.kind} onChange={event => setForm(current => ({ ...current, kind: event.target.value as WarehouseKind }))} />
          </div>
          <TextArea label="Adresse" rows={2} maxLength={500} {...field('address')} />
          <div className="module-grid">
            <Input label="Ansprechperson" maxLength={200} {...field('contact_name')} />
            <Input label="Telefon" type="tel" maxLength={50} {...field('contact_phone')} />
            <Input label="E-Mail" type="email" maxLength={254} {...field('contact_email')} />
          </div>
          <TextArea label="Hinweise" rows={2} maxLength={1000} placeholder="z. B. Schlüssel, Zufahrt, Größe" {...field('capacity_description')} />
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={busy}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={busy}>{busy ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
