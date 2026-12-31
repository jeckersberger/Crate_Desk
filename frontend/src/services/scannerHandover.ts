import axios from 'axios'
import { api } from './api'
import { assertAuthSession, captureAuthSession } from './authSession'
import { canMoveStock, uuid } from './locationStock'
import { count, record, unwrapStock } from '../types/equipmentStock'
import { parseHandoverProtocol, verifyHandoverProtocol } from './handoverProtocols'
import { browserStorage } from './localBrowserStorage'
import type { HandoverEvent, HandoverProtocol } from '../types/handoverProtocol'
import { withTabLock } from '../utils/tabLock'

export type Movement = 'checkout' | 'checkin'
export interface ScanInput {
  barcode: string; quantity: number; locationId: string | null; sourceUnassigned: boolean
  disposition: 'serviceable' | 'damaged'; conditionRating: number | null; notes: string
}
export interface JournalScan extends ScanInput {
  id: string; equipmentId: string | null; equipmentName: string | null; timestamp: string
  attempted: boolean; uncertain: boolean; rejected: boolean; receipt: HandoverEvent | null; error: string | null
}
export interface ScannerJournal {
  id: string; server: string; tenant: string; actor: string; project: string; action: Movement
  scans: JournalScan[]; finalization: { session_type: Movement; project_id: string; event_ids: string[]; signature_data?: string } | null
  protocol: HandoverProtocol | null
}
function owner() {
  const s = captureAuthSession()
  if (!uuid(s.tenantId) || !uuid(s.userId)) throw new Error('Bitte erneut anmelden.')
  return { ...s, tenantId: s.tenantId, userId: s.userId }
}
const server = () => new URL(api.defaults.baseURL || '/', window.location.origin).href
const localStore = () => browserStorage()
export function scannerJournalKey() { const s = owner(); return `scanner-handover:${server()}:${s.tenantId}:${s.userId}` }
function validateInput(v: unknown): asserts v is ScanInput {
  if (!record(v) || typeof v.barcode !== 'string' || !v.barcode.trim() || v.barcode.length > 512 || !count(v.quantity) || v.quantity < 1 || v.quantity > 1000000 || !(v.locationId === null || uuid(v.locationId)) || typeof v.sourceUnassigned !== 'boolean' || v.locationId && v.sourceUnassigned || !['serviceable', 'damaged'].includes(String(v.disposition)) || !(v.conditionRating === null || count(v.conditionRating) && v.conditionRating >= 1 && v.conditionRating <= 5) || typeof v.notes !== 'string' || new TextEncoder().encode(v.notes).length > 2000) throw new Error('Bitte Code, positive Menge, Lagerort und Rücknahmezustand prüfen.')
}
export function readScannerJournal(): ScannerJournal | null {
  const raw = localStore().getItem(scannerJournalKey()); if (!raw) return null
  const v: unknown = JSON.parse(raw), s = owner()
  if (!record(v) || !uuid(v.id) || v.server !== server() || v.tenant !== s.tenantId || v.actor !== s.userId || !uuid(v.project) || !['checkout', 'checkin'].includes(String(v.action)) || !Array.isArray(v.scans) || v.scans.length > 500 || !(v.finalization === null || record(v.finalization)) || !(v.protocol === null || record(v.protocol))) throw new Error('Gespeicherte Scanbuchung ist beschädigt oder gehört zu einem anderen Konto.')
  for (const scan of v.scans) {
    validateInput(scan)
    if (!record(scan) || !uuid(scan.id) || !(scan.equipmentId === null || uuid(scan.equipmentId)) || !(scan.equipmentName === null || typeof scan.equipmentName === 'string') || typeof scan.timestamp !== 'string' || !Number.isFinite(Date.parse(scan.timestamp)) || typeof scan.attempted !== 'boolean' || typeof scan.uncertain !== 'boolean' || typeof scan.rejected !== 'boolean' || !(scan.receipt === null || record(scan.receipt)) || !(scan.error === null || typeof scan.error === 'string')) throw new Error('Gespeicherte Scanposition ist beschädigt.')
  }
  if (new Set(v.scans.map(scan => scan.id)).size !== v.scans.length) throw new Error('Doppelte lokale Scanposition.')
  const j = v as unknown as ScannerJournal
  if (j.action === 'checkin' && j.scans.some(scan => scan.sourceUnassigned)) throw new Error('Ungültige Rücknahmeauswahl.')
  if (j.finalization) {
    const f = j.finalization
    if (f.session_type !== j.action || f.project_id !== j.project || !Array.isArray(f.event_ids) || !j.scans.length || j.scans.some((scan, i) => !scan.receipt || scan.receipt.id !== f.event_ids[i]) || f.event_ids.length !== j.scans.length || f.signature_data !== undefined && (typeof f.signature_data !== 'string' || !f.signature_data.length || f.signature_data.length > 700000)) throw new Error('Gespeicherter Abschluss passt nicht zu den Scanbuchungen.')
  }
  if (j.protocol) {
    if (!j.finalization) throw new Error('Gespeicherter Abschlussauftrag fehlt.')
    j.protocol = parseHandoverProtocol(j.protocol, j.tenant, j.project, j.id)
    validateProtocolScope(j.protocol, j)
  }
  return j
}
function save(j: ScannerJournal) {
  const s = owner()
  if (j.tenant !== s.tenantId || j.actor !== s.userId || j.server !== server()) throw new Error('Die gespeicherte Übergabe gehört zu einem anderen Konto oder Server.')
  localStore().setItem(scannerJournalKey(), JSON.stringify(j))
}
async function locked<T>(work: () => Promise<T>): Promise<T> {
  const s = owner(), key = scannerJournalKey()
  if (!navigator.locks) throw new Error('Dieser Browser unterstützt keine sichere lokale Scanwarteschlange. Bitte einen aktuellen Browser verwenden.')
  return withTabLock(key, async () => { assertAuthSession(s); return work() })
}
export const scannerError = (e: unknown) => {
  if (axios.isAxiosError(e) && record(e.response?.data) && record(e.response.data.error) && typeof e.response.data.error.message === 'string') return e.response.data.error.message
  return e instanceof Error ? e.message : 'Buchung nicht bestätigt. Erneut prüfen.'
}
// The server scopes the client command ID with UUIDv5(OID, tenant + ':' + ID).
export async function persistedEventId(tenant: string, id: string) {
  const namespace = Uint8Array.from('6ba7b8129dad11d180b400c04fd430c8'.match(/../g)!, byte => parseInt(byte, 16))
  const name = new TextEncoder().encode(`${tenant}:${id}`), data = new Uint8Array(namespace.length + name.length)
  data.set(namespace); data.set(name, namespace.length)
  const bytes = new Uint8Array(await crypto.subtle.digest('SHA-1', data)).slice(0, 16)
  bytes[6] = (bytes[6] & 15) | 80; bytes[8] = (bytes[8] & 63) | 128
  const hex = [...bytes].map(b => b.toString(16).padStart(2, '0')).join('')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}
async function validateReceipt(v: unknown, j: ScannerJournal, scan: JournalScan): Promise<HandoverEvent> {
  if (!record(v) || v.id !== await persistedEventId(j.tenant, scan.id) || v.tenant_id !== j.tenant || v.user_id !== j.actor || v.project_id !== j.project || v.equipment_id !== scan.equipmentId || v.action !== j.action || v.quantity !== scan.quantity || !count(v.stock_revision) || !v.stock_revision || typeof v.timestamp !== 'string' || !Number.isFinite(Date.parse(v.timestamp)) || v.session_id != null || j.action === 'checkin' && (v.disposition !== scan.disposition || (v.condition_rating ?? null) !== scan.conditionRating || (v.condition_notes || '') !== scan.notes) || scan.locationId && v[j.action === 'checkout' ? 'from_location_id' : 'to_location_id'] !== scan.locationId || scan.sourceUnassigned && (v.from_location_id != null || v.source_unassigned !== true)) throw new Error('Serverbestätigung passt nicht zur gespeicherten Scanbuchung. Mit derselben Kennung erneut prüfen.')
  if (!(v.from_location_id === null || uuid(v.from_location_id)) || !(v.to_location_id === null || uuid(v.to_location_id)) || j.action === 'checkin' && (v.from_location_id !== null || v.to_location_id !== scan.locationId) || j.action === 'checkout' && v.to_location_id !== null) throw new Error('Ungültiger physischer Lagerortbeleg.')
  return v as unknown as HandoverEvent
}
function validateProtocolScope(p: HandoverProtocol, j: ScannerJournal) {
  if (!j.finalization || !p.finalized_at || p.session.started_by !== j.actor || p.session.session_type !== j.action || p.events.length !== j.scans.length || (p.session.signature_data || '') !== (j.finalization.signature_data || '') || p.events.some((e, i) => e.id !== j.finalization!.event_ids[i])) throw new Error('Abschluss passt nicht zur gespeicherten Übergabe.')
}
async function verifySavedProtocol(j: ScannerJournal) {
  if (!j.protocol) throw new Error('Bestätigtes Übergabeprotokoll fehlt.')
  validateProtocolScope(j.protocol, j); await verifyHandoverProtocol(j.protocol)
  for (let i = 0; i < j.scans.length; i++) await validateReceipt(j.protocol.events[i], j, j.scans[i])
}
function command(j: ScannerJournal, scan: JournalScan) {
  return { device_id: 'web-scanner', project_id: j.project, items: [{ event_id: scan.id, equipment_id: scan.equipmentId, quantity: scan.quantity,
    ...(scan.locationId ? { location_id: scan.locationId } : {}), ...(scan.sourceUnassigned ? { source_unassigned: true } : {}),
    ...(j.action === 'checkin' ? { disposition: scan.disposition, condition_notes: scan.notes, ...(scan.conditionRating ? { condition_rating: scan.conditionRating } : {}) } : {}),
  }] }
}
async function syncJournal(j: ScannerJournal) {
  const s = owner()
  if (!canMoveStock()) throw new Error('Keine Berechtigung für Scanbuchungen.')
  for (const scan of j.scans) {
    if (scan.receipt) { await validateReceipt(scan.receipt, j, scan); assertAuthSession(s); continue }
    if (!navigator.onLine) break
    try {
      if (!scan.equipmentId) {
        const qr = scan.barcode.match(/^rentflow:\/\/equipment\/([0-9a-f-]+)$/i)
        const path = qr && uuid(qr[1]) ? `/api/v1/equipment/${qr[1]}` : `/api/v1/equipment/lookup/${/^[0-9a-f]{24,}$/i.test(scan.barcode) ? 'rfid' : 'barcode'}/${encodeURIComponent(scan.barcode)}`
        const v = unwrapStock((await api.get(path, { authSession: s, timeout: 15000 })).data)
        if (!record(v) || !uuid(v.id) || v.tenant_id !== j.tenant || typeof v.name !== 'string') throw new Error('Equipment konnte nicht eindeutig ermittelt werden.')
        scan.equipmentId = v.id; scan.equipmentName = v.name; assertAuthSession(s); save(j)
      }
      const hadUncertainAttempt = scan.uncertain
      scan.attempted = true; scan.uncertain = true; scan.rejected = false; scan.error = null; save(j)
      let response: unknown
      try { response = (await api.post(`/api/v1/scanner/${j.action}`, command(j, scan), { authSession: s, timeout: 20000 })).data }
      catch (e) {
        if (!hadUncertainAttempt && axios.isAxiosError(e) && [400, 403, 404, 409, 422].includes(e.response?.status || 0)) { scan.rejected = true; scan.uncertain = false }
        throw e
      }
      const rows = unwrapStock(response)
      if (!Array.isArray(rows) || rows.length !== 1) throw new Error('Scanbuchung wurde nicht eindeutig bestätigt.')
      const receipt = await validateReceipt(rows[0], j, scan); assertAuthSession(s)
      scan.receipt = receipt; scan.uncertain = false; save(j)
    } catch (e) {
      assertAuthSession(s); scan.error = scannerError(e); save(j); throw e
    }
  }
  return j
}
export const scannerHandover = {
  read: readScannerJournal,
  enqueue: (action: Movement, project: string, input: ScanInput) => locked(async () => {
    validateInput(input); if (!uuid(project) || !canMoveStock() || action === 'checkin' && input.sourceUnassigned) throw new Error('Projekt oder Scanberechtigung fehlt.')
    const s = owner(), j = readScannerJournal() || { id: crypto.randomUUID(), server: server(), tenant: s.tenantId, actor: s.userId, project, action, scans: [], finalization: null, protocol: null }
    if (j.project !== project || j.action !== action || j.finalization || j.protocol || j.scans.length >= 500 || j.scans.some(scan => !scan.receipt)) throw new Error('Zuerst die laufende Buchung bestätigen oder Übergabe abschließen.')
    j.scans.push({ ...input, id: crypto.randomUUID(), timestamp: new Date().toISOString(), equipmentId: null, equipmentName: null, attempted: false, uncertain: false, rejected: false, receipt: null, error: null }); save(j)
    return syncJournal(j)
  }),
  retry: () => locked(async () => { const j = readScannerJournal(); return j ? syncJournal(j) : null }),
  discard: (id: string) => locked(async () => {
    const j = readScannerJournal(); if (!j || j.finalization) throw new Error('Übergabe bereits im Abschluss.')
    const scan = j.scans.find(row => row.id === id)
    if (!scan || scan.receipt || scan.attempted && !scan.rejected || scan.uncertain) throw new Error('Eine möglicherweise gebuchte Position muss zuerst mit ihrer ursprünglichen Kennung geprüft werden.')
    j.scans = j.scans.filter(row => row.id !== id)
    if (!j.scans.length) { localStore().removeItem(scannerJournalKey()); return null }
    save(j); return j
  }),
  finalize: (signature?: string) => locked(async () => {
    const s = owner(), j = readScannerJournal()
    if (!canMoveStock() || !j || !j.scans.length || j.scans.some(scan => !scan.receipt)) throw new Error('Zuerst alle Scanbuchungen bestätigen lassen.')
    for (const scan of j.scans) await validateReceipt(scan.receipt, j, scan)
    assertAuthSession(s)
    if (!j.finalization) {
      if (signature && !signature.startsWith('data:image/png;base64,')) throw new Error('Ungültige Unterschrift.')
      j.finalization = { session_type: j.action, project_id: j.project, event_ids: j.scans.map(scan => scan.receipt!.id), ...(signature ? { signature_data: signature.slice('data:image/png;base64,'.length) } : {}) }
      save(j)
    }
    const v = unwrapStock((await api.put(`/api/v1/scanner/sessions/${j.id}/finalize`, j.finalization, { authSession: s, timeout: 20000 })).data)
    const p = parseHandoverProtocol(v, j.tenant, j.project, j.id); await verifyHandoverProtocol(p); assertAuthSession(s)
    validateProtocolScope(p, j)
    for (const scan of j.scans) { const e = p.events.find(e => e.id === scan.receipt?.id); await validateReceipt(e, j, scan) }
    assertAuthSession(s); j.protocol = p; save(j); return j
  }),
  startNext: () => locked(async () => {
    const s = owner(), key = scannerJournalKey(), j = readScannerJournal()
    if (j && !j.protocol && j.scans.length) throw new Error('Die laufende Übergabe ist noch nicht bestätigt.')
    if (j?.protocol) { await verifySavedProtocol(j); assertAuthSession(s); localStore().setItem(`${key}:last`, JSON.stringify(j.protocol)) }
    assertAuthSession(s); localStore().removeItem(key)
  }),
  verify: () => locked(async () => { const s = owner(), j = readScannerJournal(); if (j?.protocol) await verifySavedProtocol(j); assertAuthSession(s); return j }),
}

// Old rows have no tenant, actor or stable command ID. Retain them for review;
// never silently delete them or replay them into the currently signed-in tenant.
export function legacyScannerQueueCount(): Promise<number> {
  return new Promise((resolve, reject) => {
    const req = indexedDB.open('rentflow-scanner-offline', 1)
    req.onupgradeneeded = () => { if (!req.result.objectStoreNames.contains('scan-queue')) req.result.createObjectStore('scan-queue', { keyPath: 'id', autoIncrement: true }) }
    req.onerror = () => reject(new Error('Alte Offline-Warteschlange konnte nicht gelesen werden.'))
    req.onsuccess = () => { const db = req.result, tx = db.transaction('scan-queue', 'readonly'), count = tx.objectStore('scan-queue').count(); count.onsuccess = () => resolve(count.result); count.onerror = () => reject(count.error); tx.oncomplete = () => db.close() }
  })
}
