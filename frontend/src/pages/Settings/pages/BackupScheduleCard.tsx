import { useQuery } from '@tanstack/react-query'
import { CalendarClock } from 'lucide-react'
import { apiErrorMessage } from '../../../services/apiError'
import { backupApi, type BackupSchedule } from '../../../services/backups'

const formatTime = (value: string) => new Date(value).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' })

/** The last run failed when no later success has been recorded. */
function lastRunFailed(schedule: BackupSchedule): boolean {
  return !!schedule.last_failure_at && (!schedule.last_success_at || Date.parse(schedule.last_failure_at) > Date.parse(schedule.last_success_at))
}

export function BackupScheduleCard() {
  const { data: schedule, isLoading, error, refetch } = useQuery({ queryKey: ['system', 'backups', 'schedule'], queryFn: backupApi.schedule, refetchInterval: 30_000 })
  const rows: Array<[string, string]> = schedule ? [
    ['Uhrzeit', schedule.enabled ? `täglich um ${schedule.daily_time ?? '—'} Uhr (${schedule.timezone ?? 'Serverzeit'})` : 'abgeschaltet'],
    ['Nächste Sicherung', schedule.running ? 'läuft gerade' : schedule.next_run_at ? formatTime(schedule.next_run_at) : '—'],
    ['Letzter Erfolg', schedule.last_success_at ? `${formatTime(schedule.last_success_at)}${schedule.last_success_file ? ` · ${schedule.last_success_file}` : ''}` : 'noch keiner'],
    ['Letzter Fehler', schedule.last_failure_at ? formatTime(schedule.last_failure_at) : 'keiner'],
  ] : []

  return (
    <section className="sp-card" aria-label="Automatische Sicherung">
      <h3 className="sp-card__title"><CalendarClock size={18} aria-hidden /> Automatische Sicherung</h3>
      {isLoading ? <p>Stand wird geladen …</p>
        : error || !schedule ? <p role="alert">{apiErrorMessage(error, 'Der Stand konnte nicht geladen werden.')} <button className="sp-btn sp-btn--secondary" onClick={() => void refetch()}>Erneut versuchen</button></p>
        : (
          <>
            {lastRunFailed(schedule) && <p role="alert" style={{ color: 'var(--color-danger-text)' }}>Die letzte automatische Sicherung ist fehlgeschlagen. Sie wird nach einer Stunde wiederholt; die Ursache steht im Protokoll des Auth-Dienstes.</p>}
            {schedule.state_error && <p role="alert" style={{ color: 'var(--color-danger-text)' }}>Der Stand der automatischen Sicherung konnte nicht gelesen oder gespeichert werden. Bitte prüfen Sie den Sicherungsordner.</p>}
            {!schedule.enabled && <p role="status">Es werden keine Sicherungen von selbst erstellt. Einschalten lässt sich das auf dem Server mit BACKUP_DAILY_TIME (zum Beispiel 02:30).</p>}
            <div className="sp-grid">
              {rows.map(([label, value]) => <div className="sp-field" key={label}><span className="sp-label">{label}</span><span style={{ overflowWrap: 'anywhere' }}>{value}</span></div>)}
            </div>
          </>
        )}
    </section>
  )
}
