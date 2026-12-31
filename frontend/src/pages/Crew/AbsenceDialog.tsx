import { useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { ABSENCE_TYPES, crewApi } from '../../services/crew'
import { wireError } from '../../services/moduleWire'
import { displayCalendarDate } from '../../services/projectReads'
import type { Absence, AbsenceInput, AbsenceType, CrewMember } from '../../types/crew'
import { useCrewMutation } from './useCrew'
import '../../styles/modulePage.scss'

interface NewProps { members: CrewMember[]; memberId: string; day: string; onClose: () => void }

export function NewAbsenceDialog({ members, memberId, day, onClose }: NewProps) {
  const [form, setForm] = useState<AbsenceInput>({ crew_member_id: memberId, block_type: 'vacation', start_date: day, end_date: day, notes: '' })
  const save = useCrewMutation(() => crewApi.createAbsence({ ...form, notes: form.notes.trim() }), 'Abwesenheit eingetragen', onClose)
  const set = (change: Partial<AbsenceInput>) => setForm(previous => ({ ...previous, ...change }))
  return (
    <Modal isOpen onClose={onClose} title="Abwesenheit eintragen">
      <form className="module-ui" onSubmit={event => { event.preventDefault(); save.mutate() }}>
        <div>
          <div className="module-grid">
            <Select id="absence-member" label="Person" placeholder="Person auswählen" required value={form.crew_member_id}
              options={members.map(member => ({ value: member.id, label: member.name }))} onChange={event => set({ crew_member_id: event.target.value })} />
            <Select id="absence-type" label="Art" value={form.block_type} options={Object.entries(ABSENCE_TYPES).map(([value, label]) => ({ value, label }))}
              onChange={event => set({ block_type: event.target.value as AbsenceType })} />
            <Input id="absence-start" type="date" label="Von" required value={form.start_date}
              onChange={event => set({ start_date: event.target.value, end_date: form.end_date < event.target.value ? event.target.value : form.end_date })} />
            <Input id="absence-end" type="date" label="Bis" required min={form.start_date} value={form.end_date} onChange={event => set({ end_date: event.target.value })} />
          </div>
          <TextArea id="absence-notes" label="Notiz" rows={2} maxLength={5000} value={form.notes} onChange={event => set({ notes: event.target.value })}
            helperText="Art und Notiz sehen nur Administratoren und Manager." />
        </div>
        {save.error && <p role="alert" className="module-alert">{wireError(save.error)}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Eintragen'}</button>
        </div>
      </form>
    </Modal>
  )
}

export function AbsenceRemoval({ absence, name, onClose }: { absence: Absence; name: string; onClose: () => void }) {
  const remove = useCrewMutation(() => crewApi.deleteAbsence(absence.id), 'Abwesenheit entfernt', onClose)
  return (
    <ConfirmationDialog isOpen title={`Abwesenheit von ${name}`} confirmLabel="Abwesenheit entfernen" danger busy={remove.isPending} onClose={onClose} onConfirm={() => remove.mutate()}>
      <p>{ABSENCE_TYPES[absence.block_type]}, {displayCalendarDate(absence.start_date)} bis {displayCalendarDate(absence.end_date)}{absence.notes && `: ${absence.notes}`}</p>
      <p>Der ganze Zeitraum wird entfernt.</p>
      {remove.error && <p role="alert" className="form-error">{wireError(remove.error)}</p>}
    </ConfirmationDialog>
  )
}
