import { useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { FUEL_LABELS, LICENSE_CLASSES, VEHICLE_TYPE_LABELS, type Vehicle, type VehicleInput, type VehicleType } from '../../types/transport'
import { moneyInput, parseMoney } from '../../services/finance'
import { numberInput, parseNumber } from './transportFormat'

interface VehicleFormProps {
  vehicle?: Vehicle
  busy: boolean
  error?: string
  submitLabel: string
  onSubmit: (input: VehicleInput) => void
  onCancel: () => void
}

const options = (labels: Record<string, string>) => Object.entries(labels).map(([value, label]) => ({ value, label }))

export function VehicleForm({ vehicle, busy, error, submitLabel, onSubmit, onCancel }: VehicleFormProps) {
  const [form, setForm] = useState({
    name: vehicle?.name ?? '', license_plate: vehicle?.license_plate ?? '', type: vehicle?.type ?? 'van',
    payload_kg: numberInput(vehicle?.payload_kg ?? null), volume_m3: numberInput(vehicle?.volume_m3 ?? null),
    loading_length_m: numberInput(vehicle?.loading_length_m ?? null), loading_width_m: numberInput(vehicle?.loading_width_m ?? null),
    loading_height_m: numberInput(vehicle?.loading_height_m ?? null),
    license_class: vehicle?.license_class ?? '', fuel_type: vehicle?.fuel_type || 'diesel', odometer_km: numberInput(vehicle?.odometer_km ?? null),
    hu_due_date: vehicle?.hu_due_date ?? '', uvv_due_date: vehicle?.uvv_due_date ?? '', notes: vehicle?.notes ?? '',
    km_rate: vehicle?.km_rate_cents == null ? '' : moneyInput(vehicle.km_rate_cents),
  })
  const rate = form.km_rate.trim() ? parseMoney(form.km_rate) : null
  const rateProblem = form.km_rate.trim() && (rate === null || rate < 0 || rate > 100_000) ? 'Bitte einen Preis bis 1.000 € eingeben, zum Beispiel 0,85.' : undefined
  const field = (name: keyof typeof form) => ({
    id: `vehicle-${name}`, value: form[name],
    onChange: (event: { target: { value: string } }) => setForm(current => ({ ...current, [name]: event.target.value })),
  })
  const measure = (name: keyof typeof form, max: number, step: string) => ({ ...field(name), type: 'number', min: 0, max, step })
  const fuels = form.fuel_type in FUEL_LABELS ? FUEL_LABELS : { ...FUEL_LABELS, [form.fuel_type]: form.fuel_type }

  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    if (rateProblem) return
    onSubmit({
      name: form.name, license_plate: form.license_plate.toUpperCase(), type: form.type as VehicleType,
      payload_kg: parseNumber(form.payload_kg), volume_m3: parseNumber(form.volume_m3),
      loading_length_m: parseNumber(form.loading_length_m), loading_width_m: parseNumber(form.loading_width_m),
      loading_height_m: parseNumber(form.loading_height_m),
      license_class: form.license_class, fuel_type: form.fuel_type, odometer_km: parseNumber(form.odometer_km),
      hu_due_date: form.hu_due_date || null, uvv_due_date: form.uvv_due_date || null, notes: form.notes, km_rate_cents: rate,
    })
  }

  return (
    <form onSubmit={submit} aria-label="Fahrzeugdaten">
      {error && <p role="alert" className="transport-notice transport-notice--danger">{error}</p>}
      <div className="form-grid">
        <Input label="Bezeichnung *" required maxLength={255} pattern=".*\S.*" title="Bitte eine Bezeichnung eingeben" {...field('name')} />
        <Input label="Kennzeichen" maxLength={50} {...field('license_plate')} />
        <Select label="Fahrzeugtyp" options={options(VEHICLE_TYPE_LABELS)} {...field('type')} />
        <Select label="Führerscheinklasse" options={[{ value: '', label: 'Nicht festgelegt' }, ...LICENSE_CLASSES.map(value => ({ value, label: value }))]} {...field('license_class')} />
        <Input label="Nutzlast (kg)" helperText="Leer lassen, wenn unbekannt. Dann wird das Gewicht nicht geprüft." {...measure('payload_kg', 100000, '1')} />
        <Input label="Ladevolumen (m³)" {...measure('volume_m3', 10000, '0.001')} />
        <Input label="Ladelänge (m)" {...measure('loading_length_m', 30, '0.01')} />
        <Input label="Ladebreite (m)" {...measure('loading_width_m', 30, '0.01')} />
        <Input label="Ladehöhe (m)" {...measure('loading_height_m', 30, '0.01')} />
        <Select label="Antrieb" options={options(fuels)} {...field('fuel_type')} />
        <Input label="Kilometerstand" {...measure('odometer_km', 9999999, '1')} />
        <Input label="Preis je km (€ netto)" inputMode="decimal" error={rateProblem} helperText="Vorschlag für neue Touren. Steht als Fahrt auf Angebot und Rechnung." {...field('km_rate')} />
        <Input label="Hauptuntersuchung fällig" type="date" {...field('hu_due_date')} />
        <Input label="UVV-Prüfung fällig" type="date" {...field('uvv_due_date')} />
      </div>
      <TextArea label="Bemerkungen" maxLength={2000} rows={3} {...field('notes')} />
      <div className="action-buttons">
        <button type="submit" className="btn btn--primary" disabled={busy}>{busy ? 'Wird gespeichert…' : submitLabel}</button>
        <button type="button" className="btn btn--secondary" onClick={onCancel} disabled={busy}>Abbrechen</button>
      </div>
    </form>
  )
}
