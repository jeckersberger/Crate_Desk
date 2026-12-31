import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import QRCode from 'qrcode'
import { Modal } from '../../components/Modal/Modal'

interface Props { id: string; name: string; barcode?: string | null }

export function EquipmentQrCode({ id, name, barcode }: Props) {
  const [open, setOpen] = useState(false)
  const [printError, setPrintError] = useState('')
  const qr = useQuery({
    queryKey: ['equipment-local-qr', id, barcode],
    queryFn: () => QRCode.toDataURL(barcode!, { width: 320, margin: 4, errorCorrectionLevel: 'M' }),
    enabled: open && !!barcode?.trim(),
  })
  const print = () => {
    if (!qr.data || !barcode) return
    const popup = window.open('', '_blank', 'width=500,height=600')
    if (!popup) { setPrintError('Das Druckfenster wurde blockiert. Bitte Pop-ups für diese Seite erlauben.'); return }
    popup.opener = null
    const doc = popup.document
    doc.title = `QR-Code – ${name}`
    const style = doc.createElement('style')
    style.textContent = 'body{font-family:Arial,sans-serif;text-align:center;padding:24px}h1{font-size:18px}img{width:240px;height:240px}p{font-family:monospace;overflow-wrap:anywhere}'
    const title = doc.createElement('h1')
    title.textContent = name
    const img = doc.createElement('img')
    img.alt = `QR-Code für ${name}`
    img.onload = () => { popup.focus(); popup.print() }
    img.onerror = () => setPrintError('Der QR-Code konnte im Druckfenster nicht geladen werden.')
    const code = doc.createElement('p')
    code.textContent = barcode
    doc.head.append(style)
    doc.body.replaceChildren(title, img, code)
    img.src = qr.data
  }
  return <>
    <button className="btn btn--secondary" onClick={() => { setPrintError(''); setOpen(true) }}>QR-Code</button>
    <Modal isOpen={open} onClose={() => setOpen(false)} title="QR-Code" size="sm" footer={
      <div style={{ display: 'flex', flexWrap: 'wrap', gap: 'var(--spacing-3)' }}>
        <button className="btn btn--secondary" onClick={() => setOpen(false)}>Schließen</button>
        {qr.data && barcode?.trim() && <>
          <button className="btn btn--secondary" onClick={print}>Drucken</button>
          <a className="btn btn--primary" href={qr.data} download={`${id}-qr-code.png`}>Herunterladen</a>
        </>}
      </div>
    }>
      {!barcode?.trim() ? <p role="alert">Für dieses Gerät ist kein Barcode gespeichert. Bitte zuerst unter „Bearbeiten“ einen Barcode vergeben.</p>
        : qr.isError ? <p role="alert">Der QR-Code konnte nicht erzeugt werden.</p>
          : <div style={{ textAlign: 'center' }}>
            {qr.isPending ? <p role="status">QR-Code wird erzeugt…</p> : <img src={qr.data} alt={`QR-Code für ${name}`} width="240" height="240" style={{ maxWidth: '100%', height: 'auto' }} />}
            <p><strong>{name}</strong></p><p style={{ overflowWrap: 'anywhere', fontFamily: 'monospace' }}>{barcode}</p>
          </div>}
      {printError && <p role="alert">{printError}</p>}
    </Modal>
  </>
}
