import { useCallback, useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { Html5Qrcode } from 'html5-qrcode'
import axios from 'axios'
import { api, projectApi } from '../../services/api'
import { captureAuthSession, assertAuthSession } from '../../services/authSession'
import { useAuthStore } from '../../stores/authStore'
import { locationCatalog, canMoveStock, uuid, type StockLocation } from '../../services/locationStock'
import { record, count } from '../../types/equipmentStock'
import { scannerHandover, legacyScannerQueueCount, scannerError, type ScannerJournal, type Movement } from '../../services/scannerHandover'
import { SignatureCanvas } from '../../components/SignatureCanvas/SignatureCanvas'
import { Modal } from '../../components/Modal/Modal'
import { PackingListTab } from '../Projects/tabs/PackingListTab'
import { DamageRepairOffers } from '../Equipment/DamageRepairOffer'
import type { PackingVerify } from '../Projects/tabs/PackingBarcodeForm'
import './Scanner.scss'
import './ScannerHandover.scss'

type Mode = Movement | 'pack-verify'
interface Project { id: string; name: string }
export default function ScannerPage() {
  const sessionId = useAuthStore(s => s.sessionId)
  return <ScannerWorkspace key={sessionId} />
}
function ScannerWorkspace() {
  const [mode, setMode] = useState<Mode>('checkin'), [project, setProject] = useState('')
  const [projects, setProjects] = useState<Project[]>([]), [page, setPage] = useState(1), [total, setTotal] = useState(0)
  const [term, setTerm] = useState(''), [search, setSearch] = useState(''), [projectNames, setProjectNames] = useState<Record<string, string>>({})
  const [locations, setLocations] = useState<StockLocation[]>([]), [location, setLocation] = useState('unassigned')
  const [quantity, setQuantity] = useState(1), [disposition, setDisposition] = useState<'serviceable' | 'damaged'>('serviceable')
  const [rating, setRating] = useState(''), [notes, setNotes] = useState(''), [barcode, setBarcode] = useState('')
  const [journal, setJournal] = useState<ScannerJournal | null>(null), [error, setError] = useState(''), [busy, setBusy] = useState(false)
  const [legacy, setLegacy] = useState(0), [online, setOnline] = useState(navigator.onLine), [signature, setSignature] = useState(false)
  const [cameraActive, setCameraActive] = useState(false), [packingMessage, setPackingMessage] = useState('')
  const [verified, setVerified] = useState(false)
  const refreshGeneration = useRef(0)
  const alive = useRef(true), running = useRef(false), camera = useRef<Html5Qrcode | null>(null), cameraStarting = useRef(false)
  const process = useRef<(value: string) => void>(() => {}), packing = useRef<PackingVerify | null>(null)
  const registerPacking = useCallback((value: PackingVerify | null) => { packing.current = value }, [])
  const refresh = useCallback(() => {
    const generation = ++refreshGeneration.current, j = scannerHandover.read(); setVerified(false); setJournal(j)
    if (j) { setMode(j.action); setProject(j.project) }
    if (j?.protocol) void scannerHandover.verify().then(() => { if (alive.current && generation === refreshGeneration.current) setVerified(true) }).catch(e => { if (alive.current && generation === refreshGeneration.current) setError(scannerError(e)) })
  }, [])
  useEffect(() => {
    alive.current = true
    try { refresh() } catch (e) { setError(scannerError(e)) }
    void legacyScannerQueueCount().then(n => { if (alive.current) setLegacy(n) }).catch(e => { if (alive.current) setError(scannerError(e)) })
    void locationCatalog().then(rows => { if (alive.current) setLocations(rows) }).catch(e => { if (alive.current) setError(scannerError(e)) })
    const network = () => setOnline(navigator.onLine), storage = () => { try { refresh() } catch (e) { setError(scannerError(e)) } }
    window.addEventListener('online', network); window.addEventListener('offline', network); window.addEventListener('storage', storage)
    return () => { alive.current = false; window.removeEventListener('online', network); window.removeEventListener('offline', network); window.removeEventListener('storage', storage); if (camera.current?.isScanning) void camera.current.stop().catch(() => {}) }
  }, [refresh])
  useEffect(() => {
    if (term.trim() === search) return
    const timer = setTimeout(() => { setSearch(term.trim()); setPage(1) }, 300)
    return () => clearTimeout(timer)
  }, [term, search])
  const unnamed = project && !projectNames[project] ? project : ''
  useEffect(() => {
    if (!unnamed) return
    // Das Projekt einer gespeicherten Übergabe steht nicht zwingend auf der geladenen Seite.
    void projectApi.getById(unnamed).then(found => { if (alive.current) setProjectNames(known => ({ ...known, [unnamed]: found.name })) }).catch(() => { /* Die Kennung bleibt sichtbar. */ })
  }, [unnamed])
  useEffect(() => {
    const auth = captureAuthSession(), controller = new AbortController()
    void api.get('/api/v1/projects', { authSession: auth, signal: controller.signal, params: { page, per_page: 50, ...(search ? { search } : {}) }, transformResponse: [
      ...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (v: unknown) => record(v) && !v.error ? { data: v.data, meta: v.meta } : v,
    ] }).then(response => {
      assertAuthSession(auth); const v: unknown = response.data
      if (!record(v) || !Array.isArray(v.data) || !record(v.meta) || !(v.meta.total === undefined && !v.data.length || count(v.meta.total))) throw new Error('Projektliste konnte nicht geladen werden.')
      const rows = v.data.map(p => { if (!record(p) || !uuid(p.id) || p.tenant_id !== auth.tenantId || typeof p.name !== 'string') throw new Error('Ungültige Projektliste.'); return { id: p.id, name: p.name } })
      if (!controller.signal.aborted && alive.current) { setProjects(rows); setTotal(Number(v.meta.total || 0)); setProjectNames(known => ({ ...known, ...Object.fromEntries(rows.map(p => [p.id, p.name])) })) }
    }).catch(e => { if (!controller.signal.aborted && alive.current) setError(scannerError(e)) })
    return () => controller.abort()
  }, [page, search])
  async function run(work: () => Promise<unknown>) {
    if (running.current) return
    running.current = true; setBusy(true); setError('')
    try { await work() } catch (e) { if (alive.current) setError(scannerError(e)) }
    finally { if (alive.current) { try { refresh() } catch (e) { setError(scannerError(e)) }; setBusy(false) }; running.current = false }
  }
  const blocked = busy || !canMoveStock() || !!journal?.finalization || !!journal?.protocol || !!journal?.scans.some(s => !s.receipt)
  process.current = value => {
    if (running.current || signature || !value.trim() || !project || blocked) return
    void run(async () => {
      if (mode === 'pack-verify') {
        if (!packing.current) throw new Error('Bitte Packposition auswählen.')
        const result = await packing.current(value.trim()); if (alive.current) setPackingMessage(`${result.name}: Packmenge bestätigt.`)
      } else await scannerHandover.enqueue(mode, project, { barcode: value.trim(), quantity, locationId: uuid(location) ? location : null, sourceUnassigned: mode === 'checkout' && location === 'unassigned', disposition, conditionRating: rating ? Number(rating) : null, notes })
      if (alive.current) setBarcode('')
    })
  }
  useEffect(() => {
    let buffer = '', last = 0
    const datawedge = (event: Event) => { const v: unknown = (event as CustomEvent).detail; if (record(v) && typeof v.data === 'string') process.current(v.data) }
    const keyboard = (event: KeyboardEvent) => {
      if (event.target instanceof Element && event.target.closest('input,textarea,select,button,[contenteditable="true"],[role="dialog"]') || document.querySelector('[role="dialog"]')) return
      if (event.ctrlKey || event.altKey || event.metaKey) return
      if (Date.now() - last > 120) buffer = ''; last = Date.now()
      if (event.key === 'Enter') { if (buffer) process.current(buffer); buffer = '' } else if (event.key.length === 1) buffer += event.key
    }
    window.addEventListener('datawedge:scan', datawedge); window.addEventListener('keydown', keyboard)
    return () => { window.removeEventListener('datawedge:scan', datawedge); window.removeEventListener('keydown', keyboard) }
  }, [])
  async function toggleCamera() {
    if (cameraStarting.current) return
    cameraStarting.current = true
    try {
      if (camera.current?.isScanning) { await camera.current.stop(); if (alive.current) setCameraActive(false); return }
      const instance = camera.current || new Html5Qrcode('scanner-camera-view'); camera.current = instance
      if (alive.current) setCameraActive(true)
      await instance.start({ facingMode: 'environment' }, { fps: 8, qrbox: 220 }, value => { process.current(value); if (instance.isScanning) void instance.stop().then(() => { if (alive.current) setCameraActive(false) }).catch(() => {}) }, () => {})
      if (!alive.current && instance.isScanning) await instance.stop()
    } catch (e) { if (alive.current) { setError(scannerError(e)); setCameraActive(false) } } finally { cameraStarting.current = false }
  }
  const locked = busy || !!journal?.scans.length
  const allConfirmed = !!journal?.scans.length && journal.scans.every(s => s.receipt)
  return <div className="scanner-page-simple">
    <h1>Scanner und Übergabe</h1><p>Projekt wählen, Geräte scannen, zum Schluss die Übergabe abschließen. Danach lässt sie sich nicht mehr ändern.</p>
    <nav><Link to="/inventory">Inventur öffnen</Link> · <Link to="/warehouse">Lager öffnen</Link> · <Link to="/equipment">Bestand und Einlagern</Link></nav>
    {!online && <p role="status">Offline: neue Scans bleiben lokal unbestätigt. Nach Verbindung ausdrücklich erneut prüfen.</p>}
    {legacy > 0 && <p role="alert">{legacy} alte Offline-Scans bleiben unverändert gespeichert. Konto und Buchungsstatus sind unbekannt; keine automatische Übertragung.</p>}
    {error && <p role="alert">{error}</p>}
    {!canMoveStock() && <p>Keine Berechtigung für Bestandsbuchungen.</p>}
    <div className="scanner-top-bar">
      <label>Vorgang <select aria-label="Vorgang" disabled={locked} value={mode} onChange={e => setMode(e.target.value as Mode)}><option value="checkin">Rücknahme</option><option value="checkout">Ausgabe</option><option value="pack-verify">Packliste prüfen</option></select></label>
      <label>Projekt suchen <input type="search" maxLength={200} disabled={locked} value={term} onChange={e => setTerm(e.target.value)} /></label>
      <label>Projekt <select aria-label="Projekt" disabled={locked} value={project} onChange={e => setProject(e.target.value)}><option value="">Projekt wählen</option>{project && !projects.some(p => p.id === project) && <option value={project}>{projectNames[project] || project}</option>}{projects.map(p => <option key={p.id} value={p.id}>{p.name}</option>)}</select></label>
      {total > 50 && <><button disabled={page === 1 || locked} onClick={() => setPage(p => p - 1)}>Vorige Projekte</button><span>Seite {page}</span><button disabled={page * 50 >= total || locked} onClick={() => setPage(p => p + 1)}>Weitere Projekte</button></>}
    </div>
    {!!search && !projects.length && <p role="status">Keine passenden Projekte.</p>}
    {!project && <p>Für Ausgabe und Rücknahme zuerst ein Projekt auswählen.</p>}
    {mode === 'pack-verify' && project && <PackingListTab key={project} project={{ id: project, name: projectNames[project] || 'Projekt' }} onVerifyReady={registerPacking} />}
    <div id="scanner-camera-view" style={{ display: cameraActive ? 'block' : 'none' }} />
    <form onSubmit={e => { e.preventDefault(); process.current(barcode) }} className="scanner-input-row"><input aria-label="Barcode" className="scanner-barcode-input" value={barcode} disabled={blocked || !project} onChange={e => setBarcode(e.target.value)} placeholder="Barcode / QR-Code" /><button className="scanner-submit-btn" disabled={blocked || !project || !barcode.trim()}>Scan buchen</button></form>
    <button disabled={!cameraActive && (blocked || !project)} onClick={() => void toggleCamera()}>{cameraActive ? 'Kamera stoppen' : 'Kamera starten'}</button>
    {mode !== 'pack-verify' && <fieldset disabled={blocked}><legend>Angaben für den nächsten Scan</legend>
      <label>Menge <input aria-label="Menge" type="number" min="1" max="1000000" value={quantity} onChange={e => setQuantity(Number(e.target.value))} /></label>
      <label>{mode === 'checkout' ? 'Quelllagerort' : 'Ziellagerort'} <select aria-label="Lagerort" value={location} onChange={e => setLocation(e.target.value)}><option value="unassigned">Nicht zugeordnet</option>{mode === 'checkout' && <option value="infer">Nur bei eindeutigem Bestand automatisch</option>}{locations.filter(l => mode === 'checkout' || l.is_active).map(l => <option key={l.id} value={l.id}>{l.code}{!l.is_active ? ' (inaktiv)' : ''}</option>)}</select></label>
      {mode === 'checkin' && <><label>Rücknahmezustand <select aria-label="Rücknahmezustand" value={disposition} onChange={e => setDisposition(e.target.value as 'serviceable' | 'damaged')}><option value="serviceable">Einsatzfähig</option><option value="damaged">Beschädigt / gesperrt</option></select></label><label>Bewertung <select aria-label="Bewertung" value={rating} onChange={e => setRating(e.target.value)}><option value="">Keine Bewertung</option>{[1, 2, 3, 4, 5].map(n => <option key={n}>{n}</option>)}</select></label><label>Zustandsnotiz <textarea aria-label="Zustandsnotiz" value={notes} onChange={e => setNotes(e.target.value)} /></label></>}
    </fieldset>}
    {packingMessage && <p role="status">{packingMessage}</p>}
    {journal && <section aria-label="Laufende Übergabe"><h2>Laufende Übergabe</h2><p>{journal.scans.filter(s => s.receipt).length} von {journal.scans.length} Buchungen bestätigt</p>
      <ul>{journal.scans.map(s => <li key={s.id}>{s.equipmentName || s.barcode} · {s.quantity} · {s.receipt ? 'Bestätigt' : s.uncertain ? 'Unbestätigt – Ausgang unbekannt' : 'Unbestätigt'}{s.error && <span> · {s.error}</span>}{!s.receipt && !s.uncertain && (!s.attempted || s.rejected) && <button disabled={busy} onClick={() => void run(() => scannerHandover.discard(s.id))}>Ungebuchten Scan entfernen</button>}</li>)}</ul>
      <DamageRepairOffers recorded damages={journal.action === 'checkin' ? journal.scans.flatMap(s => s.receipt && s.equipmentId && s.disposition === 'damaged' ? [{ id: s.receipt.id, equipment_id: s.equipmentId, name: s.equipmentName || undefined, quantity: s.quantity, notes: s.notes }] : []) : []} />
      {!allConfirmed && <button disabled={busy || !online} onClick={() => void run(() => scannerHandover.retry())}>Unbestätigte Buchungen erneut prüfen</button>}
      {allConfirmed && !journal.protocol && (journal.finalization ? <button disabled={busy || !online} onClick={() => void run(() => scannerHandover.finalize())}>Gespeicherten Abschluss erneut prüfen</button> : <><button disabled={busy || !online} onClick={() => setSignature(true)}>Mit Unterschrift abschließen</button><button disabled={busy || !online} onClick={() => void run(() => scannerHandover.finalize())}>Ohne Unterschrift abschließen</button></>)}
      {journal.protocol && verified && <><p role="status">Übergabe bestätigt. Prüfsumme geprüft.</p><Link to={`/projects/${journal.project}?tab=handovers`}>Gespeichertes Übergabeprotokoll öffnen</Link><button disabled={busy} onClick={() => void run(() => scannerHandover.startNext())}>Nächste Übergabe</button></>}
    </section>}
    <Modal isOpen={signature} onClose={() => setSignature(false)} title="Übergabe unterschreiben" size="lg"><SignatureCanvas onConfirm={value => { setSignature(false); void run(() => scannerHandover.finalize(value)) }} onCancel={() => setSignature(false)} /></Modal>
  </div>
}
