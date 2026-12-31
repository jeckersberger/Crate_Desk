import { useId, useState } from 'react'
import { Input } from '../../components/Form/Input'
import { Modal } from '../../components/Modal/Modal'
import { wireError } from '../../services/moduleWire'
import { elapsedSeconds, formatClock, formatDay, formatTime, MAX_ENTRY_MS, timeApi } from '../../services/timeTracking'
import { fromLocalInput, toLocalInput } from '../../services/transport'
import type { TimeEntry } from '../../types/crew'
import { useActiveTime, useNow, useProjectNames, useTimeMutation } from './useTimes'
import { noWork, WorkFields, workInput } from './WorkFields'
import '../../styles/modulePage.scss'
import './TimeTracking.scss'

/** Nach mehr als 24 Stunden wurde das Stoppen vergessen; dann zählt die eingetragene Endzeit. */
function ForgottenDialog({ entry, onClose }: { entry: TimeEntry; onClose: () => void }) {
  const [end, setEnd] = useState('')
  const [pause, setPause] = useState(String(entry.break_minutes))
  const stop = useTimeMutation(() => {
    const check_out_time = fromLocalInput(end)
    if (!check_out_time) throw new Error('Bitte das tatsächliche Ende eintragen.')
    return timeApi.stop(entry.crew_member_id, { check_out_time, break_minutes: Number(pause || 0) })
  }, 'Arbeitszeit gespeichert', onClose)
  return (
    <Modal isOpen onClose={onClose} title="Tatsächliches Ende eintragen" size="sm">
      <form className="module-ui" onSubmit={event => { event.preventDefault(); stop.mutate() }}>
        <p>Die Zeit läuft seit {formatDay(entry.check_in_time)}, {formatTime(entry.check_in_time)} Uhr. Ein Eintrag darf höchstens 24 Stunden lang sein.</p>
        <div>
          <Input id="forgotten-end" type="datetime-local" label="Ende" required value={end} min={toLocalInput(entry.check_in_time)}
            max={toLocalInput(new Date(Date.parse(entry.check_in_time) + MAX_ENTRY_MS).toISOString())} onChange={event => setEnd(event.target.value)} />
          <Input id="forgotten-break" type="number" label="Pause in Minuten" min={0} step={1} value={pause} onChange={event => setPause(event.target.value)} />
        </div>
        {stop.error && <p role="alert" className="module-alert">{wireError(stop.error)}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={stop.isPending}>{stop.isPending ? 'Wird gespeichert…' : 'Zeit beenden'}</button>
        </div>
      </form>
    </Modal>
  )
}

/** Beendet eine laufende Zeit, bei vergessenem Stoppen mit Rückfrage nach dem Ende. */
export function StopButton({ entry, className = 'btn btn--danger' }: { entry: TimeEntry; className?: string }) {
  const [forgotten, setForgotten] = useState(false)
  const stop = useTimeMutation(() => timeApi.stop(entry.crew_member_id), 'Arbeitszeit gespeichert')
  const start = () => Date.now() - Date.parse(entry.check_in_time) > MAX_ENTRY_MS ? setForgotten(true) : stop.mutate()
  return (
    <>
      <button type="button" className={className} disabled={stop.isPending} onClick={start}>{stop.isPending ? 'Wird gestoppt…' : 'Stoppen'}</button>
      {stop.error && <p role="alert" className="module-alert">{wireError(stop.error)}</p>}
      {forgotten && <ForgottenDialog entry={entry} onClose={() => setForgotten(false)} />}
    </>
  )
}

function Running({ entry, canWrite }: { entry: TimeEntry; canWrite: boolean }) {
  const now = useNow(!entry.break_started_at)
  const projectName = useProjectNames([entry.project_id])
  const pause = useTimeMutation(
    () => entry.break_started_at ? timeApi.endBreak(entry.crew_member_id) : timeApi.startBreak(entry.crew_member_id),
    entry.break_started_at ? 'Pause beendet' : 'Pause begonnen',
  )
  return (
    <>
      <div className="time-clock">
        <strong role="timer" aria-label="Bisherige Arbeitszeit">{formatClock(elapsedSeconds(entry, now))}</strong>
        <span>{entry.break_started_at ? `Pause seit ${formatTime(entry.break_started_at)} Uhr` : `Läuft seit ${formatDay(entry.check_in_time)}, ${formatTime(entry.check_in_time)} Uhr`}</span>
      </div>
      <p className="module-hint">{[projectName(entry.project_id), entry.activity].filter(Boolean).join(' · ')}</p>
      {pause.error && <p role="alert" className="module-alert">{wireError(pause.error)}</p>}
      {canWrite && (
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={pause.isPending} onClick={() => pause.mutate()}>
            {entry.break_started_at ? 'Weiterarbeiten' : 'Pause'}
          </button>
          <StopButton entry={entry} />
        </div>
      )}
    </>
  )
}

function StartForm({ memberId }: { memberId: string }) {
  const [work, setWork] = useState(noWork)
  const id = useId()
  const start = useTimeMutation(() => timeApi.start({ crew_member_id: memberId, ...workInput(work), notes: '' }), 'Zeiterfassung gestartet', () => setWork(noWork))
  return (
    <form onSubmit={event => { event.preventDefault(); start.mutate() }}>
      <WorkFields id={id} memberId={memberId} value={work} onChange={setWork} />
      {start.error && <p role="alert" className="module-alert">{wireError(start.error)}</p>}
      <div className="module-actions">
        <button type="submit" className="btn btn--primary" disabled={start.isPending}>{start.isPending ? 'Wird gestartet…' : 'Zeit starten'}</button>
      </div>
    </form>
  )
}

interface Props { memberId: string; title?: string; canWrite: boolean; inactive?: boolean }

/** Zeiterfassung einer Person; der Stand kommt vom Server und übersteht jeden Neustart des Browsers. */
export function TimerCard({ memberId, title = 'Zeiterfassung', canWrite, inactive = false }: Props) {
  const active = useActiveTime(memberId)
  return (
    <section className="module-ui" aria-label={title}>
      <div className="module-card time-timer">
        <h2>{title}</h2>
        {active.error ? (
          <p role="alert" className="module-alert">
            {wireError(active.error)}{' '}
            <button type="button" className="btn btn--secondary btn--sm" onClick={() => { void active.refetch() }}>Erneut laden</button>
          </p>
        ) : active.data === undefined ? <p role="status" className="module-hint">Zeiterfassung wird geladen…</p>
          : active.data ? <Running key={active.data.id} entry={active.data} canWrite={canWrite} />
            : inactive ? <p className="module-hint">Für stillgelegte Crew-Mitglieder kann keine Zeit gestartet werden.</p>
              : canWrite ? <StartForm key={memberId} memberId={memberId} /> : <p className="module-hint">Es läuft keine Zeiterfassung.</p>}
      </div>
    </section>
  )
}
