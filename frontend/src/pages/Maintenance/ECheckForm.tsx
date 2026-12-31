import { useId, useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { maintenanceApi, outOfLimits, RESULT_LABELS, STANDARD_LABELS, today } from '../../services/maintenance'
import { wireError } from '../../services/moduleWire'
import type { ElectricalTest, ElectricalTestInput, TestStandard } from '../../types/maintenance'
import { EquipmentPicker } from './EquipmentPicker'
import { HoldQuantityField, useHoldQuantity } from './HoldQuantityField'
import { Alert, formatNumber } from './maintenanceViews'
import { useLimits, useSave } from './useMaintenance'

type Answer = '' | 'yes' | 'no'
const ANSWERS = [{ value: 'yes', label: 'In Ordnung' }, { value: 'no', label: 'Nicht in Ordnung' }]
const EMPTY = {
  equipment_id: '', check_date: '', next_check_date: '', test_standard: '' as TestStandard | '', performed_by: '', measuring_device: '',
  visual: '' as Answer, functional: '' as Answer, conductor: '', insulation: '', leakage: '', limit: '', limit_reason: '', result: '', notes: '',
}
type Form = typeof EMPTY

/** Leer: nicht gemessen. undefined: keine gültige Zahl. */
function measured(value: string): number | null | undefined {
  const trimmed = value.trim().replace(',', '.')
  if (!trimmed) return null
  return /^\d{1,6}(\.\d+)?$/.test(trimmed) ? Number(trimmed) : undefined
}

export function ECheckForm({ equipmentId = '', onSaved, onCancel }: { equipmentId?: string; onSaved: (test: ElectricalTest) => void; onCancel: () => void }) {
  const id = useId()
  const [form, setForm] = useState<Form>({ ...EMPTY, equipment_id: equipmentId, check_date: today() })
  const [errors, setErrors] = useState<Partial<Record<keyof Form, string>>>({})
  // Bleibt bei jeder Wiederholung gleich, damit dieselbe Verleihsperre gilt.
  const [requestId, setRequestId] = useState(() => crypto.randomUUID())
  const hold = useHoldQuantity(form.equipment_id)
  const limits = useLimits()
  const save = useSave((input: ElectricalTestInput) => maintenanceApi.createTest(input, { id: requestId, hold_quantity: input.result === 'failed' ? hold.quantity : undefined }), 'E-Check gespeichert', onSaved)

  const values = { conductor: measured(form.conductor), insulation: measured(form.insulation), leakage: measured(form.leakage), limit: measured(form.limit) }
  const outside = outOfLimits({
    protection_conductor_resistance: values.conductor ?? null, insulation_resistance: values.insulation ?? null,
    leakage_current: values.leakage ?? null, protection_conductor_limit: values.limit ?? null,
  }, limits.data)
  const mustFail = form.visual === 'no' || form.functional === 'no' || outside.conductor || outside.insulation || outside.leakage
  const result = mustFail ? 'failed' : form.result
  const results = mustFail ? ['failed'] as const : ['passed', 'conditional', 'failed'] as const

  const change = (key: keyof Form, value: string) => {
    setForm(current => ({ ...current, [key]: value }))
    setErrors(current => ({ ...current, [key]: undefined }))
  }
  const bind = (key: keyof Form) => ({
    id: `${id}-${key}`, value: form[key], error: errors[key],
    onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => change(key, event.target.value),
  })
  const guide = (isOutside: boolean, hint: string) => !limits.data ? undefined : isOutside ? `Außerhalb des Richtwerts (${hint})` : `Richtwert ${hint}`

  function submit(event: React.FormEvent) {
    event.preventDefault()
    const found: typeof errors = {}
    if (!form.equipment_id) found.equipment_id = 'Bitte ein Gerät auswählen.'
    if (!form.check_date) found.check_date = 'Prüfdatum ist erforderlich.'
    else if (form.check_date > today()) found.check_date = 'Das Prüfdatum darf nicht in der Zukunft liegen.'
    if (form.next_check_date && form.next_check_date <= form.check_date) found.next_check_date = 'Muss nach dem Prüfdatum liegen.'
    if (!form.test_standard) found.test_standard = 'Bitte die Prüfnorm auswählen.'
    if (!form.performed_by.trim()) found.performed_by = 'Bitte den Namen des Prüfers angeben.'
    if (!form.visual) found.visual = 'Bitte das Ergebnis der Sichtprüfung angeben.'
    if (!form.functional) found.functional = 'Bitte das Ergebnis der Funktionsprüfung angeben.'
    for (const key of ['conductor', 'insulation', 'leakage', 'limit'] as const) if (values[key] === undefined) found[key] = 'Bitte eine Zahl eingeben, zum Beispiel 0,25.'
    if (values.limit != null && !form.limit_reason.trim()) found.limit_reason = 'Bitte begründen, zum Beispiel mit der Leitungslänge.'
    if (!result) found.result = 'Bitte das Prüfergebnis auswählen.'
    if (result === 'passed' && values.conductor === null && values.insulation === null && values.leakage === null) found.result = 'Ohne Messwert ist höchstens „Bedingt bestanden“ möglich.'
    if (result === 'conditional' && !form.notes.trim()) found.notes = 'Bitte die Auflagen nennen.'
    setErrors(found)
    if (Object.keys(found).length || !form.test_standard || (result === 'failed' && hold.error)) return
    save.mutate({
      equipment_id: form.equipment_id, check_date: form.check_date, next_check_date: form.next_check_date,
      result: result as ElectricalTestInput['result'], test_standard: form.test_standard,
      performed_by: form.performed_by.trim(), measuring_device: form.measuring_device.trim(),
      visual_inspection_ok: form.visual === 'yes', functional_test_ok: form.functional === 'yes',
      protection_conductor_resistance: values.conductor ?? null, insulation_resistance: values.insulation ?? null, leakage_current: values.leakage ?? null,
      protection_conductor_limit: values.limit ?? null, limit_reason: values.limit != null ? form.limit_reason.trim() : '', notes: form.notes.trim(),
    })
  }

  const l = limits.data
  return (
    <form onSubmit={submit} noValidate>
      {save.error ? <Alert>{wireError(save.error)}</Alert> : null}
      <EquipmentPicker value={form.equipment_id} onChange={value => { change('equipment_id', value); setRequestId(crypto.randomUUID()) }} error={errors.equipment_id} />
      <div className="module-grid">
        <Input type="date" label="Prüfdatum *" max={today()} {...bind('check_date')} />
        <Input type="date" label="Nächster Prüftermin" helperText="Ohne Termin erscheint das Gerät nicht als überfällig." {...bind('next_check_date')} />
        <Select label="Prüfnorm *" placeholder="Bitte auswählen" options={(Object.keys(STANDARD_LABELS) as TestStandard[]).map(value => ({ value, label: STANDARD_LABELS[value] }))} {...bind('test_standard')} />
        <Input label="Prüfer *" maxLength={120} {...bind('performed_by')} />
        <Input label="Messgerät" maxLength={120} {...bind('measuring_device')} />
        <Select label="Sichtprüfung *" placeholder="Bitte auswählen" options={ANSWERS} {...bind('visual')} />
        <Select label="Funktionsprüfung *" placeholder="Bitte auswählen" options={ANSWERS} {...bind('functional')} />
      </div>

      <h3>Messwerte</h3>
      <p className="module-hint">
        Die Richtwerte gelten für übliche Geräte mit kurzer Anschlussleitung. Je nach Bauart, Schutzklasse und Leitungslänge gelten andere Werte,
        zum Beispiel beim Schutzleiter langer Verlängerungen. Den maßgeblichen Wert legt die prüfende Fachkraft fest.
      </p>
      {limits.error ? <Alert>Die Richtwerte konnten nicht geladen werden. Der Dienst prüft die Messwerte beim Speichern.</Alert> : null}
      <div className="module-grid">
        <Input inputMode="decimal" label="Schutzleiterwiderstand (Ohm)" {...bind('conductor')} helperText={guide(outside.conductor, `höchstens ${formatNumber(values.limit ?? l?.protection_conductor_max_ohm ?? 0)} Ohm`)} />
        <Input inputMode="decimal" label="Isolationswiderstand (MOhm)" {...bind('insulation')} helperText={guide(outside.insulation, `mindestens ${formatNumber(l?.insulation_min_mohm ?? 0)} MOhm`)} />
        <Input inputMode="decimal" label="Ableitstrom (mA)" {...bind('leakage')} helperText={guide(outside.leakage, `höchstens ${formatNumber(l?.leakage_current_max_ma ?? 0)} mA`)} />
        <Input inputMode="decimal" label="Abweichender Schutzleiter-Grenzwert (Ohm)" {...bind('limit')} helperText={l && `Nur bei Bedarf, höchstens ${formatNumber(l.protection_conductor_custom_max_ohm)} Ohm`} />
        {form.limit.trim() && <Input label="Begründung des Grenzwerts *" maxLength={300} {...bind('limit_reason')} />}
      </div>

      <h3>Ergebnis</h3>
      <Select label="Prüfergebnis *" placeholder="Bitte auswählen" options={results.map(value => ({ value, label: RESULT_LABELS[value] }))} {...bind('result')} value={result} disabled={mustFail} />
      {mustFail && <Alert>Eine Prüfung ist nicht in Ordnung oder ein Messwert liegt außerhalb. Das Ergebnis lautet deshalb „Nicht bestanden“.</Alert>}
      {result === 'failed' && <><p className="module-hint">Beim Speichern wird das Gerät für den Verleih gesperrt.</p><HoldQuantityField hold={hold} /></>}
      {result === 'conditional' && <Alert>„Bedingt bestanden“ sperrt das Gerät nicht. Es darf nur mit den genannten Auflagen verliehen werden.</Alert>}
      <TextArea id={`${id}-notes`} label="Bemerkungen und Auflagen" rows={3} value={form.notes} onChange={event => change('notes', event.target.value)} error={errors.notes} />
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onCancel} disabled={save.isPending}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'E-Check speichern'}</button>
      </div>
    </form>
  )
}
