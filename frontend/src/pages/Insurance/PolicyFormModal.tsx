import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Modal } from '../../components/Modal/Modal'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { centsToInput, euroToCents, insuranceApi, insuranceError } from '../../services/insurance'
import { coverageTypes, type InsurancePolicy, type PolicyInput } from '../../types/insurance'
import { toast } from '../../utils/toasts'
import { coverageLabel } from './insuranceViews'

interface PolicyFormModalProps {
  policy?: InsurancePolicy
  onClose: () => void
  onSaved: (policy: InsurancePolicy) => void
}

export function PolicyFormModal({ policy, onClose, onSaved }: PolicyFormModalProps) {
  const client = useQueryClient()
  const [form, setForm] = useState({
    name: policy?.name ?? '', provider: policy?.provider ?? '', policy_number: policy?.policy_number ?? '',
    coverage_type: policy?.coverage_type ?? 'equipment', start_date: policy?.start_date ?? '', end_date: policy?.end_date ?? '',
    coverage_amount: centsToInput(policy?.coverage_amount ?? 0), deductible: centsToInput(policy?.deductible ?? 0), premium: centsToInput(policy?.premium ?? 0),
    is_active: policy?.is_active ?? true, notes: policy?.notes ?? '',
  })
  const [problem, setProblem] = useState('')
  const field = (name: Exclude<keyof typeof form, 'is_active'>) => ({
    id: `policy-${name.replace('_', '-')}`, value: form[name],
    onChange: (event: { target: { value: string } }) => { const { value } = event.target; setForm(current => ({ ...current, [name]: value })) },
  })

  const save = useMutation({
    mutationFn: (input: PolicyInput) => policy ? insuranceApi.updatePolicy(policy.id, input) : insuranceApi.createPolicy(input),
    onSuccess: async saved => {
      toast.success(policy ? 'Police gespeichert' : 'Police angelegt', saved.name)
      await client.invalidateQueries({ queryKey: ['insurance'] })
      onSaved(saved)
    },
    onError: error => setProblem(insuranceError(error)),
  })

  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    try {
      if (!form.name.trim() || !form.provider.trim() || !form.policy_number.trim()) throw new Error('Bezeichnung, Versicherer und Policennummer sind erforderlich.')
      if (form.start_date && form.end_date && form.end_date < form.start_date) throw new Error('Das Ende der Laufzeit darf nicht vor dem Beginn liegen.')
      save.mutate({
        ...form,
        coverage_amount: euroToCents(form.coverage_amount, 'Deckungssumme'),
        deductible: euroToCents(form.deductible, 'Selbstbeteiligung'),
        premium: euroToCents(form.premium, 'Jahresprämie'),
      })
    } catch (error) {
      setProblem(insuranceError(error))
    }
  }

  // Eine ältere, hier nicht wählbare Art bleibt beim Bearbeiten erhalten.
  const types = { ...coverageTypes, [form.coverage_type]: coverageLabel(form.coverage_type) }
  const money = { type: 'number', min: 0, step: '0.01', inputMode: 'decimal', placeholder: '0,00' } as const
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={policy ? 'Police bearbeiten' : 'Neue Police'} size="lg">
      <form onSubmit={submit} noValidate>
        {problem && <div className="insurance-alert" role="alert">{problem}</div>}
        <div className="insurance-form-grid">
          <Input label="Bezeichnung *" maxLength={255} {...field('name')} />
          <Select label="Versicherungsart" options={Object.entries(types).map(([value, label]) => ({ value, label }))} {...field('coverage_type')} />
          <Input label="Versicherer *" maxLength={255} {...field('provider')} />
          <Input label="Policennummer *" maxLength={100} {...field('policy_number')} />
          <Input label="Beginn" type="date" {...field('start_date')} />
          <Input label="Ende" type="date" helperText="Leer lassen, wenn unbefristet." {...field('end_date')} />
          <Input label="Deckungssumme (€)" {...money} {...field('coverage_amount')} />
          <Input label="Selbstbeteiligung (€)" {...money} {...field('deductible')} />
          <Input label="Jahresprämie (€)" {...money} {...field('premium')} />
          <label className="insurance-checkbox">
            <input type="checkbox" checked={form.is_active} onChange={event => { const { checked } = event.target; setForm(current => ({ ...current, is_active: checked })) }} />
            Police ist in Kraft (abwählen, wenn gekündigt oder beendet)
          </label>
        </div>
        <TextArea label="Notizen" rows={3} {...field('notes')} />
        <div className="insurance-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={save.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Police speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
