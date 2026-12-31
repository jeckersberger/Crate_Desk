import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { backupCopyApi, copyFailed } from '../../services/backupCopy'
import { backupApi } from '../../services/backups'
import { usePermissions } from '../../services/roles'
import '../../styles/modulePage.scss'

/** Warnt Administratoren auf der Startseite, solange eine Sicherung oder ihre Kopie scheitert. */
export function BackupNotice() {
  const { admin } = usePermissions()
  const options = { enabled: admin, staleTime: 5 * 60_000, retry: false }
  const schedule = useQuery({ queryKey: ['system', 'backups', 'schedule'], queryFn: backupApi.schedule, ...options }).data
  const copy = useQuery({ queryKey: ['system', 'backup-copy'], queryFn: backupCopyApi.get, ...options }).data
  const backupFailed = !!schedule?.last_failure_at && (!schedule.last_success_at || Date.parse(schedule.last_failure_at) > Date.parse(schedule.last_success_at))
  const failed = !!copy?.kind && copyFailed(copy)
  if (!admin || !backupFailed && !failed) return null
  return (
    <section className="module-ui" aria-label="Datensicherung">
      <div className="module-alert" role="alert">
        <strong>{backupFailed ? 'Die letzte Datensicherung ist fehlgeschlagen.' : 'Die Sicherung wurde nicht auf den zweiten Speicherort kopiert.'}</strong>{' '}
        {!backupFailed && copy?.last_error} <Link to="/settings/backups">Sicherungen ansehen</Link>
      </div>
    </section>
  )
}
