import { api } from './api'
import { equipmentPageTransform } from './equipmentPagination'
import { captureAuthSession, assertAuthSession, type AuthSession } from './authSession'
import { useAuthStore } from '../stores/authStore'
import { count, record } from '../types/equipmentStock'
import { uuid } from './locationStock'
export interface CountSelectionOwner extends AuthSession { server: string }
export interface CountEquipmentChoice { id: string; tenant_id: string; name: string; sku: string; barcode: string; serial_number: string; is_active: boolean }
export interface CountEquipmentPage { items: CountEquipmentChoice[]; page: number; perPage: number; total: number }
export const countSelectionServer = () => new URL(api.defaults.baseURL || '/', window.location.origin).href
export function captureCountSelection(): CountSelectionOwner { const scope = captureAuthSession(); if (!scope.tenantId || !scope.userId || !useAuthStore.getState().token) throw new Error('Bitte anmelden.'); return { ...scope, server: countSelectionServer() } }
export function assertCountSelection(scope: CountSelectionOwner) { assertAuthSession(scope); if (scope.server !== countSelectionServer()) throw new Error('Der Server wurde gewechselt. Bitte den Zählumfang neu auswählen.') }
export async function countEquipmentPage(scope: CountSelectionOwner, search: string, page: number, signal?: AbortSignal): Promise<CountEquipmentPage> {
  assertCountSelection(scope)
  if (!Number.isSafeInteger(page) || page < 1 || search.length > 200) throw new Error('Ungültige Artikelsuche.')
  const perPage = 25
  // Empty Go lists may be null; normalize only when total is explicitly/implicitly zero.
  const transforms = equipmentPageTransform.slice()
  transforms.splice(transforms.length - 1, 0, value => { if (record(value) && value.data === null && record(value.meta) && (value.meta.total === 0 || value.meta.total === undefined)) return { ...value, data: [] }; return value })
  const v: unknown = (await api.get('/api/v1/equipment', { params: { search: search.trim(), page, per_page: perPage }, signal, authSession: scope, transformResponse: transforms })).data
  assertCountSelection(scope)
  if (!record(v) || !Array.isArray(v.data) || !count(v.total) || v.limit !== perPage || v.offset !== (page - 1) * perPage || v.data.length !== Math.min(perPage, Math.max(0, v.total - (page - 1) * perPage))) throw new Error('Artikelliste ist unvollständig oder gehört zu einer anderen Seite.')
  const items = v.data.map(row => {
    if (!record(row) || !uuid(row.id) || row.tenant_id !== scope.tenantId || typeof row.name !== 'string' || !row.name.trim() || typeof row.sku !== 'string' || typeof row.barcode !== 'string' || typeof row.serial_number !== 'string' || typeof row.is_active !== 'boolean') throw new Error('Ungültige Artikeldaten für die Inventurauswahl.')
    return row as unknown as CountEquipmentChoice
  })
  if (new Set(items.map(row => row.id)).size !== items.length) throw new Error('Artikelliste enthält doppelte Kennungen.')
  return { items, page, perPage, total: v.total }
}
export function countScopeLimit(articles: number, locations: number): string {
  if (locations > 50) return 'Höchstens 50 Lagerorte je Inventur auswählen.'
  if (articles > 500) return 'Höchstens 500 Artikel je Inventur auswählen. Bitte den Umfang aufteilen.'
  if (articles * locations > 5000) return 'Höchstens 5.000 Zählpositionen je Inventur. Bitte weniger Artikel oder Lagerorte auswählen.'
  return ''
}
