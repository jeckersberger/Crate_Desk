import { useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { centsToRate, CREW_ROLES, rateToCents, roleLabel } from '../../services/crew'
import { wireError } from '../../services/moduleWire'
import type { CrewMember, CrewMemberInput } from '../../types/crew'
import '../../styles/modulePage.scss'
import './CrewParts.scss'

interface Props {
  member?: CrewMember
  busy: boolean
  error: unknown
  submitLabel: string
  onSubmit: (input: CrewMemberInput & { is_active: boolean }) => void
  onCancel: () => void
}

export function MemberForm({ member, busy, error, submitLabel, onSubmit, onCancel }: Props) {
  const [form, setForm] = useState({
    first_name: member?.first_name ?? '', last_name: member?.last_name ?? '', email: member?.email ?? '', phone: member?.phone ?? '',
    role: member?.role ?? 'technician', rate: centsToRate(member?.hourly_rate_cents ?? 0), skills: member?.skills.join(', ') ?? '', notes: member?.notes ?? '',
  })
  const [active, setActive] = useState(member?.is_active ?? true)
  const [invalid, setInvalid] = useState<unknown>(null)
  const field = (key: keyof typeof form) => ({
    id: `member-${key}`, value: form[key], onChange: (event: { target: { value: string } }) => setForm(previous => ({ ...previous, [key]: event.target.value })),
  })
  const submit = () => {
    setInvalid(null)
    try {
      const { rate, skills, ...texts } = form
      onSubmit({ ...texts, hourly_rate_cents: rateToCents(rate), skills: skills.split(',').map(skill => skill.trim()).filter(Boolean), is_active: active })
    } catch (reason) { setInvalid(reason) }
  }
  const roles = Object.keys(CREW_ROLES)
  if (!roles.includes(form.role)) roles.push(form.role)
  const problem = invalid ?? error
  return (
    <form className="module-ui" aria-label="Crew-Mitglied" onSubmit={event => { event.preventDefault(); submit() }}>
      <div>
        <div className="module-grid">
          <Input {...field('first_name')} label="Vorname" required maxLength={255} />
          <Input {...field('last_name')} label="Nachname" required maxLength={255} />
          <Input {...field('email')} type="email" label="E-Mail" maxLength={255} helperText="Wird für Buchungsanfragen benötigt." />
          <Input {...field('phone')} type="tel" label="Telefon" maxLength={100} />
          <Select {...field('role')} label="Rolle" options={roles.map(value => ({ value, label: roleLabel(value) }))} />
          <Input {...field('rate')} inputMode="decimal" label="Stundensatz in Euro" placeholder="z. B. 35,50" />
        </div>
        <Input {...field('skills')} label="Fähigkeiten" helperText="Mehrere mit Komma trennen." />
        <TextArea {...field('notes')} label="Interne Notizen" rows={3} maxLength={5000} />
        {member && (
          <label className="crew-check"><input type="checkbox" checked={active} onChange={event => setActive(event.target.checked)} /> Aktiv und einplanbar</label>
        )}
      </div>
      {!!problem && <p role="alert" className="module-alert">{wireError(problem)}</p>}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onCancel}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={busy}>{busy ? 'Wird gespeichert…' : submitLabel}</button>
      </div>
    </form>
  )
}
