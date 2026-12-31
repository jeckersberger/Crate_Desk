import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { Link } from 'react-router-dom'
import { usePermissions } from '../../../services/roles'
import { apiErrorMessage } from '../../../services/apiError'
import { formatDateTime, wireError } from '../../../services/moduleWire'
import { publishedApp } from '../../../services/scannerDevices'
import { softwareUpdate, systemVersion, updateFound, type ReleaseNote, type UpdateStatus } from '../../../services/system'
import { toast } from '../../../utils/toasts'
import '../Settings.scss'

function Notes({ notes }: { notes: ReleaseNote[] }) {
  return notes.map(note => (
    <section key={note.version} aria-label={`Änderungen in ${note.version}`}>
      <h4>Version {note.version}{note.date && ` vom ${note.date.split('-').reverse().join('.')}`}</h4>
      <ul>{note.changes.map((change, index) => <li key={index}>{change}</li>)}</ul>
    </section>
  ))
}

function serverText(status: UpdateStatus): string {
  switch (status.state) {
    case 'pending': return status.enabled ? 'Die erste Suche läuft kurz nach dem Start des Servers.' : 'Es wurde noch nicht gesucht.'
    case 'current': return 'CrateDesk ist aktuell.'
    case 'available': return `Neue Version verfügbar: ${status.latest}`
    case 'unknown_installed': return `Auf GitHub liegt Version ${status.latest}. Die installierte Version ist nicht hinterlegt und lässt sich nicht vergleichen.`
    case 'no_release': return 'Auf GitHub ist noch keine Versionsnummer veröffentlicht.'
    case 'failed': return status.notes.length > 0
      ? `Neue Version verfügbar: ${status.latest}. Die letzte Suche ist fehlgeschlagen.`
      : 'Die Suche ist fehlgeschlagen. Der Server erreicht GitHub gerade nicht.'
  }
}

function SearchResult({ status }: { status: UpdateStatus }) {
  const published = useQuery({ queryKey: ['scanner-app-published'], queryFn: publishedApp, retry: false })
  return (
    <>
      <div className="sp-card">
        <h3 className="sp-card__title">CrateDesk</h3>
        <p role="status"><strong>{serverText(status)}</strong></p>
        {updateFound(status) && <>
          <Notes notes={status.notes} />
          <p>Zum Einspielen auf dem Server im CrateDesk-Ordner ausführen. Vorher wird automatisch gesichert:</p>
          <pre><code>bash scripts/deploy.sh</code></pre>
        </>}
      </div>
      <div className="sp-card">
        <h3 className="sp-card__title">Scanner-App</h3>
        <p>Auf GitHub: <strong>{status.scannerLatest || (status.scannerState === 'no_release' ? 'noch keine Versionsnummer veröffentlicht' : 'nicht bekannt')}</strong></p>
        <p>Auf diesem Server bereitgestellt: <strong>{published.isLoading ? '…' : published.isError ? 'nicht lesbar' : published.data?.version ?? 'keine'}</strong></p>
        {status.scannerLatest && published.isSuccess && published.data?.version !== status.scannerLatest && <Notes notes={status.scannerNotes} />}
        <p><Link to="/settings/scanner-devices">Update auf den Scannern anstoßen</Link></p>
      </div>
    </>
  )
}

function UpdateSearch() {
  const client = useQueryClient()
  const update = useQuery({ queryKey: softwareUpdate.queryKey, queryFn: softwareUpdate.status })
  const check = useMutation({
    mutationFn: softwareUpdate.check,
    onSuccess: status => client.setQueryData(softwareUpdate.queryKey, status),
    onError: error => { toast.error('Die Suche war nicht möglich', wireError(error)) },
  })
  if (update.isLoading) return <p>Update-Suche wird geladen…</p>
  if (update.isError || !update.data) return <p role="alert">{apiErrorMessage(update.error, 'Die Update-Suche konnte nicht geladen werden.')}</p>
  const { enabled, checkedAt } = update.data
  return (
    <>
      <SearchResult status={update.data} />
      <p>
        {enabled ? 'CrateDesk sucht einmal täglich auf GitHub nach neuen Versionen. Installiert wird nichts von selbst.' : 'Die tägliche Suche ist auf diesem Server abgeschaltet.'}
        {checkedAt && ` Letzte Suche: ${formatDateTime(checkedAt)}.`}
      </p>
      <button type="button" className="btn btn--secondary" disabled={check.isPending} onClick={() => check.mutate()}>
        <RefreshCw size={16} /> {check.isPending ? 'Suche läuft…' : 'Jetzt suchen'}
      </button>
    </>
  )
}

export default function UpdatePage() {
  const { admin } = usePermissions()
  const version = useQuery({ queryKey: ['system-version'], queryFn: systemVersion })
  return (
    <div className="sp-page">
      <div className="sp-header"><h1>Softwareversion</h1><p>Installierter Stand und neue Versionen.</p></div>
      <div className="sp-card">
        <h3 className="sp-card__title">Installierte Version</h3>
        {version.isLoading ? <p>Version wird geladen…</p>
          : version.isError ? <p role="alert">{apiErrorMessage(version.error, 'Die Version konnte nicht geladen werden.')}</p>
            : <p><strong>{version.data || 'Nicht hinterlegt'}</strong></p>}
      </div>
      {admin && <UpdateSearch />}
    </div>
  )
}
