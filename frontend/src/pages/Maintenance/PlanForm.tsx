import { useId, useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { maintenanceApi, today } from '../../services/maintenance'
import { translated } from '../../i18n/runtime'
import { useIndustry } from '../../services/industry'
import { wireError } from '../../services/moduleWire'
import { localCalendarDate } from '../../services/projectReads'
import type { MaintenancePlan, PlanInput } from '../../types/maintenance'
import { EquipmentPicker } from './EquipmentPicker'
import { Alert } from './maintenanceViews'
import { toLines } from './TaskForm'
import { useSave } from './useMaintenance'

const PRESETS = [[30, 'Monatlich (30 Tage)'], [91, 'Vierteljährlich (91 Tage)'], [182, 'Halbjährlich (182 Tage)'], [365, 'Jährlich (365 Tage)'], [730, 'Alle zwei Jahre (730 Tage)']] as const

function dayIn(days: number): string {
  const date = new Date()
  date.setDate(date.getDate() + days)
  return localCalendarDate(date)
}

export function PlanForm({ plan, onSaved, onCancel }: { plan?: MaintenancePlan; onSaved: (plan: MaintenancePlan) => void; onCancel: () => void }) {
  const id = useId()
  const templates = useIndustry().inspections
  const [template, setTemplate] = useState('')
  const [base] = useState(plan)
  const [form, setForm] = useState<PlanInput>({
    equipment_id: base?.equipment_id ?? '', name: base?.name ?? '', interval_days: base?.interval_days ?? 365,
    next_due_at: base ? base.next_due_at ?? '' : dayIn(365), is_active: base?.is_active ?? true, notes: base?.notes ?? '', checklist: base?.checklist ?? [],
  })
  const [interval, setInterval] = useState(String(form.interval_days))
  const [dueTouched, setDueTouched] = useState(!!base)
  const [steps, setSteps] = useState(form.checklist.join('\n'))
  const [errors, setErrors] = useState<Partial<Record<keyof PlanInput, string>>>({})
  const save = useSave(
    (input: PlanInput) => base ? maintenanceApi.updatePlan(base, input) : maintenanceApi.createPlan(input),
    base ? 'Wartungsplan gespeichert' : 'Wartungsplan erstellt', onSaved,
  )
  const change = <K extends keyof PlanInput>(key: K, value: PlanInput[K]) => {
    setForm(current => ({ ...current, [key]: value }))
    setErrors(current => ({ ...current, [key]: undefined }))
  }
  const validInterval = (value: string) => /^\d{1,4}$/.test(value) && Number(value) >= 1 && Number(value) <= 3650
  function changeInterval(value: string) {
    setInterval(value)
    setErrors(current => ({ ...current, interval_days: undefined }))
    if (!dueTouched && validInterval(value)) change('next_due_at', dayIn(Number(value)))
  }

  function choose(index: string) {
    setTemplate(index)
    const chosen = index ? templates[Number(index)] : undefined
    if (!chosen) return
    change('name', translated(chosen.name))
    changeInterval(String(chosen.days))
    setSteps(chosen.steps.map(translated).join('\n'))
  }

  function submit(event: React.FormEvent) {
    event.preventDefault()
    const found: typeof errors = {}
    if (!form.equipment_id) found.equipment_id = 'Bitte ein Gerät auswählen.'
    if (!form.name.trim()) found.name = 'Bitte einen Namen eingeben.'
    if (!validInterval(interval)) found.interval_days = 'Bitte 1 bis 3650 Tage angeben.'
    if (form.is_active && !form.next_due_at) found.next_due_at = 'Ein aktiver Plan braucht eine nächste Fälligkeit.'
    setErrors(found)
    if (!Object.keys(found).length) save.mutate({ ...form, interval_days: Number(interval), checklist: toLines(steps) })
  }

  return (
    <form onSubmit={submit} noValidate>
      {save.error ? <Alert>{wireError(save.error)}</Alert> : null}
      {!base && <EquipmentPicker value={form.equipment_id} onChange={value => change('equipment_id', value)} error={errors.equipment_id} />}
      {!base && templates.length > 0 && <Select id={`${id}-template`} label="Vorlage" value={template} placeholder="Ohne Vorlage" options={templates.map((item, index) => ({ value: String(index), label: translated(item.name) }))}
        onChange={event => choose(event.target.value)} />}
      {!base && templates.length > 0 && <p className="module-hint">Eine Vorlage füllt Name, Abstand und Checkliste aus. Der Abstand ist ein Vorschlag: Maßgeblich sind Vorschriften und Hersteller.</p>}
      <div className="module-grid">
        <Input id={`${id}-name`} label="Name des Plans *" value={form.name} maxLength={120} onChange={event => change('name', event.target.value)} error={errors.name} />
        <Select id={`${id}-preset`} label="Rhythmus" value={PRESETS.some(([days]) => String(days) === interval) ? interval : ''} placeholder="Eigenes Intervall"
          options={PRESETS.map(([value, label]) => ({ value, label }))} onChange={event => event.target.value && changeInterval(event.target.value)} />
        <Input id={`${id}-interval`} type="number" min={1} max={3650} label="Intervall in Tagen *" value={interval} onChange={event => changeInterval(event.target.value)} error={errors.interval_days} />
        <Input id={`${id}-due`} type="date" label="Nächste Fälligkeit" value={form.next_due_at} error={errors.next_due_at}
          onChange={event => { setDueTouched(true); change('next_due_at', event.target.value) }}
          helperText={form.next_due_at && form.next_due_at <= today() ? 'Bereits fällig: Die Aufgabe entsteht innerhalb weniger Minuten.' : 'An diesem Tag entsteht automatisch eine Aufgabe.'} />
      </div>
      <TextArea id={`${id}-notes`} label="Arbeitsanweisung" rows={3} value={form.notes} onChange={event => change('notes', event.target.value)} helperText="Wird als Beschreibung in jede Aufgabe übernommen." />
      <TextArea id={`${id}-steps`} label="Checkliste" rows={4} value={steps} onChange={event => setSteps(event.target.value)} helperText="Ein Prüfpunkt je Zeile" />
      <label className="maintenance-check"><input type="checkbox" checked={form.is_active} onChange={event => change('is_active', event.target.checked)} />Plan ist aktiv</label>
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onCancel} disabled={save.isPending}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : base ? 'Änderungen speichern' : 'Wartungsplan erstellen'}</button>
      </div>
    </form>
  )
}
