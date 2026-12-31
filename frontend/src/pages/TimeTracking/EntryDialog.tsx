import { useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { wireError } from '../../services/moduleWire'
import { timeApi } from '../../services/timeTracking'
import { fromLocalInput, toLocalInput } from '../../services/transport'
import type { TimeEntry, TimeEntryInput } from '../../types/crew'
import { useMembers, useProjectNames, useTimeMutation } from './useTimes'
import { WorkFields, workInput, type Work } from './WorkFields'
import '../../styles/modulePage.scss'

interface Props {
  /** Vorhandener Eintrag zum Korrigieren; ohne ihn wird nachgetragen. */
  entry?: TimeEntry
  /** Feste oder vorausgewählte Person. */
  memberId: string
  choosePerson?: boolean
  onClose: () => void
}

/** Unveränderte Minutenangaben behalten die genaue Uhrzeit auf die Sekunde. */
const exactTime = (input: string, original?: string | null) => original && toLocalInput(original) === input ? original : fromLocalInput(input)

export function EntryDialog({ entry, memberId, choosePerson = false, onClose }: Props) {
  const projectName = useProjectNames([entry?.project_id ?? null])
  const members = useMembers(choosePerson)
  const [person, setPerson] = useState(memberId)
  const [work, setWork] = useState<Work>({
    assignmentId: entry?.assignment_id ?? '', activity: entry?.activity ?? '', project: entry?.project_id && !entry.assignment_id ? { id: entry.project_id, name: '' } : null,
  })
  const [start, setStart] = useState(toLocalInput(entry?.check_in_time ?? null))
  const [end, setEnd] = useState(toLocalInput(entry?.check_out_time ?? null))
  const [pause, setPause] = useState(String(entry?.break_minutes ?? 0))
  const [notes, setNotes] = useState(entry?.notes ?? '')
  const [reason, setReason] = useState('')
  const running = entry?.status === 'active'

  const save = useTimeMutation(() => {
    const check_in_time = exactTime(start, entry?.check_in_time), check_out_time = running ? null : exactTime(end, entry?.check_out_time)
    if (!person) throw new Error('Bitte eine Person auswählen.')
    if (!check_in_time || (!running && !check_out_time)) throw new Error('Bitte Beginn und Ende eintragen.')
    if (check_out_time && Date.parse(check_out_time) <= Date.parse(check_in_time)) throw new Error('Das Ende muss nach dem Beginn liegen.')
    const input: TimeEntryInput = { ...workInput(work), check_in_time, check_out_time, break_minutes: Number(pause || 0), notes: notes.trim() }
    return entry ? timeApi.correct(entry.id, input, reason.trim()) : timeApi.create(person, input)
  }, entry ? 'Zeiteintrag korrigiert' : 'Arbeitszeit nachgetragen', onClose)

  // Der Projektname wird nachgeladen; gespeichert wird nur die Kennung.
  const named: Work = work.project && !work.project.name ? { ...work, project: { ...work.project, name: projectName(work.project.id) } } : work
  return (
    <Modal isOpen onClose={onClose} title={entry ? `Zeiteintrag korrigieren: ${entry.crew_member_name}` : 'Arbeitszeit nachtragen'}>
      <form className="module-ui" onSubmit={event => { event.preventDefault(); save.mutate() }}>
        <div>
          {choosePerson && (
            <Select id="entry-person" label="Person" placeholder="Person auswählen" required value={person} error={members.error ? wireError(members.error) : undefined}
              options={(members.data ?? []).map(member => ({ value: member.id, label: member.is_active ? member.name : `${member.name} (stillgelegt)` }))}
              onChange={event => { setPerson(event.target.value); setWork(previous => ({ ...previous, assignmentId: '' })) }} />
          )}
          <div className="module-grid">
            <Input id="entry-start" type="datetime-local" label="Beginn" required value={start} onChange={event => setStart(event.target.value)} />
            {running ? <p className="module-hint">Der Eintrag läuft noch. Das Ende entsteht beim Stoppen.</p>
              : <Input id="entry-end" type="datetime-local" label="Ende" required value={end} min={start} onChange={event => setEnd(event.target.value)} />}
            <Input id="entry-break" type="number" label="Pause in Minuten" min={0} max={1440} step={1} value={pause} onChange={event => setPause(event.target.value)} />
          </div>
          <WorkFields id="entry" memberId={person} value={named} onChange={setWork} />
          <TextArea id="entry-notes" label="Notiz" rows={2} maxLength={2000} value={notes} onChange={event => setNotes(event.target.value)} />
          {entry && (
            <Input id="entry-reason" label="Grund der Korrektur" required maxLength={500} value={reason} onChange={event => setReason(event.target.value)}
              helperText="Alter und neuer Stand bleiben mit diesem Grund im Verlauf sichtbar." />
          )}
        </div>
        {save.error && <p role="alert" className="module-alert">{wireError(save.error)}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : entry ? 'Korrektur speichern' : 'Nachtragen'}</button>
        </div>
      </form>
    </Modal>
  )
}
