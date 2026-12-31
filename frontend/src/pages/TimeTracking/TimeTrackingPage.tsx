import { useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { ProjectSelect, type ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { crewApi } from '../../services/crew'
import { wireError } from '../../services/moduleWire'
import { localCalendarDate } from '../../services/projectReads'
import { usePermissions } from '../../services/roles'
import { formatMinutes, timeApi } from '../../services/timeTracking'
import { AbsenceTable } from '../Crew/AbsenceTable'
import { EntryDialog } from './EntryDialog'
import { EntryTable } from './EntryTable'
import { TimerCard } from './TimerCard'
import { TimeTotals } from './TimeTotals'
import { useMembers, useOwnMember } from './useTimes'
import '../../styles/modulePage.scss'
import './TimeTracking.scss'

type Tab = 'entries' | 'totals' | 'absences'
const TABS: Record<Tab, string> = { entries: 'Einträge', totals: 'Summen', absences: 'Abwesenheiten' }

const day = (year: number, month: number, date: number) => localCalendarDate(new Date(year, month, date))
const thisWeek = (now: Date) => week(now, 0)
const PERIODS: [string, (now: Date) => { from: string; to: string }][] = [
  ['Diese Woche', thisWeek],
  ['Letzte Woche', now => week(now, -7)],
  ['Dieser Monat', now => ({ from: day(now.getFullYear(), now.getMonth(), 1), to: day(now.getFullYear(), now.getMonth() + 1, 0) })],
  ['Letzter Monat', now => ({ from: day(now.getFullYear(), now.getMonth() - 1, 1), to: day(now.getFullYear(), now.getMonth(), 0) })],
]
function week(now: Date, offset: number) {
  const monday = now.getDate() - (now.getDay() + 6) % 7 + offset
  return { from: day(now.getFullYear(), now.getMonth(), monday), to: day(now.getFullYear(), now.getMonth(), monday + 6) }
}

function TimeTrackingPage() {
  const { manage, write } = usePermissions()
  const own = useOwnMember()
  const members = useMembers(manage)
  const [memberId, setMemberId] = useState('')
  const [project, setProject] = useState<ProjectChoice | null>(null)
  const [period, setPeriod] = useState(() => thisWeek(new Date()))
  const [tab, setTab] = useState<Tab>('entries')
  const [adding, setAdding] = useState(false)

  const person = manage ? memberId : own.data?.id ?? ''
  const timerPerson = person || own.data?.id || ''
  const timerMember = members.data?.find(member => member.id === timerPerson)
  const validPeriod = !!period.from && !!period.to && period.from <= period.to
  const enabled = validPeriod && (manage || !!own.data)
  const filter = { ...period, member_id: person || undefined, project_id: project?.id }
  const entries = useQuery({ queryKey: ['time', 'entries', filter], queryFn: () => timeApi.list(filter), enabled, staleTime: 0 })
  const summary = useQuery({ queryKey: ['time', 'summary', filter], queryFn: () => timeApi.summary(filter), enabled, staleTime: 0 })
  const absenceFilter = { start: period.from, end: period.to, crew_member_id: person || undefined }
  const absences = useQuery({ queryKey: ['crew', 'absences', absenceFilter], queryFn: () => crewApi.listAbsences(absenceFilter), enabled: enabled && tab === 'absences' })
  const download = useMutation({ mutationFn: () => timeApi.exportCsv(filter) })
  const error = own.error ?? members.error ?? (tab === 'absences' ? absences.error : entries.error ?? summary.error)
  const reload = () => { for (const query of [own, members, entries, summary, absences]) if (query.error) void query.refetch() }

  return (
    <div className="module-ui">
      <header className="module-head">
        <div>
          <h1>Zeiterfassung</h1>
          <p className="module-hint">{manage ? 'Arbeitszeiten der Crew erfassen, korrigieren und auswerten' : 'Eigene Arbeitszeiten erfassen und nachsehen'}</p>
        </div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={!enabled || download.isPending} onClick={() => download.mutate()}>
            {download.isPending ? 'Wird erstellt…' : 'CSV exportieren'}
          </button>
          {write && (manage || own.data) && <button type="button" className="btn btn--primary" onClick={() => setAdding(true)}>Zeit nachtragen</button>}
        </div>
      </header>

      {download.error && <p role="alert" className="module-alert">Export nicht möglich: {wireError(download.error)}</p>}
      {error && (
        <p role="alert" className="module-alert">{wireError(error)} <button type="button" className="btn btn--secondary btn--sm" onClick={reload}>Erneut laden</button></p>
      )}
      {own.data === null && !manage && (
        <p className="module-card">Diesem Benutzerkonto ist kein Crew-Mitglied zugeordnet. Ein Administrator kann das Konto auf der Crew-Seite der Person verknüpfen.</p>
      )}

      {timerPerson ? (
        <TimerCard memberId={timerPerson} canWrite={write} inactive={(timerMember ?? own.data)?.is_active === false}
          title={timerPerson === own.data?.id ? 'Meine Zeiterfassung' : `Zeiterfassung: ${timerMember?.name ?? 'ausgewählte Person'}`} />
      ) : manage && own.data === null && <p className="module-hint">Unter „Person“ jemanden auswählen, um dessen Zeit zu starten oder zu stoppen.</p>}

      {(manage || own.data) && (
        <>
          <section className="module-card" aria-label="Filter">
            <div className="module-filters">
              {manage && (
                <Select id="time-member" label="Person" placeholder="Alle Personen" value={memberId} onChange={event => setMemberId(event.target.value)}
                  options={(members.data ?? []).map(member => ({ value: member.id, label: member.is_active ? member.name : `${member.name} (stillgelegt)` }))} />
              )}
              <ProjectSelect id="time-project" label="Projekt" placeholder="Alle Projekte" value={project} onChange={setProject} />
              <Input id="time-from" type="date" label="Von" value={period.from} onChange={event => setPeriod({ ...period, from: event.target.value })} />
              <Input id="time-to" type="date" label="Bis" value={period.to} onChange={event => setPeriod({ ...period, to: event.target.value })}
                error={validPeriod ? undefined : 'Bitte einen gültigen Zeitraum wählen.'} />
            </div>
            <div className="module-actions">
              {PERIODS.map(([label, range]) => (
                <button key={label} type="button" className="btn btn--secondary btn--sm" onClick={() => setPeriod(range(new Date()))}>{label}</button>
              ))}
            </div>
          </section>

          {summary.data && enabled && (
            <section className="module-stats" aria-label="Kennzahlen im Zeitraum">
              <div className="module-card"><span className="module-hint">Arbeitszeit</span><strong>{formatMinutes(summary.data.minutes)}</strong></div>
              <div className="module-card"><span className="module-hint">Pausen</span><strong>{formatMinutes(summary.data.break_minutes)}</strong></div>
              <div className="module-card"><span className="module-hint">Abgeschlossene Einträge</span><strong>{summary.data.entries}</strong></div>
              <div className="module-card"><span className="module-hint">Laufende Einträge</span><strong>{summary.data.running}</strong></div>
            </section>
          )}

          <div className="module-tabs" role="tablist" aria-label="Ansicht">
            {(Object.keys(TABS) as Tab[]).map(key => <button key={key} type="button" role="tab" aria-selected={tab === key} onClick={() => setTab(key)}>{TABS[key]}</button>)}
          </div>
          {tab === 'entries' && (
            entries.data?.length ? <EntryTable entries={entries.data} showPerson={manage} canWrite={write} canCancel={manage} />
              : entries.data ? <p className="module-card">Im gewählten Zeitraum sind keine Zeiten erfasst.</p>
                : enabled && !entries.error && <p role="status">Zeiteinträge werden geladen…</p>
          )}
          {tab === 'totals' && (summary.data ? <TimeTotals summary={summary.data} /> : enabled && !summary.error && <p role="status">Summen werden geladen…</p>)}
          {tab === 'absences' && (
            absences.data ? <AbsenceTable absences={absences.data} name={id => (members.data ?? []).find(member => member.id === id)?.name ?? own.data?.name ?? 'Unbekannte Person'} />
              : enabled && !absences.error && <p role="status">Abwesenheiten werden geladen…</p>
          )}
        </>
      )}
      {adding && <EntryDialog memberId={timerPerson} choosePerson={manage} onClose={() => setAdding(false)} />}
    </div>
  )
}

export default TimeTrackingPage
