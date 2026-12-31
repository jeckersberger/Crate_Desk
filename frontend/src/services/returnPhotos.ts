import axios from 'axios'
import { api } from './api'
import { captureAuthSession, assertAuthSession } from './authSession'
import { useAuthStore } from '../stores/authStore'
import { count, record } from '../types/equipmentStock'
import { uuid } from './locationStock'
export interface ReturnPhoto { id: string; event_id: string; tenant_id: string; equipment_id: string; project_id: string; session_id: string | null; allocation_id: string | null; uploaded_by: string; sha256: string; content_type: 'image/jpeg' | 'image/png'; byte_size: number; width: number; height: number; created_at: string; occurred_at: string; condition_rating: number | null; condition_notes: string; disposition: 'serviceable' | 'damaged' | ''; quantity: number; /** Fehlt bei älteren Fotos; diese stammen immer aus einer Rückgabe. */ action?: 'checkin' | 'checkout' }
/** Ausgabe oder Rückgabe: Danach richten sich Überschrift und Angaben zum Foto. */
export const isIssuePhoto = (photo: ReturnPhoto) => photo.action === 'checkout'
export interface PhotoScope { equipmentId?: string; projectId?: string }
export interface PhotoPage { photos: ReturnPhoto[]; page: number; perPage: number; total: number }
const owner = () => { const s = captureAuthSession(); if (!s.tenantId || !s.userId || !useAuthStore.getState().token) throw new Error('Bitte anmelden, um Fotos zu lesen.'); return { ...s, tenantId: s.tenantId, userId: s.userId } }
const date = (v: unknown) => typeof v === 'string' && /^\d{4}-\d{2}-\d{2}T/.test(v) && Number.isFinite(Date.parse(v))
function validateScope(scope: PhotoScope) { if (!scope.equipmentId && !scope.projectId || scope.equipmentId !== undefined && !uuid(scope.equipmentId) || scope.projectId !== undefined && !uuid(scope.projectId)) throw new Error('Ungültiger Equipment- oder Projektbezug für Fotos.') }
export function parseReturnPhoto(v: unknown, tenant: string, scope: PhotoScope): ReturnPhoto {
  validateScope(scope)
  const fail = (): never => { throw new Error('Fotodaten sind unvollständig oder gehören nicht zum gewählten Equipment und Projekt.') }
  if (!record(v) || !uuid(v.id) || !uuid(v.event_id) || v.tenant_id !== tenant || !uuid(v.equipment_id) || !uuid(v.project_id) || !uuid(v.uploaded_by) || !(v.session_id === null || uuid(v.session_id)) || !(v.allocation_id === null || uuid(v.allocation_id)) || scope.equipmentId && v.equipment_id !== scope.equipmentId || scope.projectId && v.project_id !== scope.projectId) return fail()
  if (typeof v.sha256 !== 'string' || !/^[0-9a-f]{64}$/.test(v.sha256) || !['image/jpeg', 'image/png'].includes(String(v.content_type)) || !count(v.byte_size) || !v.byte_size || v.byte_size > 3 * 1024 * 1024 || !count(v.width) || !v.width || v.width > 4096 || !count(v.height) || !v.height || v.height > 4096 || v.width * v.height > 16000000 || !date(v.created_at) || !date(v.occurred_at) || !(v.condition_rating === null || typeof v.condition_rating === 'number' && Number.isSafeInteger(v.condition_rating) && v.condition_rating >= 1 && v.condition_rating <= 5) || typeof v.condition_notes !== 'string' || !(v.action === undefined || v.action === 'checkin' || v.action === 'checkout') || !(v.action === 'checkout' ? [''] : ['serviceable', 'damaged']).includes(String(v.disposition)) || !count(v.quantity) || v.quantity < 1) return fail()
  return v as unknown as ReturnPhoto
}
export const returnPhotos = {
  async list(scope: PhotoScope, page: number, signal?: AbortSignal): Promise<PhotoPage> {
    validateScope(scope); if (!Number.isSafeInteger(page) || page < 1) throw new Error('Ungültige Fotoseite.')
    const s = owner(), v: unknown = (await api.get('/api/v1/scanner/photos', { authSession: s, signal, params: { ...(scope.equipmentId ? { equipment_id: scope.equipmentId } : {}), ...(scope.projectId ? { project_id: scope.projectId } : {}), page, per_page: 6 }, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (v: unknown) => record(v) && !v.error ? { data: v.data, meta: v.meta } : v] })).data
    assertAuthSession(s)
    if (!record(v) || !Array.isArray(v.data) || !record(v.meta) || v.meta.page !== page || !count(v.meta.per_page) || v.meta.per_page < 1 || v.meta.per_page > 6 || !(count(v.meta.total) || v.meta.total === undefined && v.data.length === 0)) throw new Error('Fotos konnten nicht vollständig geladen werden.')
    const total = Number(v.meta.total || 0), photos = v.data.map(p => parseReturnPhoto(p, s.tenantId, scope))
    if (photos.length > v.meta.per_page || new Set(photos.map(p => p.id)).size !== photos.length || photos.length && (page - 1) * v.meta.per_page + photos.length > total || !photos.length && total > (page - 1) * v.meta.per_page) throw new Error('Widersprüchliche Fotoseite.')
    return { photos, page, perPage: v.meta.per_page, total }
  },
  async content(photo: ReturnPhoto, signal?: AbortSignal): Promise<Blob> {
    const s = owner(); parseReturnPhoto(photo, s.tenantId, { equipmentId: photo.equipment_id, projectId: photo.project_id })
    const response = await api.get<ArrayBuffer>(`/api/v1/scanner/events/${photo.event_id}/photos/${photo.id}/content`, { authSession: s, signal, responseType: 'arraybuffer' })
    assertAuthSession(s)
    const bytes = response.data, type = String(response.headers['content-type'] || '').split(';')[0].trim()
    if (!(bytes instanceof ArrayBuffer) || bytes.byteLength !== photo.byte_size || type !== photo.content_type || response.headers['x-content-sha256'] !== photo.sha256) throw new Error('Bildinhalt passt nicht zum gespeicherten Beleg.')
    const hash = [...new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))].map(b => b.toString(16).padStart(2, '0')).join('')
    assertAuthSession(s)
    if (hash !== photo.sha256) throw new Error('Die Prüfsumme des Fotos stimmt nicht überein.')
    return new Blob([bytes], { type })
  },
}
