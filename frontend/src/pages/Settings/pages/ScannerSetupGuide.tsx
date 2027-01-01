import { useQuery } from '@tanstack/react-query'
import QRCode from 'qrcode'
import { publishedApp } from '../../../services/scannerDevices'
import { wireError } from '../../../services/moduleWire'

/** Unter diesen Adressen erreicht nur der Rechner selbst CrateDesk, kein Scanner. */
const ownComputer = (host: string) => host === 'localhost' || host === '[::1]' || host.startsWith('127.')

function AppDownload() {
  const app = useQuery({ queryKey: ['scanner-app-published'], queryFn: publishedApp, retry: false })
  const reachable = !ownComputer(window.location.hostname)
  const address = app.data && reachable ? `${window.location.origin}/scanner-app/${app.data.file}` : ''
  const code = useQuery({ queryKey: ['scanner-app-code', address], queryFn: () => QRCode.toDataURL(address, { width: 200, margin: 2 }), enabled: address !== '' })
  if (app.isLoading) return <p>Version wird geladen…</p>
  if (app.isError) return <p role="alert">{wireError(app.error)}</p>
  if (!app.data) return <p role="note">Auf diesem Server liegt noch keine Scanner-App. Auf dem Server einmal <code>bash scripts/fetch-scanner.sh</code> ausführen, danach erscheint hier der Code zum Herunterladen.</p>
  if (!reachable) return <p role="note">CrateDesk ist gerade über eine Adresse geöffnet, die nur dieser Rechner kennt. Bitte die Seite über die Netzwerk- oder Internetadresse des Servers öffnen, dann erscheint hier der Code für den Scanner.</p>
  return (
    <>
      {code.data && <img src={code.data} width={200} height={200} alt="QR-Code zum Herunterladen der Scanner-App" />}
      <p><a href={address}>{address}</a></p>
    </>
  )
}

/** Vom leeren Gerät bis zur Anmeldung; steht offen, solange noch kein Scanner angemeldet ist. */
export function ScannerSetupGuide({ open, onPair }: { open: boolean; onPair: () => void }) {
  return (
    <details className="sp-card" open={open}>
      <summary><strong>Neuen Scanner oder ein Handy einrichten</strong></summary>
      <ol>
        <li>Das Gerät mit dem WLAN verbinden. Es braucht Android 9 oder neuer und muss den CrateDesk-Server erreichen.</li>
        <li>Diesen Code mit der Kamera des Geräts einlesen oder die Adresse dort im Browser eingeben. Die App wird heruntergeladen.<AppDownload /></li>
        <li>Die heruntergeladene Datei antippen. Fragt Android nach „Unbekannte Apps installieren“, das für den Browser erlauben und die Installation bestätigen.</li>
        <li>Die App „CrateDesk Scanner“ öffnen, „Mit QR-Code anmelden“ antippen und den Anmeldecode einlesen. Server und Konto trägt die App dabei selbst ein. <button type="button" className="btn btn--secondary btn--sm" onClick={onPair}>Anmeldecode anzeigen</button></li>
        <li>Zum Ausprobieren ein Etikett scannen. Die Scantaste mit Barcode und RFID funktioniert am Urovo DT50S, andere Geräte lesen Barcodes mit der Kamera.</li>
      </ol>
      <p className="module-hint">Ohne Internetadresse klappt die Anmeldung nur im eigenen Netz. Spätere Updates lädt die App von diesem Server.</p>
    </details>
  )
}
