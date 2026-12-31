import { useQuery } from '@tanstack/react-query'
import QRCode from 'qrcode'
import type { TwoFactorKey } from '../../services/twoFactor'
import './TwoFactor.scss'

/** QR-Code und Schlüssel für die App. Das Bild entsteht im Browser, der Schlüssel verlässt ihn nicht. */
export default function TwoFactorKeyView({ value }: { value: TwoFactorKey }) {
  const image = useQuery({
    queryKey: ['two-factor-qr', value.uri],
    queryFn: () => QRCode.toDataURL(value.uri, { width: 220, margin: 2, errorCorrectionLevel: 'M' }),
    gcTime: 0,
  })
  return (
    <div className="two-factor">
      <p>Öffnen Sie eine Authenticator-App auf dem Handy, zum Beispiel Google Authenticator, Microsoft Authenticator oder Aegis, und scannen Sie diesen Code:</p>
      {image.data && <img className="two-factor__qr" src={image.data} alt="QR-Code für die Authenticator-App" width={220} height={220} />}
      {image.isError && <p role="alert">Der QR-Code konnte nicht gezeichnet werden. Bitte den Schlüssel von Hand eingeben.</p>}
      <p className="two-factor__small">Scannen geht nicht? Dann in der App diesen Schlüssel eingeben (Typ: zeitbasiert):</p>
      <code className="two-factor__key" aria-label="Schlüssel für die Authenticator-App">{value.secret.match(/.{1,4}/g)?.join(' ')}</code>
    </div>
  )
}
