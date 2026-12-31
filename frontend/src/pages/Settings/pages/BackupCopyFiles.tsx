import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { apiErrorMessage } from '../../../services/apiError'
import { backupCopyApi } from '../../../services/backupCopy'
import { formatDateTime } from '../../../services/moduleWire'

/** Der Dateiname enthält den Zeitpunkt der Sicherung in UTC. */
function createdAt(filename: string): string {
  const part = /(\d{4})(\d\d)(\d\d)_(\d\d)(\d\d)(\d\d)/.exec(filename)
  return part ? formatDateTime(`${part[1]}-${part[2]}-${part[3]}T${part[4]}:${part[5]}:${part[6]}Z`) : filename
}
const megabytes = (bytes: number) => `${(bytes / 1024 / 1024).toLocaleString('de-DE', { maximumFractionDigits: 1 })} MB`

/** Kopien am zweiten Speicherort; nach einem Totalausfall holt man hier eine zurück. */
export function BackupCopyFiles() {
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const files = useQuery({ queryKey: ['system', 'backup-copy', 'files'], queryFn: backupCopyApi.files, enabled: open, retry: false })
  const fetch = useMutation({ mutationFn: backupCopyApi.fetch, onSuccess: () => client.invalidateQueries({ queryKey: ['system', 'backups'] }) })
  if (!open) return <button className="sp-btn sp-btn--secondary" onClick={() => setOpen(true)}>Vorhandene Kopien anzeigen</button>
  return (
    <div className="sp-copies">
      {files.error ? <p role="alert">{apiErrorMessage(files.error, 'Die Kopien konnten nicht geladen werden.')} <button className="sp-btn sp-btn--secondary" onClick={() => void files.refetch()}>Erneut versuchen</button></p>
        : !files.data ? <p>Kopien werden geladen …</p>
        : files.data.length === 0 ? <p>Am zweiten Speicherort liegt noch keine Kopie.</p>
        : <>
          <p className="sp-hint">„Zurückholen“ legt die Kopie zu den Sicherungen auf dem Server. Eingespielt wird sie erst bei einer Wiederherstellung im Wartungsmodus.</p>
          <div style={{ overflowX: 'auto' }}><table className="sp-table">
            <thead><tr><th>Sicherung vom</th><th>Größe</th><th>Aktionen</th></tr></thead>
            <tbody>{files.data.map(file => (
              <tr key={file.filename}>
                <td>{createdAt(file.filename)}</td><td>{megabytes(file.size)}</td>
                <td><button className="sp-btn sp-btn--secondary" disabled={fetch.isPending} onClick={() => fetch.mutate(file.filename)}>{fetch.isPending && fetch.variables === file.filename ? 'Wird geholt…' : 'Zurückholen'}</button></td>
              </tr>
            ))}</tbody>
          </table></div>
        </>}
      {fetch.isSuccess && <p role="status">Die Sicherung liegt jetzt wieder auf dem Server.</p>}
      {fetch.error && <p role="alert">{apiErrorMessage(fetch.error, 'Die Kopie konnte nicht geholt werden.')}</p>}
    </div>
  )
}
