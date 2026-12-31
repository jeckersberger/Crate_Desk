import { useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { api, categoryApi, equipmentApi } from '../../services/api'
import { captureAuthSession, assertAuthSession } from '../../services/authSession'
import { equipmentMasterdata } from '../../services/equipmentMasterdata'
import { equipmentInput } from '../../services/equipmentInputs'
import { rentalError } from '../../services/projectRental'
import { object, uuid } from '../../services/equipmentWire'
import type { Category } from '../../types/equipment'
import { IMPORT_HEADERS, parseEquipmentImport, type ParsedImport } from './equipmentImportParser'
import { useAuthStore } from '../../stores/authStore'
import './Equipment.scss'
import './EquipmentMasterdata.scss'

interface CompletedItem { id: string; barcode: string; line: number }
interface ImportProgress { nextIndex: number; awaitingId: string | null; completed: CompletedItem[] }
interface LoadedFile { name: string; hash: string; parsed: ParsedImport; progressKey: string; progress: ImportProgress }
function defaultProgress(): ImportProgress { return { nextIndex: 0, awaitingId: null, completed: [] } }
function savedProgress(key: string, rows: number): ImportProgress {
  const raw = localStorage.getItem(key)
  if (!raw) return defaultProgress()
  const value: unknown = JSON.parse(raw)
  if (!value || typeof value !== 'object') throw new Error('Gespeicherter Importstand ist ungültig.')
  const entry = value as Partial<ImportProgress>
  if (!Number.isSafeInteger(entry.nextIndex) || entry.nextIndex! < 0 || entry.nextIndex! > rows ||
      !Array.isArray(entry.completed) || entry.completed.length !== entry.nextIndex ||
      entry.completed.some(item => !uuid(item.id) || typeof item.barcode !== 'string' || !Number.isSafeInteger(item.line)) ||
      (entry.awaitingId !== null && !uuid(entry.awaitingId))) throw new Error('Gespeicherter Importstand ist ungültig. Bitte den Vorgang prüfen.')
  return entry as ImportProgress
}
async function fileHash(text: string): Promise<string> {
  const bytes = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(text))
  return Array.from(new Uint8Array(bytes), byte => byte.toString(16).padStart(2, '0')).join('')
}
async function operationIdFor(progressKey: string, index: number): Promise<string> {
  const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(`${progressKey}:${index}`)))
  const bytes = hash.slice(0, 16)
  bytes[6] = (bytes[6] & 0x0f) | 0x80
  bytes[8] = (bytes[8] & 0x3f) | 0x80
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}
function keyFor(hash: string): string {
  const session = captureAuthSession()
  if (!uuid(session.tenantId) || !uuid(session.userId)) throw new Error('Bitte anmelden.')
  return `equipment-import:${encodeURIComponent(new URL(api.defaults.baseURL || '/', window.location.origin).href)}:${session.tenantId}:${session.userId}:${hash}`
}

function EquipmentImportSession({ sessionId }: { sessionId: string }) {
  const queryClient = useQueryClient()
  const fileInput = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<LoadedFile | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [isDragOver, setIsDragOver] = useState(false)
  const categoryQuery = { queryKey: ['categories', sessionId], queryFn: () => categoryApi.list() as Promise<Category[]> }
  const { isLoading: loadingCategories } = useQuery(categoryQuery)

  async function selectFile(candidate: File) {
    setError(''); setFile(null)
    try {
      if (!candidate.name.toLowerCase().endsWith('.csv')) throw new Error('Bitte eine CSV-Datei wählen.')
      // A file dropped before the categories arrived waits for them instead of being lost.
      const categories = await queryClient.ensureQueryData(categoryQuery)
      const text = await candidate.text()
      const parsed = parseEquipmentImport(text, categories)
      const hash = await fileHash(text)
      const progressKey = keyFor(hash)
      const progress = savedProgress(progressKey, parsed.rows.length)
      setFile({ name: candidate.name, hash, parsed, progressKey, progress })
    } catch (failure) { setError(rentalError(failure)) }
  }

  function saveProgress(current: LoadedFile, progress: ImportProgress): LoadedFile {
    localStorage.setItem(current.progressKey, JSON.stringify(progress))
    const next = { ...current, progress }
    setFile(next)
    return next
  }
  async function verifyCreated(current: LoadedFile): Promise<LoadedFile> {
    const id = current.progress.awaitingId
    if (!id) return current
    const equipment = await equipmentApi.getById(id)
    if (equipment.id !== id) throw new Error('Der aktuelle Datensatz passt nicht zur Serverbestätigung.')
    return saveProgress(current, { ...current.progress, awaitingId: null })
  }
  async function settleRow(current: LoadedFile, index: number, equipment: { id: string; barcode?: string }): Promise<LoadedFile> {
    const row = current.parsed.rows[index]
    if (!row || !uuid(equipment.id) || !equipment.barcode) throw new Error('Der Importbeleg enthält keinen gespeicherten Barcode. Vorgang prüfen.')
    const completed = [...current.progress.completed, { id: equipment.id, barcode: equipment.barcode, line: row.line }]
    const next = saveProgress(current, { nextIndex: index + 1, completed, awaitingId: equipment.id })
    return verifyCreated(next)
  }
  async function runImport() {
    if (!file || busy || file.parsed.errors.length) return
    const session = captureAuthSession()
    setBusy(true); setError('')
    let current = file
    try {
      assertAuthSession(session)
      if (keyFor(current.hash) !== current.progressKey) throw new Error('Konto oder Server wurde gewechselt.')
      current = await verifyCreated(current)
      for (let index = current.progress.nextIndex; index < current.parsed.rows.length; index++) {
        assertAuthSession(session)
        if (keyFor(current.hash) !== current.progressKey) throw new Error('Konto oder Server wurde gewechselt.')
        const row = current.parsed.rows[index]
        const operationId = await operationIdFor(current.progressKey, index)
        const pending = equipmentMasterdata.pending()
        if (pending) {
          const expected = equipmentInput(row.input, true)
          if (pending.kind !== 'equipment_create' || pending.operationId !== operationId || !object(pending.body.command) || JSON.stringify(pending.body.command.equipment) !== JSON.stringify(expected)) {
            throw new Error('Ein anderer Stammdatenvorgang ist unbestätigt. Erst diesen Vorgang prüfen.')
          }
          const receipt = await equipmentMasterdata.retry()
          if (!receipt || receipt.kind !== 'equipment_create') throw new Error('Der gespeicherte Importbefehl konnte nicht bestätigt werden.')
          current = await settleRow(current, index, receipt.equipment)
        } else {
          const receipt = await equipmentMasterdata.createEquipment(row.input, operationId)
          current = await settleRow(current, index, receipt.equipment)
        }
      }
      await queryClient.invalidateQueries({ queryKey: ['equipment-list'] })
      await queryClient.invalidateQueries({ queryKey: ['equipment-types'] })
    } catch (failure) { setError(rentalError(failure)) }
    finally { setBusy(false) }
  }

  const finished = !!file && file.progress.nextIndex === file.parsed.rows.length && !file.progress.awaitingId
  return <div className="equipment-form-page masterdata-page">
    <div className="page-header"><div>
      <h1 className="page-title">Equipment aus CSV importieren</h1>
      <p className="page-subtitle">Jede gültige Zeile legt ein Gerät an. Ohne Barcode erzeugt der Server einen gespeicherten Code.</p>
    </div><Link className="btn btn--secondary" to="/equipment/items">Zur Liste</Link></div>
    <div className="form-section">
      <p>Spalten: <code>{IMPORT_HEADERS}</code></p>
      <p>Kategorie kann als eindeutiger Name oder über <code>category_id</code> angegeben werden. Preise sind Euro, Gewicht kg, Maße cm. Bei <code>kind</code> steht „Gerät“ oder „Verbrauchsmaterial“, bei <code>unit</code> die Einheit und bei <code>minimum_stock</code> die Menge, ab der gewarnt wird. Status, Zustand, Lagerort und Bilder können hier nicht gesetzt werden. RFID wird nach der Anlage in der Geräteansicht zugeordnet.</p>
      <div onDrop={event => { event.preventDefault(); setIsDragOver(false); const candidate = event.dataTransfer.files[0]; if (candidate) void selectFile(candidate) }}
        onDragOver={event => { event.preventDefault(); setIsDragOver(true) }} onDragLeave={() => setIsDragOver(false)}
        style={{ padding: 'var(--spacing-6)', border: `2px dashed ${isDragOver ? 'var(--color-primary)' : 'var(--color-border)'}` }}>
        <label htmlFor="equipment-import-file">CSV-Datei wählen oder hierher ziehen</label>
        <input id="equipment-import-file" ref={fileInput} type="file" accept=".csv,text/csv" disabled={busy || loadingCategories}
          onChange={event => { const candidate = event.target.files?.[0]; if (candidate) void selectFile(candidate) }} />
      </div>
      {error && <p className="error-message" role="alert">{error}</p>}
      {file && <div>
        <h2>{file.name}</h2>
        <p>{file.parsed.rows.length} gültige Zeilen, {file.progress.completed.length} gespeichert. Importkennung: {file.hash.slice(0, 12)}</p>
        {file.parsed.errors.length > 0 && <div role="alert" className="error-message">
          <strong>{file.parsed.errors.length} Fehler. Vor dem Import CSV korrigieren.</strong>
          <ul>{file.parsed.errors.map((message, index) => <li key={index}>{message}</li>)}</ul>
        </div>}
        <div style={{ overflowX: 'auto' }}><table><thead><tr><th>Zeile</th><th>Name</th><th>Menge</th><th>Kategorie-ID</th><th>Tagespreis (€)</th></tr></thead>
          <tbody>{file.parsed.rows.slice(0, 10).map(row => <tr key={row.line}><td>{row.line}</td><td>{row.input.name}</td><td>{row.input.quantity_total}</td><td>{row.input.category_id || '—'}</td><td>{row.input.rental_price_day || 0}</td></tr>)}</tbody>
        </table></div>
        {file.parsed.rows.length > 10 && <p>Vorschau der ersten 10 Zeilen.</p>}
        {file.progress.completed.length > 0 && <div role="status"><strong>Gespeicherte Barcodes:</strong>
          <ul>{file.progress.completed.map(item => <li key={item.id}>Zeile {item.line}: <Link to={`/equipment/${item.id}`}>{item.barcode}</Link></li>)}</ul>
          <Link to="/equipment/labels">Labels drucken</Link></div>}
        {finished ? <p role="status">Import abgeschlossen. Alle {file.progress.completed.length} Geräte wurden bestätigt und erneut geladen.</p>
          : <button type="button" className="btn btn--primary" disabled={busy || !!file.parsed.errors.length} onClick={() => void runImport()}>
            {busy ? 'Import läuft…' : file.progress.nextIndex ? 'Import fortsetzen' : 'Import starten'}
          </button>}
      </div>}
    </div>
  </div>
}

function EquipmentImportPage() {
  const sessionId = useAuthStore(state => state.sessionId)
  return <EquipmentImportSession key={sessionId} sessionId={sessionId} />
}

export default EquipmentImportPage
