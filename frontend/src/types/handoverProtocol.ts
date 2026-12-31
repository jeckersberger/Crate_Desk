import { count, record } from './equipmentStock'
import { uuid } from '../services/locationStock'
import { parseReturnPhoto, type ReturnPhoto } from '../services/returnPhotos'
export interface HandoverSession { id: string; tenant_id: string; project_id: string; session_type: string; started_by: string; started_at: string; ended_at?: string | null; items_count: number; status: string; signature_data?: string; created_at?: string }
export interface HandoverSummary extends HandoverSession { finalized_at: string | null; sha256: string | null; event_count: number; photo_count: number; has_signature: boolean }
export interface HandoverCaseReference { dispatch_id: string; case_id: string; operation_id: string; receipt_sha256: string; policy_revision: number; check_id?: string; check_sha256?: string }
export interface HandoverEvent { id: string; tenant_id: string; user_id: string; equipment_id?: string | null; project_id?: string | null; session_id?: string | null; action: string; quantity: number; disposition?: string; stock_revision: number; timestamp: string; condition_rating?: number | null; condition_notes?: string; allocation_id?: string | null; from_location_id?: string | null; to_location_id?: string | null; case_reference?: HandoverCaseReference }
export interface HandoverProtocol { session: HandoverSession; events: HandoverEvent[]; finalized_at: string | null; sha256: string | null; signature_sha256: string | null; manifest_json: string | null; photos: ReturnPhoto[] }
export const handoverType = (type: string) => type === 'checkin' ? 'Rücknahme' : type === 'checkout' ? 'Ausgabe' : 'Frühere Scansitzung'
const date = (v: unknown): v is string => typeof v === 'string' && Number.isFinite(Date.parse(v))
export function validCaseReference(v: unknown): v is HandoverCaseReference {
  return record(v) && uuid(v.dispatch_id) && uuid(v.case_id) && uuid(v.operation_id) && typeof v.receipt_sha256 === 'string' && /^[0-9a-f]{64}$/.test(v.receipt_sha256) && count(v.policy_revision) && (v.check_id === undefined && v.check_sha256 === undefined || uuid(v.check_id) && typeof v.check_sha256 === 'string' && /^[0-9a-f]{64}$/.test(v.check_sha256))
}
const digest = (v: unknown): v is string => typeof v === 'string' && /^[0-9a-f]{64}$/.test(v)
const fail = (): never => { throw new Error('Übergabeprotokoll ist unvollständig, widersprüchlich oder gehört nicht zum gewählten Projekt.') }
function session(v: unknown, tenant: string, project: string): HandoverSession {
  if (!record(v) || !uuid(v.id) || v.tenant_id !== tenant || v.project_id !== project || !['checkout', 'checkin', 'inventory'].includes(String(v.session_type)) || !uuid(v.started_by) || !date(v.started_at) || !(v.ended_at == null || date(v.ended_at)) || !count(v.items_count) || !['active', 'completed'].includes(String(v.status)) || v.signature_data !== undefined && typeof v.signature_data !== 'string') return fail()
  return v as unknown as HandoverSession
}
export function parseHandoverSummary(v: unknown, tenant: string, project: string): HandoverSummary {
  const s = session(v, tenant, project)
  if (!record(v) || !(v.finalized_at === null || date(v.finalized_at)) || !(v.sha256 === null || digest(v.sha256)) || (v.finalized_at === null) !== (v.sha256 === null) || !count(v.event_count) || !count(v.photo_count) || typeof v.has_signature !== 'boolean' || v.finalized_at !== null && (s.status !== 'completed' || !v.event_count)) return fail()
  return v as unknown as HandoverSummary
}
export function parseHandoverProtocol(v: unknown, tenant: string, project: string, id: string): HandoverProtocol {
  if (!record(v) || !Array.isArray(v.events) || !Array.isArray(v.photos) || !(v.finalized_at === null || date(v.finalized_at)) || !(v.sha256 === null || digest(v.sha256)) || !(v.signature_sha256 === null || digest(v.signature_sha256)) || !(v.manifest_json === null || typeof v.manifest_json === 'string')) return fail()
  const s = session(v.session, tenant, project), finalized = v.finalized_at !== null
  if (s.id !== id || finalized !== (v.sha256 !== null) || finalized !== (v.manifest_json !== null) || finalized && (s.status !== 'completed' || !date(s.ended_at) || !v.events.length || !['checkout', 'checkin'].includes(s.session_type))) return fail()
  const events = v.events.map(e => {
    if (!record(e) || !uuid(e.id) || e.tenant_id !== tenant || !uuid(e.user_id) || !date(e.timestamp) || !count(e.quantity) || !count(e.stock_revision) || typeof e.action !== 'string' || e.project_id != null && e.project_id !== project || e.condition_notes !== undefined && typeof e.condition_notes !== 'string' || e.condition_rating != null && (!count(e.condition_rating) || e.condition_rating < 1 || e.condition_rating > 5)) return fail()
    for (const key of ['equipment_id', 'session_id', 'allocation_id', 'from_location_id', 'to_location_id']) if (e[key] != null && !uuid(e[key])) return fail()
    if (e.case_reference !== undefined && !validCaseReference(e.case_reference)) return fail()
    if (finalized && (!uuid(e.equipment_id) || e.project_id !== project || e.user_id !== s.started_by || e.action !== s.session_type || e.stock_revision < 1 || e.quantity < 1 || e.action === 'checkin' && !['serviceable', 'damaged'].includes(String(e.disposition)))) return fail()
    return e as unknown as HandoverEvent
  })
  if (new Set(events.map(e => e.id)).size !== events.length || finalized && events.reduce((n, e) => n + e.quantity, 0) !== s.items_count) return fail()
  const photos = v.photos.map(p => {
    const photo = parseReturnPhoto(p, tenant, { projectId: project }), e = events.find(e => e.id === photo.event_id)
    if (!e || e.action !== (photo.action ?? 'checkin') || e.equipment_id !== photo.equipment_id || e.user_id !== photo.uploaded_by || e.quantity !== photo.quantity || (e.disposition ?? '') !== photo.disposition || Date.parse(e.timestamp) !== Date.parse(photo.occurred_at) || (e.condition_rating ?? null) !== photo.condition_rating || (e.condition_notes || '') !== photo.condition_notes) return fail()
    return photo
  })
  if (new Set(photos.map(p => p.id)).size !== photos.length) return fail()
  return { session: s, events, photos, finalized_at: v.finalized_at as string | null, sha256: v.sha256 as string | null, signature_sha256: v.signature_sha256 as string | null, manifest_json: v.manifest_json as string | null }
}
export const sha256 = async (data: ArrayBuffer | Uint8Array) => [...new Uint8Array(await crypto.subtle.digest('SHA-256', data))].map(b => b.toString(16).padStart(2, '0')).join('')
const normalized = (v: unknown): string => Array.isArray(v) ? `[${v.map(normalized).join(',')}]` : record(v) ? `{${Object.keys(v).sort().map(k => `${JSON.stringify(k)}:${normalized(v[k])}`).join(',')}}` : JSON.stringify(v)
export async function verifyHandoverProtocol(p: HandoverProtocol): Promise<void> {
  if (p.manifest_json !== null) {
    if (await sha256(new TextEncoder().encode(p.manifest_json)) !== p.sha256) throw new Error('Die Prüfsumme des Übergabeprotokolls stimmt nicht überein.')
    const manifest: unknown = JSON.parse(p.manifest_json)
    if (normalized(manifest) !== normalized({ session: p.session, events: p.events, finalized_at: p.finalized_at, signature_sha256: p.signature_sha256 })) throw new Error('Die angezeigten Positionen stimmen nicht mit dem unveränderlichen Übergabebeleg überein.')
  }
  if (p.signature_sha256 !== null) await signatureBlob(p)
  else if (p.finalized_at && p.session.signature_data) throw new Error('Die Unterschrift hat keinen bestätigten Prüfnachweis.')
}
export async function signatureBlob(p: HandoverProtocol): Promise<Blob | null> {
  const raw = p.session.signature_data
  if (!raw) { if (p.signature_sha256) throw new Error('Die bestätigte Unterschrift fehlt.'); return null }
  if (!p.signature_sha256) return null
  if (raw.length > 700000 || !/^(?:[A-Za-z0-9+/]{4})*(?:[A-Za-z0-9+/]{2}==|[A-Za-z0-9+/]{3}=)?$/.test(raw)) throw new Error('Ungültige Unterschriftsdaten.')
  const decoded = atob(raw); if (btoa(decoded) !== raw || decoded.length > 512 * 1024) throw new Error('Ungültige Unterschriftsdaten.')
  const bytes = Uint8Array.from(decoded, c => c.charCodeAt(0)), magic = [137, 80, 78, 71, 13, 10, 26, 10]
  if (magic.some((v, i) => bytes[i] !== v) || await sha256(bytes) !== p.signature_sha256) throw new Error('Die Unterschrift stimmt nicht mit ihrem Prüfnachweis überein.')
  const blob = new Blob([bytes], { type: 'image/png' }), image = await createImageBitmap(blob)
  const valid = image.width > 0 && image.height > 0 && image.width <= 4096 && image.height <= 4096 && image.width * image.height <= 16000000; image.close()
  if (!valid) throw new Error('Ungültige Unterschriftsgröße.')
  return blob
}
