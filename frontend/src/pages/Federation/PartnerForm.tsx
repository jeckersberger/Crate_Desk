import { useState, type FormEvent } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { federationService } from '../../services/federation'
import { wireError } from '../../services/moduleWire'
import { partnerStatusLabels, type Partner, type PartnerInput } from '../../types/federation'
import { toast } from '../../utils/toasts'

const empty: PartnerInput = { partner_name: '', contact_name: '', email: '', phone: '', address: '', partner_url: '', status: 'active', notes: '' }

export function PartnerForm({ partner, onClose }: { partner?: Partner; onClose: () => void }) {
  const client = useQueryClient()
  const [form, setForm] = useState<PartnerInput>(() => {
    if (!partner) return empty
    const { id: _id, ...input } = partner
    return input
  })
  const [problem, setProblem] = useState('')
  const field = (name: keyof PartnerInput) => ({
    id: `partner-${name}`, value: form[name],
    onChange: (event: { target: { value: string } }) => { const { value } = event.target; setForm(current => ({ ...current, [name]: value })) },
  })
  const save = useMutation({
    mutationFn: () => federationService.savePartner(form, partner?.id),
    onSuccess: async saved => {
      toast.success(partner ? 'Partnerfirma gespeichert' : 'Partnerfirma angelegt', saved.partner_name)
      await client.invalidateQueries({ queryKey: ['federation'] })
      onClose()
    },
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    if (!form.partner_name.trim()) return setProblem('Bitte einen Firmennamen angeben.')
    setProblem('')
    save.mutate()
  }

  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={partner ? 'Partnerfirma bearbeiten' : 'Partnerfirma anlegen'} size="lg">
      <form className="module-ui" onSubmit={submit} noValidate>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        <div>
          <div className="module-grid">
            <Input label="Firma *" maxLength={255} {...field('partner_name')} />
            <Input label="Ansprechpartner" maxLength={255} {...field('contact_name')} />
            <Input label="E-Mail" type="email" maxLength={254} {...field('email')} />
            <Input label="Telefon" type="tel" maxLength={100} {...field('phone')} />
            <Input label="Webseite" type="url" maxLength={500} placeholder="https://" {...field('partner_url')} />
            <Select label="Status" options={Object.entries(partnerStatusLabels).map(([value, label]) => ({ value, label }))} {...field('status')} />
          </div>
          <TextArea label="Adresse" rows={2} maxLength={1000} {...field('address')} />
          <TextArea label="Notizen" rows={3} maxLength={5000} {...field('notes')} />
          <p className="module-hint">Neue Zumietungen sind nur bei aktiven Partnerfirmen möglich. Eine Verbindung ruht, solange die Partnerfirma nicht aktiv ist.</p>
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={save.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
