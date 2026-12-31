import type { Equipment } from '../../types/equipment'

export type LabelFormat = 'small' | 'medium' | 'large' | 'flightcase'

interface ArtworkProps {
  item: Equipment
  format: LabelFormat
  qrUrl: string
  barcodeUrl: string
  categoryName: (id: string) => string
  selectedItems: Equipment[]
  print?: boolean
}

export function EquipmentLabelArtwork({ item, format, qrUrl, barcodeUrl, categoryName, selectedItems, print = false }: ArtworkProps) {
  const barcode = item.barcode?.trim() || ''
  const category = item.category_id ? categoryName(item.category_id) : ''
  const qr = (size: number) => qrUrl && <img src={qrUrl} alt={`QR-Code ${barcode}`} width={size} height={size} />

  if (format === 'small') {
    return <div className={print ? 'printLabel printLabelSmall' : 'labelPreview labelSmall'}>
      <div className={print ? 'printLabelQr' : 'labelQr'}>{qr(print ? 50 : 44)}</div>
    </div>
  }

  if (format === 'medium') {
    return <div className={print ? 'printLabel' : 'labelPreview labelMedium'}>
      <div className={print ? 'printLabelQr' : 'labelQr'}>{qr(print ? 64 : 60)}</div>
      <div className={print ? 'printLabelInfo' : 'labelInfo'}>
        <div className={print ? 'printLabelName' : 'labelName'}>{item.name}</div>
        <div className={print ? 'printLabelSku' : 'labelSku'}>{barcode}</div>
      </div>
    </div>
  }

  if (format === 'large') {
    return <div className={print ? 'printLabel' : 'labelPreview labelLarge'}>
      <div style={{ display: 'flex', flexDirection: 'column', gap: '4px', flexShrink: 0 }}>
        <div className={print ? 'printLabelQr' : 'labelQr'}>{qr(80)}</div>
        <div className={print ? 'printLabelBarcode' : 'labelBarcode'}>
          {barcodeUrl && <img src={barcodeUrl} alt={`Code 128 ${barcode}`} width={print ? 120 : 100} height={print ? 32 : 28} />}
          <div className="labelBarcodeText">{barcode}</div>
        </div>
      </div>
      <div className={print ? 'printLabelInfo' : 'labelInfo'}>
        <div className={print ? 'printLabelName' : 'labelName'}>{item.name}</div>
        <div className={print ? 'printLabelSku' : 'labelSku'}>{barcode}</div>
        {category && <div className={print ? 'printLabelCategory' : 'labelCategory'}>{category}</div>}
        {item.location_id && <div className={print ? 'printLabelLocation' : 'labelLocation'}>Standort: {item.location_id}</div>}
      </div>
    </div>
  }

  return <div className={print ? 'printLabel printLabelFlightcase' : 'labelPreview labelFlightcase'}>
    <div className="flightcaseHeader">
      <div>
        <div className="flightcaseTitle">Flightcase Inhalt</div>
        <div className="flightcaseSubtitle">{selectedItems.length} Artikel | {new Date().toLocaleDateString('de-DE')}</div>
      </div>
    </div>
    <div className="flightcaseTable">
      <table>
        <thead><tr><th>#</th><th>Bezeichnung</th><th>Barcode</th><th>Kategorie</th></tr></thead>
        <tbody>{selectedItems.map((selected, index) => <tr key={selected.id}>
          <td>{index + 1}</td><td>{selected.name}</td><td>{selected.barcode}</td>
          <td>{selected.category_id ? categoryName(selected.category_id) : ''}</td>
        </tr>)}</tbody>
      </table>
    </div>
  </div>
}
