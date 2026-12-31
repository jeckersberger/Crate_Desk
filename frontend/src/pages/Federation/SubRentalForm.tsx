import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { ProjectSelect, type ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { centsToPrice, federationService, priceToCents } from '../../services/federation'
import { wireError } from '../../services/moduleWire'
import { validCalendarDate } from '../../services/projectReads'
import type { SubRental, SubRentalInput } from '../../types/federation'
import { toast } from '../../utils/toasts'

interface SubRentalFormProps {
  rental?: SubRental
  /** Vorbelegung aus einem Engpass. */
  preset?: { item_description: string; quantity: number; equipment_id?: string; start_date?: string; end_date?: string; project?: ProjectChoice | null }
  onClose: () => void
  onSaved: (rental: SubRental) => void
}

const projectDay = (value?: string) => { const day = value?.slice(0, 10); return validCalendarDate(day) ? day : '' }

export function SubRentalForm({ rental, preset, onClose, onSaved }: SubRentalFormProps) {
  const client = useQueryClient()
  const partners = useQuery({ queryKey: ['federation', 'partners'], queryFn: federationService.partners })
  const [form, setForm] = useState({
    partner_id: rental?.partner_id ?? '', item_description: rental?.item_description ?? preset?.item_description ?? '',
    quantity: String(rental?.quantity ?? preset?.quantity ?? 1), start_date: rental?.start_date ?? preset?.start_date ?? '', end_date: rental?.end_date ?? preset?.end_date ?? '',
    price: centsToPrice(rental?.total_cost ?? null), notes: rental?.notes ?? '',
  })
  const [project, setProject] = useState<ProjectChoice | null>(rental?.project_id ? { id: rental.project_id, name: rental.project_name || 'Gespeichertes Projekt' } : preset?.project ?? null)
  const [problem, setProblem] = useState('')
  const field = (name: keyof typeof form) => ({
    id: `rental-${name}`, value: form[name],
    onChange: (event: { target: { value: string } }) => { const { value } = event.target; setForm(current => ({ ...current, [name]: value })) },
  })
  const chooseProject = (next: ProjectChoice | null) => {
    setProject(next)
    // Leere Termine aus dem Projekt übernehmen; eigene Eingaben bleiben stehen.
    if (next) setForm(current => ({ ...current, start_date: current.start_date || projectDay(next.start_date), end_date: current.end_date || projectDay(next.end_date) }))
  }

  const save = useMutation({
    mutationFn: (input: SubRentalInput) => rental ? federationService.updateSubRental(rental, input) : federationService.createSubRental(input),
    onSuccess: async saved => {
      toast.success(rental ? 'Zumietung gespeichert' : 'Zumietung angelegt', saved.item_description)
      await client.invalidateQueries({ queryKey: ['federation'] })
      onSaved(saved)
    },
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    try {
      const quantity = Number(form.quantity)
      if (!form.partner_id) throw new Error('Bitte eine Partnerfirma auswählen.')
      if (!form.item_description.trim()) throw new Error('Bitte das benötigte Material angeben.')
      if (!Number.isInteger(quantity) || quantity < 1) throw new Error('Bitte eine ganze Menge ab 1 angeben.')
      if (!validCalendarDate(form.start_date) || !validCalendarDate(form.end_date) || form.end_date < form.start_date) throw new Error('Bitte einen gültigen Zeitraum angeben.')
      save.mutate({
        partner_id: form.partner_id, item_description: form.item_description.trim(), quantity, equipment_id: rental ? rental.equipment_id : preset?.equipment_id ?? null, project_id: project?.id ?? null,
        start_date: form.start_date, end_date: form.end_date, total_cost: priceToCents(form.price), notes: form.notes.trim(),
      })
    } catch (error) {
      setProblem(wireError(error))
    }
  }

  // Der bisherige Partner bleibt wählbar, auch wenn er inzwischen inaktiv ist.
  const choices = (partners.data ?? []).filter(partner => partner.status === 'active' || partner.id === rental?.partner_id)
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title={rental ? 'Zumietung bearbeiten' : 'Zumietung anlegen'} size="lg">
      <form className="module-ui" onSubmit={submit} noValidate>
        {problem && <div className="module-alert" role="alert">{problem}</div>}
        {partners.data && choices.length === 0 && <p className="module-hint">Es gibt noch keine aktive Partnerfirma. Legen Sie zuerst unter „Partnerfirmen“ einen Verleiher an.</p>}
        <div>
          <Select label="Partnerfirma *" placeholder={partners.isPending ? 'Wird geladen…' : 'Bitte wählen'} error={partners.error ? wireError(partners.error) : undefined}
            options={choices.map(partner => ({ value: partner.id, label: partner.partner_name }))} {...field('partner_id')} />
          <Input label="Material *" maxLength={500} {...field('item_description')} />
          <div className="module-grid">
            <Input label="Menge *" type="number" min={1} step={1} {...field('quantity')} />
            <Input label="Gesamtpreis netto (€)" inputMode="decimal" placeholder="Leer = Preis offen" {...field('price')} />
            <ProjectSelect id="rental-project" label="Projekt" value={project} onChange={chooseProject} />
            <Input label="Von *" type="date" {...field('start_date')} />
            <Input label="Bis *" type="date" {...field('end_date')} />
          </div>
          <TextArea label="Notizen" rows={3} maxLength={5000} {...field('notes')} />
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={save.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending || !partners.data}>{save.isPending ? 'Wird gespeichert…' : 'Zumietung speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
