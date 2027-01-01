import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Bell, Download, QrCode } from 'lucide-react'
import { QRLoginModal } from '../../../components/QRLoginModal/QRLoginModal'
import { formatDateTime, wireError } from '../../../services/moduleWire'
import { publishedApp, scannerDevices, type PublishedApp, type ScannerDevice } from '../../../services/scannerDevices'
import { usePermissions } from '../../../services/roles'
import { toast } from '../../../utils/toasts'
import { Loaded } from '../../Invoices/financeViews'
import { ScannerSetupGuide } from './ScannerSetupGuide'
import '../Settings.scss'

/** Angemeldete Geräte melden sich laufend; danach gilt ein Gerät als nicht erreichbar. */
const ONLINE_MS = 60_000
const queryKey = ['scanner-devices']

const outdated = (device: ScannerDevice, app: PublishedApp) => device.appVersionCode > 0 && device.appVersionCode < app.versionCode

function AppVersion({ device }: { device: ScannerDevice }) {
  return (
    <>
      {device.appVersion || 'unbekannt'}
      {!device.appVersion && <small>sehr alte App, dort einmal von Hand aktualisieren</small>}
      {device.updatePending && <small role="status">Update angestoßen, wartet auf das Gerät…</small>}
    </>
  )
}

/** Stößt das bereitgestellte Update an; die Installation bestätigt jemand am Gerät. */
function AppUpdateCard({ devices }: { devices: ScannerDevice[] }) {
  const client = useQueryClient()
  const app = useQuery({ queryKey: ['scanner-app-published'], queryFn: publishedApp, retry: false })
  const request = useMutation({
    mutationFn: (versionCode: number) => scannerDevices.requestUpdate(versionCode),
    onSuccess: count => {
      toast.success(count === 1 ? 'Update auf 1 Scanner angestoßen' : `Update auf ${count} Scannern angestoßen`)
      return client.invalidateQueries({ queryKey })
    },
    onError: error => { toast.error('Das Update konnte nicht angestoßen werden', wireError(error)) },
  })
  const published = app.data
  const count = published ? devices.filter(device => outdated(device, published)).length : 0
  return (
    <div className="sp-card">
      <h3 className="sp-card__title">Scanner-App</h3>
      {app.isLoading ? <p>Version wird geladen…</p>
        : app.isError ? <p role="alert">{wireError(app.error)}</p>
          : !published ? <p>Auf diesem Server liegt noch keine App-Version bereit.</p> : <>
            <p>Bereitgestellt: <strong>{published.version}</strong>. {count === 0 ? 'Kein Scanner wartet auf dieses Update.' : count === 1 ? 'Ein Scanner hat eine ältere Version.' : `${count} Scanner haben eine ältere Version.`}</p>
            <button type="button" className="btn btn--primary" disabled={count === 0 || request.isPending} onClick={() => request.mutate(published.versionCode)}><Download size={16} /> Scanner aktualisieren</button>
            <p className="module-hint">Offene Scanner laden das Update sofort, die anderen beim nächsten Öffnen der App. Die Installation wird am Gerät einmal bestätigt.</p>
          </>}
    </div>
  )
}

export default function ScannerDevicesPage() {
  const client = useQueryClient()
  const { admin } = usePermissions()
  const [pairing, setPairing] = useState(false)
  const [rung, setRung] = useState<string[]>([])
  const devices = useQuery({
    queryKey, queryFn: scannerDevices.list,
    refetchInterval: query => query.state.data?.some(device => device.ringing || device.updatePending) ? 3000 : 15_000,
  })
  const ring = useMutation({
    mutationFn: (device: ScannerDevice) => scannerDevices.ring(device.id),
    onSuccess: (_, device) => {
      client.setQueryData<ScannerDevice[]>(queryKey, current => current?.map(item => item.id === device.id ? { ...item, ringing: true } : item))
      setRung(current => [...new Set([...current, device.id])])
      return client.invalidateQueries({ queryKey })
    },
    onError: error => { toast.error('Das Gerät konnte nicht angeklingelt werden', wireError(error)) },
  })
  const status = (device: ScannerDevice) => {
    if (device.ringing) return 'Klingeln angefordert, wartet auf das Gerät…'
    return rung.includes(device.id) ? 'Gerät hat das Klingeln bestätigt' : ''
  }

  return (
    <div className="sp-page module-ui">
      <div className="sp-header">
        <h1>Scanner-Geräte</h1>
        <p>Scanner mit einem QR-Code anmelden, aktualisieren und verlegte Geräte klingeln lassen.</p>
      </div>
      <div className="module-actions">
        <button type="button" className="btn btn--primary" onClick={() => setPairing(true)}><QrCode size={16} /> QR-Code zur Anmeldung</button>
      </div>
      <p className="module-hint">Der Code meldet den Scanner mit deinem Benutzerkonto an.</p>

      {!devices.isLoading && <ScannerSetupGuide open={devices.data?.length === 0} onPair={() => setPairing(true)} />}

      {admin && devices.data && devices.data.length > 0 && <AppUpdateCard devices={devices.data} />}

      <Loaded query={devices} failed="Scanner-Geräte konnten nicht geladen werden">
        {rows => rows.length === 0 ? <p className="module-hint">Noch kein Scanner angemeldet.</p> : (
          <div className="module-table-wrap">
            <table className="module-table">
              <thead><tr><th>Gerät</th><th>Erreichbar</th><th>Letzter Kontakt</th><th>App-Version</th><th>Aktionen</th></tr></thead>
              <tbody>
                {rows.map(device => {
                  const online = device.lastSeen !== null && devices.dataUpdatedAt - Date.parse(device.lastSeen) < ONLINE_MS
                  return (
                    <tr key={device.id}>
                      <td>{device.name}<small>{device.type} · {device.deviceId}</small></td>
                      <td>{online ? 'Ja' : 'Nein'}</td>
                      <td>{device.lastSeen ? formatDateTime(device.lastSeen) : '—'}</td>
                      <td><AppVersion device={device} /></td>
                      <td>
                        <button type="button" className="btn btn--secondary btn--sm" disabled={!online || device.ringing || ring.isPending} title={online ? undefined : 'Das Gerät ist nicht erreichbar'} onClick={() => ring.mutate(device)}><Bell size={14} /> Klingeln</button>
                        <small role="status">{status(device)}</small>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}
      </Loaded>
      {pairing && <QRLoginModal isOpen onClose={() => { setPairing(false); void client.invalidateQueries({ queryKey }) }} />}
    </div>
  )
}
