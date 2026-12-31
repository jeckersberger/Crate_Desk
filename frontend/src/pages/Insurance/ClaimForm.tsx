import { useState, type FormEvent } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { localCalendarDate } from '../../services/projectReads'
import { centsToInput, euroToCents, formatCents, insuranceError } from '../../services/insurance'
import { damageTypes, type ClaimInput, type InsuranceClaim, type InsurancePolicy } from '../../types/insurance'
import { displayDate, policyLabel } from './insuranceViews'
import { SearchSelect } from './SearchSelect'

export type ClaimFormValues = Omit<ClaimInput, 'notes'> & { notes?: string }

interface ClaimFormProps {
  /** Vorhandener Fall; die Police bleibt dann unverändert und Notizen haben einen eigenen Bereich. */
  claim?: InsuranceClaim
  policies: InsurancePolicy[]
  initialPolicyId?: string
  busy: boolean
  serverError?: string
  submitLabel: string
  onSubmit: (policyId: string, values: ClaimFormValues) => void
  onCancel: () => void
}

export function ClaimForm({ claim, policies, initialPolicyId = '', busy, serverError, submitLabel, onSubmit, onCancel }: ClaimFormProps) {
  const [form, setForm] = useState({
    policy_id: claim?.policy_id ?? initialPolicyId, equipment_id: claim?.equipment_id ?? '', project_id: claim?.project_id ?? '',
    claim_number: claim?.claim_number ?? '', incident_date: claim ? claim.incident_date ?? '' : localCalendarDate(new Date()), damage_type: claim?.damage_type ?? 'damage',
    description: claim?.description ?? '', damage_amount: centsToInput(claim?.damage_amount ?? 0), claim_amount: centsToInput(claim?.claim_amount ?? 0), notes: '',
  })
  const [problem, setProblem] = useState('')
  const set = (name: keyof typeof form, value: string) => setForm(current => ({ ...current, [name]: value }))
  const field = (name: keyof typeof form) => ({
    id: `claim-${name.replace('_', '-')}`, value: form[name], onChange: (event: { target: { value: string } }) => set(name, event.target.value),
  })

  const policy = policies.find(item => item.id === form.policy_id)
  const outsideTerm = !!policy && !!form.incident_date &&
    (!!policy.start_date && form.incident_date < policy.start_date || !!policy.end_date && form.incident_date > policy.end_date)
  let claimable: number | null = null
  try {
    const remaining = euroToCents(form.damage_amount, 'Schadenshöhe') - (policy?.deductible ?? 0)
    if (policy && remaining > 0) claimable = remaining
  } catch { /* Die Eingabe wird beim Absenden gemeldet. */ }

  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    try {
      if (!form.policy_id) throw new Error('Bitte eine Police auswählen.')
      if (!form.incident_date) throw new Error('Das Schadensdatum ist erforderlich.')
      if (form.incident_date > localCalendarDate(new Date())) throw new Error('Das Schadensdatum darf nicht in der Zukunft liegen.')
      if (!form.description.trim()) throw new Error('Die Beschreibung ist erforderlich.')
      const { policy_id, notes, ...values } = form
      onSubmit(policy_id, {
        ...values, ...(claim ? {} : { notes }),
        damage_amount: euroToCents(form.damage_amount, 'Schadenshöhe'), claim_amount: euroToCents(form.claim_amount, 'Geforderter Betrag'),
      })
    } catch (error) {
      setProblem(insuranceError(error))
    }
  }

  const money = { type: 'number', min: 0, step: '0.01', inputMode: 'decimal', placeholder: '0,00' } as const
  return (
    <form onSubmit={submit} noValidate>
      {(problem || serverError) && <div className="insurance-alert" role="alert">{problem || serverError}</div>}
      <div className="insurance-form-grid">
        {!claim && <Select label="Police *" placeholder="Police auswählen" options={policies.map(item => ({ value: item.id, label: policyLabel(item) }))} {...field('policy_id')} />}
        <Input label="Schadensdatum *" type="date" max={localCalendarDate(new Date())} {...field('incident_date')} />
        <SearchSelect id="claim-equipment-id" source="equipment" label="Gerät" placeholder="Ohne Gerät" value={form.equipment_id} valueLabel={claim?.equipment_name} onChange={id => set('equipment_id', id)} />
        <SearchSelect id="claim-project-id" source="project" label="Projekt" placeholder="Ohne Projekt" value={form.project_id} valueLabel={claim?.project_name} onChange={id => set('project_id', id)} />
        <Select label="Schadensart" options={Object.entries(damageTypes).map(([value, label]) => ({ value, label }))} {...field('damage_type')} />
        <Input label="Schadennummer der Versicherung" maxLength={100} helperText="Kann später ergänzt werden." {...field('claim_number')} />
        <Input label="Schadenshöhe (€)" {...money} {...field('damage_amount')} />
        <Input label="Geforderter Betrag (€)" helperText="Spätestens beim Einreichen erforderlich." {...money} {...field('claim_amount')} />
      </div>
      {outsideTerm && policy && (
        <div className="insurance-alert insurance-alert--warning" role="status">
          Das Schadensdatum liegt außerhalb der Laufzeit dieser Police ({displayDate(policy.start_date)} bis {policy.end_date ? displayDate(policy.end_date) : 'unbefristet'}).
        </div>
      )}
      {policy && (
        <p className="insurance-hint">
          Selbstbeteiligung: {formatCents(policy.deductible)}.{' '}
          {claimable !== null && <button type="button" className="insurance-link" onClick={() => set('claim_amount', centsToInput(claimable))}>{formatCents(claimable)} als geforderten Betrag übernehmen</button>}
        </p>
      )}
      <TextArea label="Beschreibung *" rows={5} {...field('description')} />
      {!claim && <TextArea label="Interne Notizen" rows={3} {...field('notes')} />}
      <div className="insurance-actions">
        <button type="button" className="btn btn--secondary" onClick={onCancel} disabled={busy}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={busy}>{busy ? 'Wird gespeichert…' : submitLabel}</button>
      </div>
    </form>
  )
}
