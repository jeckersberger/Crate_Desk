import { Link } from 'react-router-dom'
import { useModuleVisible } from '../../stores/moduleStore'
import type { EquipmentLoan } from '../../types/equipment'
import { spanText } from '../../utils/berlinTime'

/** Wem das Gerät gehört, wie lange es hier ist und welche Codes darauf kleben. */
export function LoanedDeviceCard({ loan }: { loan: EquipmentLoan }) {
  const linked = useModuleVisible()('federation')
  const rows = [['Gehört', loan.partner], ['Zur Verfügung', spanText(loan.from, loan.until)], ['Barcode des Partners', loan.barcode], ['RFID-Tag des Partners', loan.rfid_tag], ['Seriennummer', loan.serial_number]]
  return <section className="detail-card loaned-device">
    <h2 className="detail-card__title">Leihgerät von {loan.partner}</h2>
    <p>Name und Codes kommen vom Partner und lassen sich hier nicht ändern. Das Gerät zählt nicht zu Ihrem Bestand und verschwindet nach der Rückgabe aus den Listen.</p>
    <div className="detail-card__content">
      {rows.filter(([, value]) => value).map(([label, value]) => <div key={label} className="detail-card__row">
        <span className="detail-card__row-label">{label}</span><span className="detail-card__row-value">{value}</span>
      </div>)}
    </div>
    {linked && <Link to={`/federation?leihe=${loan.id}`}>Leihe öffnen</Link>}
  </section>
}
