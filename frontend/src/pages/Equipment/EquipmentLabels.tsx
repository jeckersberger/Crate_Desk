import { useCallback, useEffect, useMemo, useState } from 'react'
import { useSearchParams } from 'react-router-dom'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import QRCode from 'qrcode'
import JsBarcode from 'jsbarcode'
import { jsPDF } from 'jspdf'
import { Download, Eye, Printer } from 'lucide-react'
import { categoryApi, equipmentApi } from '../../services/api'
import { useDebounced } from '../../hooks/useDebounced'
import type { Category, Equipment } from '../../types/equipment'
import { EquipmentLabelArtwork, type LabelFormat } from './EquipmentLabelArtwork'
import './EquipmentLabels.scss'

const FORMATS: Array<{ key: LabelFormat; name: string; size: string; icon: string }> = [
  { key: 'small', name: 'Klein', size: '25x15mm', icon: '[ ]' },
  { key: 'medium', name: 'Mittel', size: '50x25mm', icon: '[= ]' },
  { key: 'large', name: 'Groß', size: '100x50mm', icon: '[== ]' },
  { key: 'flightcase', name: 'Flightcase', size: 'A5', icon: '[===]' },
]

interface Artwork { barcode: string; qr: string; code128: string }

const PAGE = 100
/** Mehr Etiketten auf einmal überfordern Browser und Drucker. */
const MAX_LABELS = 1000

async function loadMatches(search: string): Promise<Equipment[]> {
  const all: Equipment[] = []
  for (;;) {
    const page = await equipmentApi.list({ search, limit: PAGE, offset: all.length })
    if (!page || !Array.isArray(page.data) || !Number.isSafeInteger(page.total) || page.total < all.length || page.offset !== all.length ||
        page.data.length > PAGE || page.data.length === 0 && all.length < page.total) {
      throw new Error('Die Geräteliste ist unvollständig. Labels können erst nach erneutem Laden gedruckt werden.')
    }
    all.push(...page.data)
    if (all.length >= page.total) return all
  }
}

/** Lädt genau die Geräte aus dem Link, etwa aus der Auswahl in der Geräteliste. */
async function loadLinked(ids: string[]): Promise<Equipment[]> {
  const found: Equipment[] = []
  for (let start = 0; start < ids.length; start += 50) {
    const part = ids.slice(start, start + 50)
    found.push(...(await equipmentApi.list({ ids: part, limit: 50 })).data.filter(item => part.includes(item.id)))
  }
  return found
}

async function renderArtwork(barcode: string): Promise<Artwork> {
  const value = barcode.trim()
  if (!value) throw new Error('Ein ausgewähltes Gerät hat noch keinen gespeicherten Barcode.')
  const qr = await QRCode.toDataURL(value, { width: 320, margin: 4, errorCorrectionLevel: 'M' })
  let code128 = ''
  // Non-ASCII identifiers remain valid QR payloads. Do not interpret their
  // characters as JsBarcode's extended control-code notation.
  if (Array.from(value).every(character => character.codePointAt(0)! <= 127)) {
    const canvas = document.createElement('canvas')
    JsBarcode(canvas, value, { format: 'CODE128', displayValue: false, lineColor: '#000000', background: '#ffffff', width: 2, height: 40, margin: 10 })
    code128 = canvas.toDataURL('image/png')
  }
  return { barcode: value, qr, code128 }
}

function EquipmentLabelsPage() {
  const [searchParams] = useSearchParams()
  const [selected, setSelected] = useState<Map<string, Equipment>>(new Map())
  const [searchFilter, setSearchFilter] = useState('')
  const [selectingAll, setSelectingAll] = useState(false)
  const [format, setFormat] = useState<LabelFormat>('medium')
  const [columns, setColumns] = useState(3)
  const [artwork, setArtwork] = useState<Record<string, Artwork>>({})
  const [artworkError, setArtworkError] = useState('')
  const [generatingPdf, setGeneratingPdf] = useState(false)

  const search = useDebounced(searchFilter.trim())
  const linkedIds = searchParams.get('ids') ?? ''
  const found = useQuery({
    queryKey: ['equipment-labels', search], queryFn: () => equipmentApi.list({ search, limit: PAGE }), retry: false, placeholderData: keepPreviousData,
  })
  const linked = useQuery({
    queryKey: ['equipment-labels-linked', linkedIds], queryFn: () => loadLinked(linkedIds.split(',').filter(Boolean)), enabled: !!linkedIds, retry: false,
  })
  const items = found.data?.data ?? [], total = found.data?.total ?? 0
  const isLoading = found.isLoading || linked.isLoading, error = found.error ?? linked.error
  const { data: categories = [] } = useQuery({
    queryKey: ['categories'], queryFn: () => categoryApi.list() as Promise<Category[]>, staleTime: 600_000,
  })
  const categoryName = useCallback((id: string) => categories.find(category => category.id === id)?.name || '', [categories])
  const selectedItems = useMemo(() => [...selected.values()], [selected])
  const previewItem = selectedItems[0]

  useEffect(() => {
    if (linked.data) setSelected(new Map(linked.data.map(item => [item.id, item])))
  }, [linked.data])

  useEffect(() => {
    const missing = selectedItems.filter(item => item.barcode?.trim() && artwork[item.id]?.barcode !== item.barcode.trim())
    if (missing.length === 0) return
    let cancelled = false
    void (async () => {
      const generated: Record<string, Artwork> = {}
      try {
        for (const item of missing) {
          if (cancelled) return
          generated[item.id] = await renderArtwork(item.barcode!)
        }
        if (!cancelled) { setArtwork(previous => ({ ...previous, ...generated })); setArtworkError('') }
      } catch (failure) {
        if (!cancelled) setArtworkError(failure instanceof Error ? failure.message : 'Barcode konnte nicht erzeugt werden.')
      }
    })()
    return () => { cancelled = true }
  }, [selectedItems, artwork])

  const missingBarcode = selectedItems.some(item => !item.barcode?.trim())
  const unsupportedCode128 = format === 'large' && selectedItems.some(item => artwork[item.id]?.qr && !artwork[item.id].code128)
  const codesReady = selectedItems.length > 0 && !missingBarcode && selectedItems.every(item => {
    const generated = artwork[item.id]
    return generated?.barcode === item.barcode?.trim() && !!generated.qr && (format !== 'large' || !!generated.code128)
  })

  function toggleItem(item: Equipment) {
    setSelected(previous => {
      const next = new Map(previous)
      if (!next.delete(item.id)) next.set(item.id, item)
      return next
    })
  }

  const allSelected = items.length > 0 && selected.size >= total && items.every(item => selected.has(item.id))
  async function toggleAll() {
    if (allSelected) return setSelected(new Map())
    setSelectingAll(true)
    try {
      const matches = total > items.length ? await loadMatches(search) : items
      setSelected(previous => new Map([...previous, ...matches.map(item => [item.id, item] as const)]))
      setArtworkError('')
    } catch (failure) {
      setArtworkError(failure instanceof Error ? failure.message : 'Die Geräte konnten nicht geladen werden.')
    } finally { setSelectingAll(false) }
  }

  async function downloadPdf() {
    if (!codesReady || generatingPdf) return
    setGeneratingPdf(true)
    try {
      const pdf = new jsPDF({ orientation: 'portrait', unit: 'mm', format: 'a4' })
      const size = format === 'small' ? [25, 15] : format === 'medium' ? [50, 25] : format === 'large' ? [100, 50] : [148, 210]
      const [width, height] = size
      const count = format === 'flightcase' ? Math.ceil(selectedItems.length / 70) : selectedItems.length
      const perRow = format === 'flightcase' ? 1 : Math.min(columns, Math.floor(190 / width))
      for (let index = 0; index < count; index++) {
        const item = selectedItems[format === 'flightcase' ? index * 70 : index]
        const pageItems = format === 'flightcase' ? selectedItems.slice(index * 70, (index + 1) * 70) : selectedItems
        const column = index % perRow
        const row = Math.floor(index / perRow)
        const rowsPerPage = Math.max(1, Math.floor(277 / (height + 4)))
        if (index > 0 && row % rowsPerPage === 0 && column === 0) pdf.addPage()
        const pageRow = row % rowsPerPage
        const x = 10 + column * (width + 4)
        const y = 10 + pageRow * (height + 4)
        const code = artwork[item.id]
        pdf.setDrawColor(180)
        pdf.rect(x, y, width, height)
        const qrSize = format === 'small' ? 12 : format === 'medium' ? 16 : format === 'large' ? 23 : 24
        if (format !== 'flightcase') pdf.addImage(code.qr, 'PNG', x + 2, y + 2, qrSize, qrSize)
        if (format === 'small') continue
        pdf.setFont('helvetica', 'bold')
        pdf.setFontSize(format === 'flightcase' ? 13 : 8)
        pdf.text(format === 'flightcase' ? 'Flightcase Inhalt' : item.name.slice(0, format === 'medium' ? 24 : 45), x + (format === 'flightcase' ? 4 : qrSize + 4), y + 6)
        pdf.setFont('courier', 'normal')
        pdf.setFontSize(7)
        if (format !== 'flightcase') pdf.text(code.barcode, x + qrSize + 4, y + 12)
        if (format === 'large') {
          pdf.addImage(code.code128, 'PNG', x + 27, y + 23, 68, 16)
          const category = item.category_id ? categoryName(item.category_id) : ''
          if (category) pdf.text(category.slice(0, 42), x + 27, y + 44)
        }
        if (format === 'flightcase') {
          pdf.setFont('helvetica', 'normal')
          pageItems.forEach((entry, entryIndex) => {
            pdf.text(`${index * 70 + entryIndex + 1}. ${entry.name.slice(0, 55)} (${entry.barcode})`, x + 4, y + 35 + entryIndex * 2.3)
          })
        }
      }
      pdf.save(`CrateDesk-Labels-${new Date().toISOString().slice(0, 10)}.pdf`)
    } catch (failure) {
      setArtworkError(failure instanceof Error ? failure.message : 'PDF konnte nicht erzeugt werden.')
    } finally { setGeneratingPdf(false) }
  }

  return <div className="labelsPage">
    <div className="header">
      <div><h1 className="headerTitle">Label-Designer</h1><p className="headerSubtitle">Gespeicherte Barcodes als QR-Code und Code 128 drucken</p></div>
      <div className="headerActions">
        <button className="btnSecondary" onClick={() => void downloadPdf()} disabled={!codesReady || generatingPdf}><Download size={16} />{generatingPdf ? 'PDF wird erstellt...' : 'Als PDF herunterladen'}</button>
        <button className="btnPrimary" onClick={() => window.print()} disabled={!codesReady}><Printer size={16} />Im Browser drucken</button>
      </div>
    </div>
    {(error || artworkError || missingBarcode || unsupportedCode128) && <p role="alert" className="error-message">
      {error ? 'Geräte konnten nicht vollständig geladen werden. Bitte erneut laden.' : artworkError || (missingBarcode
        ? 'Ein ausgewähltes Gerät hat noch keinen gespeicherten Barcode.'
        : 'Ein gespeicherter Barcode enthält Zeichen, die Code 128 nicht darstellen kann. Bitte ein QR-Format (Klein oder Mittel) wählen.')}
    </p>}
    {isLoading && <p role="status">Geräte werden geladen…</p>}
    <div className="mainLayout">
      <div className="labelSidebar">
        <div className="card">
          <h3 className="cardTitle">Geräte auswählen</h3>
          <input type="text" className="searchInput" aria-label="Geräte suchen" placeholder="Nach Name oder Barcode suchen…" value={searchFilter} onChange={event => setSearchFilter(event.target.value)} />
          <label className="selectAllRow">
            <input type="checkbox" checked={allSelected} disabled={selectingAll || found.isPlaceholderData || total > MAX_LABELS} onChange={() => void toggleAll()} />
            <span>{selectingAll ? 'Wird ausgewählt…' : <>Alle auswählen ({total})</>}</span>
          </label>
          {total > MAX_LABELS && <p className="selectedCount">Höchstens {MAX_LABELS} auf einmal. Bitte die Suche eingrenzen.</p>}
          <div className="equipmentList">{items.map(item => <label key={item.id} className="equipmentItem">
            <input type="checkbox" checked={selected.has(item.id)} onChange={() => toggleItem(item)} />
            <div className="equipmentItemInfo"><div className="equipmentItemName">{item.name}</div><div className="equipmentItemSku">{item.barcode || 'Barcode fehlt'}</div></div>
          </label>)}{!isLoading && items.length === 0 && <div className="emptyState">Keine Geräte gefunden</div>}</div>
          {total > items.length && <div className="selectedCount">{items.length} von {total} angezeigt – weitere über die Suche</div>}
          {selectedItems.length > 0 && <div className="selectedCount">{selectedItems.length} ausgewählt</div>}
        </div>
        <div className="card"><h3 className="cardTitle">Label-Format</h3><div className="formatGrid">
          {FORMATS.map(option => <button key={option.key} className={`formatOption ${format === option.key ? 'formatOptionActive' : ''}`} onClick={() => setFormat(option.key)}>
            <span className="formatIcon">{option.icon}</span><span className="formatName">{option.name}</span><span className="formatSize">{option.size}</span>
          </button>)}
        </div></div>
        <div className="card"><h3 className="cardTitle">Druckoptionen</h3><div className="printOptions">
          {format !== 'flightcase' && <div className="optionRow"><label>Anzahl pro Zeile</label><select value={columns} onChange={event => setColumns(Number(event.target.value))}>
            {[1, 2, 3, 4].map(value => <option key={value} value={value}>{value}</option>)}
          </select></div>}
          <div className="printButtons"><button className="btnPrimary" disabled={!codesReady} onClick={() => window.print()}><Printer size={16} />Im Browser drucken</button>
            <button className="btnSecondary" disabled={!codesReady || generatingPdf} onClick={() => void downloadPdf()}><Download size={16} />Als PDF herunterladen</button></div>
        </div></div>
      </div>
      <div className="contentArea">
        <div className="previewSection"><h3 className="previewTitle"><Eye size={14} style={{ display: 'inline', verticalAlign: 'middle', marginRight: 6 }} />Vorschau (Originalgröße)</h3>
          <div className="previewContainer">{previewItem && artwork[previewItem.id]?.barcode === previewItem.barcode?.trim()
            ? <EquipmentLabelArtwork item={previewItem} format={format} qrUrl={artwork[previewItem.id].qr} barcodeUrl={artwork[previewItem.id].code128} categoryName={categoryName} selectedItems={selectedItems} />
            : <div className="previewEmpty">Gerät mit Barcode auswählen</div>}
          </div>
        </div>
        <div className="labelsSection"><h3 className="cardTitle">Labels ({selectedItems.length})</h3>
          {!codesReady ? <div className="emptyState">Geräte auswählen und Code-Erzeugung abwarten</div> :
            <div className={`labelsGrid labelsPer${format === 'flightcase' ? 1 : columns}`}>
              {(format === 'flightcase' ? Array.from({ length: Math.ceil(selectedItems.length / 70) }, (_, index) => selectedItems.slice(index * 70, (index + 1) * 70)) : selectedItems.map(item => [item])).map((group, index) => {
                const item = group[0]
                return <EquipmentLabelArtwork key={`${item.id}:${index}`} item={item} format={format}
                  qrUrl={artwork[item.id].qr} barcodeUrl={artwork[item.id].code128} categoryName={categoryName} selectedItems={group} print />
              })}
            </div>}
        </div>
      </div>
    </div>
  </div>
}

export default EquipmentLabelsPage
