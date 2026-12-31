import axios from 'axios'
import { api } from './api'
import { captureAuthSession, assertAuthSession } from './authSession'
import { useAuthStore } from '../stores/authStore'
import { uuid } from './locationStock'
import { deviceName } from './scanResolve'
import { count, record, unwrapStock } from '../types/equipmentStock'
import { parseHandoverProtocol, parseHandoverSummary, verifyHandoverProtocol } from '../types/handoverProtocol'
export { parseHandoverProtocol, verifyHandoverProtocol, signatureBlob } from '../types/handoverProtocol'
const owner = () => { const s = captureAuthSession(); if (!s.tenantId || !s.userId || !useAuthStore.getState().token) throw new Error('Bitte anmelden, um Übergabeprotokolle zu lesen.'); return { ...s, tenantId: s.tenantId, userId: s.userId } }
export const handoverProtocols = {
  async list(projectId: string, page: number, sessionType?: string, signal?: AbortSignal) {
    if (!uuid(projectId) || !count(page) || page < 1 || sessionType && !['checkout', 'checkin'].includes(sessionType)) throw new Error('Ungültige Protokollauswahl.')
    const s = owner(), v: unknown = (await api.get('/api/v1/scanner/sessions', { authSession: s, signal, params: { project_id: projectId, page, per_page: 20, ...(sessionType ? { session_type: sessionType } : {}) }, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (v: unknown) => record(v) && !v.error ? { data: v.data, meta: v.meta } : v] })).data
    assertAuthSession(s)
    if (!record(v) || !Array.isArray(v.data) || !record(v.meta) || v.meta.page !== page || !count(v.meta.per_page) || !v.meta.per_page || v.meta.per_page > 20 || !(count(v.meta.total) || v.meta.total === undefined && !v.data.length)) throw new Error('Protokollliste konnte nicht vollständig gelesen werden.')
    const rows = v.data.map(row => parseHandoverSummary(row, s.tenantId, projectId)), total = Number(v.meta.total || 0)
    if (rows.length > v.meta.per_page || new Set(rows.map(r => r.id)).size !== rows.length || rows.some(r => sessionType && r.session_type !== sessionType) || rows.length && (page - 1) * v.meta.per_page + rows.length > total) throw new Error('Widersprüchliche Protokollliste.')
    return { rows, total, page, perPage: v.meta.per_page }
  },
  async detail(projectId: string, id: string, signal?: AbortSignal) {
    if (!uuid(projectId) || !uuid(id)) throw new Error('Ungültige Protokollkennung.')
    const s = owner(), v = unwrapStock((await api.get(`/api/v1/scanner/sessions/${id}/protocol`, { authSession: s, signal })).data), p = parseHandoverProtocol(v, s.tenantId, projectId, id)
    await verifyHandoverProtocol(p); assertAuthSession(s); return p
  },
  async equipmentName(equipmentId: string, signal?: AbortSignal) {
    if (!uuid(equipmentId)) throw new Error('Ungültige Equipmentkennung.')
    const s = owner(), v = unwrapStock((await api.get(`/api/v1/equipment/${equipmentId}`, { authSession: s, signal })).data)
    assertAuthSession(s)
    if (!record(v) || v.id !== equipmentId || v.tenant_id !== s.tenantId || typeof v.name !== 'string' || !v.name.trim()) throw new Error('Equipmentname nicht verfügbar.')
    return deviceName(v)
  },
}
