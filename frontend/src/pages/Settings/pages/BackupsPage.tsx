import { useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, HardDrive, Shield, Trash2, Upload } from 'lucide-react'
import { Modal } from '../../../components/Modal/Modal'
import { SkeletonCard } from '../../../components/Skeleton/SkeletonLoader'
import { apiErrorMessage } from '../../../services/apiError'
import { backupApi } from '../../../services/backups'
import { usePermissions } from '../../../services/roles'
import { useNotificationStore } from '../../../stores/notificationStore'
import { BackupAdvice } from './BackupAdvice'
import { BackupCopyCard } from './BackupCopyCard'
import { BackupScheduleCard } from './BackupScheduleCard'
import '../Settings.scss'

const formatTime = (value: string) => new Date(value).toLocaleString('de-DE', { dateStyle: 'medium', timeStyle: 'short' })

function BackupsPage() {
  const queryClient = useQueryClient()
  const { admin } = usePermissions()
  const notify = useNotificationStore(state => state.addNotification)
  const [deleting, setDeleting] = useState<string | null>(null)
  const [file, setFile] = useState<File | null>(null)
  const input = useRef<HTMLInputElement>(null)

  const { data: backups = [], isLoading, error, refetch } = useQuery({ queryKey: ['system', 'backups'], queryFn: backupApi.list, refetchInterval: 30_000, enabled: admin })
  const refresh = () => queryClient.invalidateQueries({ queryKey: ['system', 'backups'] })
  const report = (fallback: string) => (failure: unknown) => notify(apiErrorMessage(failure, fallback), 'error')

  const create = useMutation({
    mutationFn: backupApi.create,
    onSuccess: entry => { notify(`Sicherung „${entry.filename}“ wurde erstellt.`, 'success'); return refresh() },
    onError: report('Die Sicherung konnte nicht erstellt werden.'),
  })
  const remove = useMutation({
    mutationFn: backupApi.remove,
    onSuccess: () => { setDeleting(null); notify('Die Sicherung wurde gelöscht.', 'success'); return refresh() },
    onError: report('Die Sicherung konnte nicht gelöscht werden.'),
  })
  const upload = useMutation({
    mutationFn: backupApi.upload,
    onSuccess: entry => {
      notify(`„${entry.filename}“ wurde importiert.`, 'success')
      setFile(null)
      if (input.current) input.current.value = ''
      return refresh()
    },
    onError: report('Die Sicherung konnte nicht importiert werden.'),
  })
  const download = useMutation({ mutationFn: backupApi.download, onError: () => notify('Die Sicherung konnte nicht heruntergeladen werden.', 'error') })

  const header = (
    <div className="sp-header">
      <h1>Sicherungen</h1>
      <p>Sicherungen erstellen, herunterladen und für Wiederherstellungen im Wartungsmodus verwalten.</p>
    </div>
  )
  if (!admin) return <div className="sp-page">{header}<p role="alert">Sicherungen kann nur ein Administrator verwalten.</p></div>
  if (isLoading) return <div className="sp-page">{header}<SkeletonCard count={3} /></div>

  return (
    <div className="sp-page">
      {header}
      <BackupScheduleCard />
      <BackupCopyCard />
      <BackupAdvice />

      <div className="sp-card">
        <h3 className="sp-card__title"><Shield size={18} aria-hidden /> Sicherung von Hand</h3>
        <p>Sichert alle Datenbanken von CrateDesk, auch angehängte Dateien. Das kann einige Minuten dauern.</p>
        <button className="sp-btn sp-btn--primary" onClick={() => create.mutate()} disabled={create.isPending}>{create.isPending ? 'Sicherung läuft …' : 'Jetzt sichern'}</button>
      </div>

      <div className="sp-card">
        <h3 className="sp-card__title"><HardDrive size={18} aria-hidden /> Vorhandene Sicherungen{error ? '' : ` (${backups.length})`}</h3>
        {error ? <p role="alert">{apiErrorMessage(error, 'Die Sicherungen konnten nicht geladen werden.')} <button className="sp-btn sp-btn--secondary" onClick={() => void refetch()}>Erneut versuchen</button></p>
          : backups.length === 0 ? <p className="sp-empty">Noch keine Sicherungen vorhanden.</p>
          : (
            <div style={{ overflowX: 'auto' }}>
              <table className="sp-table">
                <thead><tr><th>Datum</th><th>Dateiname</th><th>Größe</th><th>Art</th><th>Status</th><th>Aktionen</th></tr></thead>
                <tbody>
                  {backups.map(entry => (
                    <tr key={entry.filename}>
                      <td>{formatTime(entry.created_at)}</td>
                      <td><code>{entry.filename}</code></td>
                      <td>{entry.size_human}</td>
                      <td>{entry.type}</td>
                      <td><span className={`badge badge--${entry.status === 'Erfolgreich' ? 'success' : 'warning'}`}>{entry.status}</span></td>
                      <td>
                        <button className="sp-btn sp-btn--secondary" aria-label={`${entry.filename} herunterladen`} disabled={download.isPending} onClick={() => download.mutate(entry.filename)}><Download size={14} aria-hidden /></button>{' '}
                        <button className="sp-btn sp-btn--danger" aria-label={`${entry.filename} löschen`} onClick={() => setDeleting(entry.filename)}><Trash2 size={14} aria-hidden /></button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
      </div>

      <div className="sp-card">
        <h3 className="sp-card__title"><Upload size={18} aria-hidden /> Sicherung importieren</h3>
        <p>Legt eine vorhandene Sicherung (.sql.gz) auf dem Server ab. Eingespielt wird sie erst bei einer Wiederherstellung im Wartungsmodus.</p>
        <input ref={input} type="file" aria-label="Sicherungsdatei" accept=".sql.gz,.gz,application/gzip" onChange={event => setFile(event.target.files?.[0] ?? null)} />
        <button className="sp-btn sp-btn--primary" disabled={!file || upload.isPending} onClick={() => file && upload.mutate(file)}>{upload.isPending ? 'Wird importiert …' : 'Importieren'}</button>
      </div>

      <Modal
        isOpen={deleting !== null}
        onClose={() => !remove.isPending && setDeleting(null)}
        title="Sicherung löschen"
        size="sm"
        footer={<>
          <button className="sp-btn sp-btn--secondary" disabled={remove.isPending} onClick={() => setDeleting(null)}>Abbrechen</button>
          <button className="sp-btn sp-btn--danger" disabled={remove.isPending} onClick={() => deleting && remove.mutate(deleting)}>{remove.isPending ? 'Wird gelöscht …' : 'Endgültig löschen'}</button>
        </>}
      >
        <p style={{ overflowWrap: 'anywhere' }}>Soll die Sicherung <strong>{deleting}</strong> endgültig gelöscht werden?</p>
      </Modal>
    </div>
  )
}

export default BackupsPage
