import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Modal } from '../../components/Modal/Modal'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { formatDay, formatMinutes, formatSpan, TIME_ACTIONS, TIME_STATUS, timeApi } from '../../services/timeTracking'
import type { TimeEntry, TimeEntryEvent, TimeValues } from '../../types/crew'
import { EntryDialog } from './EntryDialog'
import { StopButton } from './TimerCard'
import { useProjectNames, useTimeMutation } from './useTimes'
import '../../styles/modulePage.scss'
import './TimeTracking.scss'

type ProjectName = (id: string | null) => string

function changes(event: TimeEntryEvent, projectName: ProjectName): string[] {
  const { old, new: next } = event
  if (!old || !next) return next ? [`${formatDay(next.check_in_time)}, ${formatSpan(next)}, Pause ${next.break_minutes} min, ${projectName(next.project_id)}`] : []
  const lines: [string, (value: TimeValues) => string][] = [
    ['Zeit', value => `${formatDay(value.check_in_time)}, ${formatSpan(value)}`], ['Pause', value => `${value.break_minutes} min`],
    ['Projekt', value => projectName(value.project_id)], ['Tätigkeit', value => value.activity || 'leer'], ['Notiz', value => value.notes || 'leer'],
    ['Status', value => TIME_STATUS[value.status]],
  ]
  return lines.filter(([, read]) => read(old) !== read(next)).map(([label, read]) => `${label}: ${read(old)} → ${read(next)}`)
}

function HistoryDialog({ entry, onClose }: { entry: TimeEntry; onClose: () => void }) {
  const history = useQuery({ queryKey: ['time', 'history', entry.id], queryFn: () => timeApi.history(entry.id) })
  const projectName = useProjectNames((history.data ?? []).flatMap(event => [event.old?.project_id ?? null, event.new?.project_id ?? null]))
  return (
    <Modal isOpen onClose={onClose} title={`Verlauf: ${entry.crew_member_name}, ${formatDay(entry.check_in_time)}`}>
      <div className="module-ui">
        {history.error ? <p role="alert" className="module-alert">{wireError(history.error)}</p>
          : !history.data ? <p role="status">Verlauf wird geladen…</p>
            : history.data.length === 0 ? <p>Für diesen älteren Eintrag wurde noch kein Verlauf geführt.</p> : (
              <ol className="module-history" aria-label="Verlauf des Zeiteintrags">
                {history.data.map(event => (
                  <li key={event.id}>
                    <strong>{TIME_ACTIONS[event.action]}</strong>
                    {event.reason && <span>Grund: {event.reason}</span>}
                    {changes(event, projectName).map(line => <span key={line}>{line}</span>)}
                    <span>{formatDateTime(event.created_at)}{event.actor_email && ` · ${event.actor_email}`}</span>
                  </li>
                ))}
              </ol>
            )}
      </div>
    </Modal>
  )
}

function CancelDialog({ entry, onClose }: { entry: TimeEntry; onClose: () => void }) {
  const [reason, setReason] = useState('')
  const cancel = useTimeMutation(() => timeApi.cancel(entry.id, reason.trim()), 'Zeiteintrag storniert', onClose)
  return (
    <Modal isOpen onClose={onClose} title="Zeiteintrag stornieren" size="sm">
      <form className="module-ui" onSubmit={event => { event.preventDefault(); cancel.mutate() }}>
        <p>{entry.crew_member_name}, {formatDay(entry.check_in_time)}, {formatSpan(entry)}. Der Eintrag bleibt sichtbar, zählt aber nicht mehr. Das lässt sich nicht rückgängig machen.</p>
        <Input id="cancel-reason" label="Grund" required maxLength={500} value={reason} onChange={event => setReason(event.target.value)} />
        {cancel.error && <p role="alert" className="module-alert">{wireError(cancel.error)}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button>
          <button type="submit" className="btn btn--danger" disabled={cancel.isPending}>{cancel.isPending ? 'Wird storniert…' : 'Stornieren'}</button>
        </div>
      </form>
    </Modal>
  )
}

interface Props { entries: TimeEntry[]; showPerson?: boolean; canWrite: boolean; canCancel: boolean }

export function EntryTable({ entries, showPerson = false, canWrite, canCancel }: Props) {
  const [dialog, setDialog] = useState<{ kind: 'correct' | 'history' | 'cancel'; entry: TimeEntry } | null>(null)
  const projectName = useProjectNames(entries.map(entry => entry.project_id))
  const close = () => setDialog(null)
  return (
    <div className="module-ui">
      <div className="module-table-wrap">
        <table className="module-table time-table">
          <thead>
            <tr>
              <th>{showPerson ? 'Person und Tag' : 'Tag'}</th><th>Zeit</th><th>Projekt und Tätigkeit</th><th className="is-number">Pause</th><th className="is-number">Arbeitszeit</th><th>Status</th><th>Aktionen</th>
            </tr>
          </thead>
          <tbody>
            {entries.map(entry => (
              <tr key={entry.id} className={entry.status === 'cancelled' ? 'is-cancelled' : undefined}>
                <td>{showPerson && <strong>{entry.crew_member_name}</strong>}<div>{formatDay(entry.check_in_time)}</div></td>
                <td>{formatSpan(entry)}</td>
                <td>{projectName(entry.project_id)}{entry.activity && <small>{entry.activity}</small>}{entry.notes && <small>{entry.notes}</small>}</td>
                <td className="is-number">{entry.break_minutes} min</td>
                <td className="is-number">{entry.duration_minutes === null ? '–' : formatMinutes(entry.duration_minutes)}</td>
                <td>{entry.break_started_at ? 'In Pause' : TIME_STATUS[entry.status]}</td>
                <td>
                  <div className="time-row-actions">
                    {canWrite && entry.status === 'active' && <StopButton entry={entry} className="btn btn--danger btn--sm" />}
                    {canWrite && entry.status !== 'cancelled' && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setDialog({ kind: 'correct', entry })}>Korrigieren</button>}
                    <button type="button" className="btn btn--secondary btn--sm" onClick={() => setDialog({ kind: 'history', entry })}>Verlauf</button>
                    {canCancel && entry.status !== 'cancelled' && <button type="button" className="btn btn--secondary btn--sm" onClick={() => setDialog({ kind: 'cancel', entry })}>Stornieren</button>}
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {dialog?.kind === 'correct' && <EntryDialog entry={dialog.entry} memberId={dialog.entry.crew_member_id} onClose={close} />}
      {dialog?.kind === 'history' && <HistoryDialog entry={dialog.entry} onClose={close} />}
      {dialog?.kind === 'cancel' && <CancelDialog entry={dialog.entry} onClose={close} />}
    </div>
  )
}
