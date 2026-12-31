import { useState } from 'react'
import { Input } from '../../../components/Form/Input'
import { Select } from '../../../components/Form/Select'
import { Modal } from '../../../components/Modal/Modal'
import { crewApi, POSITIONS, roleLabel } from '../../../services/crew'
import { errorCode, wireError } from '../../../services/moduleWire'
import type { CrewMember } from '../../../types/crew'
import type { Project } from '../../../types/project'
import { useCrewMutation } from '../../Crew/useCrew'
import { PeriodFields } from '../../Federation/loans/PeriodFields'
import { readPeriod } from '../../Federation/loans/period'
import '../../../styles/modulePage.scss'

export function CrewAssignmentDialog({ project, members, onClose }: { project: Project; members: CrewMember[]; onClose: () => void }) {
  const [form, setForm] = useState({ member: '', role: '', hours: '', place: '' })
  const [period, setPeriod] = useState({ from: project.start_date.slice(0, 10), fromTime: '', until: project.end_date.slice(0, 10), untilTime: '' })
  const set = (key: keyof typeof form) => (event: { target: { value: string } }) => setForm(previous => ({ ...previous, [key]: event.target.value }))
  const save = useCrewMutation(async (allowOverlap: boolean) => {
    const { from, until } = readPeriod(period), exact = period.fromTime || period.untilTime
    return crewApi.createAssignment(form.member, {
      project_id: project.id, role: form.role, hours_planned: Number(form.hours || 0), ...(form.place.trim() && exact && { place: form.place.trim() }),
      ...(exact ? { starts_at: from, ends_at: until } : { start_date: period.from, end_date: period.until }), ...(allowOverlap && { allow_overlap: true }),
    })
  }, 'Einsatz eingetragen', onClose)
  const busyDay = errorCode(save.error) === 'MEMBER_BUSY_DAY'
  const active = members.filter(member => member.is_active)
  return (
    <Modal isOpen onClose={onClose} title="Crew-Position hinzufügen">
      <form className="module-ui" onSubmit={event => { event.preventDefault(); save.mutate(false) }} onChange={() => { if (save.error) save.reset() }}>
        <div>
          <Select id="assignment-member" label="Crew-Mitglied" placeholder="Person auswählen" required value={form.member} onChange={set('member')}
            options={active.map(member => ({ value: member.id, label: `${member.name} (${roleLabel(member.role)})` }))} />
          {active.length === 0 && <p className="module-hint">Es gibt noch keine aktiven Crew-Mitglieder. Sie werden auf der Crew-Seite angelegt.</p>}
          <Select id="assignment-role" label="Position" placeholder="Position auswählen" required value={form.role} onChange={set('role')} options={POSITIONS.map(value => ({ value, label: value }))} />
          <PeriodFields id="assignment" value={period} onChange={setPeriod} />
          <p className="module-hint">Mit Uhrzeit kann eine Person am selben Tag mehrere Einsätze haben, ohne dass sie sich überschneiden.</p>
          <div className="module-grid">
            <Input id="assignment-hours" type="number" label="Geplante Stunden" min={0} step="0.25" value={form.hours} onChange={set('hours')} />
            {(period.fromTime || period.untilTime) && <Input id="assignment-place" label="Ort" maxLength={300} value={form.place} onChange={set('place')} />}
          </div>
        </div>
        {save.error && <p role="alert" className="module-alert">{wireError(save.error)}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button>
          {busyDay && <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={() => save.mutate(true)}>Trotzdem einteilen</button>}
          <button type="submit" className="btn btn--primary" disabled={save.isPending || busyDay}>{save.isPending ? 'Wird gespeichert…' : 'Hinzufügen'}</button>
        </div>
      </form>
    </Modal>
  )
}
