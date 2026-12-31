import axios from 'axios'
import { api } from './api'
import { captureAuthSession, assertAuthSession } from './authSession'
import { canManageStock } from './equipmentStock'
import { canMoveStock, uuid } from './locationStock'
import { durableBrowserStorage } from './localBrowserStorage'
import { isDefinitiveRejection } from './rentalOperations'
import { useAuthStore } from '../stores/authStore'
import { count, record, unwrapStock } from '../types/equipmentStock'
import { parseTransferDetail, parseTransferHeader, parseTransferResult, type TransferAction, type TransferDetail, type TransferHeader, type TransferItem, type TransferPlanLine, type TransferResult } from '../types/stockTransfers'
import { validateTransferRequest, verifyTransfer, type PendingTransfer } from './transferProof'
function owner() { const s = captureAuthSession(); if (!s.tenantId || !s.userId || !useAuthStore.getState().token) throw new Error('Bitte anmelden.'); return { ...s, tenantId: s.tenantId, userId: s.userId } }
const server = () => new URL(api.defaults.baseURL || '/', window.location.origin).href
export const transferStorageKey = (part: string) => { const s = owner(); return `stock-transfer:${server()}:${s.tenantId}:${s.userId}:${part}` }
const root = '/api/v1/stock-transfers'
function pending(): PendingTransfer | null {
  const raw = durableBrowserStorage().getItem(transferStorageKey('pending')); if (!raw) return null
  const p: unknown = JSON.parse(raw), s = owner()
  if (!record(p) || p.server !== server() || p.tenant !== s.tenantId || p.actor !== s.userId || typeof p.uncertain !== 'boolean' || !record(p.request)) throw new Error('Gespeicherter Transfer gehört nicht zu dieser Sitzung oder ist beschädigt.')
  const result = { ...p, before: p.before === null ? null : parseTransferDetail(p.before, s.tenantId) } as PendingTransfer
  validateTransferRequest(result); return result
}
function permission(p: PendingTransfer) {
  if (!canMoveStock() || (!p.before || ['cancel', 'resolve_loss'].includes(String(p.request.action))) && !canManageStock(useAuthStore.getState().token)) throw new Error('Keine Berechtigung für diese Transferaktion.')
}
async function retry() {
  const p = pending(); if (!p) return null
  permission(p); const s = owner(), key = transferStorageKey('pending'), uncertain = p.uncertain
  p.uncertain = true; durableBrowserStorage().setItem(key, JSON.stringify(p)); assertAuthSession(s)
  let response: unknown
  try { response = (await api.post(p.before ? `${root}/${p.before.transfer.id}/commands` : root, p.request, { authSession: s, headers: { 'Idempotency-Key': String(p.request.operation_id) } })).data }
  catch (e) { if (!uncertain && axios.isAxiosError(e) && isDefinitiveRejection(e.response?.status)) durableBrowserStorage().removeItem(key); throw e }
  assertAuthSession(s)
  const receipt = parseTransferResult(unwrapStock(response), s.tenantId); verifyTransfer(receipt, p)
  durableBrowserStorage().setItem(transferStorageKey('accepted'), JSON.stringify(receipt)); durableBrowserStorage().removeItem(key)
  return receipt
}
async function prepare(before: TransferDetail | null, request: Record<string, unknown>) {
  if (pending()) throw new Error('Zuerst die unbestätigte Transferbuchung klären.')
  const s = owner(), p: PendingTransfer = { server: server(), tenant: s.tenantId, actor: s.userId, before, uncertain: false, request: { ...request, operation_id: crypto.randomUUID() } }
  validateTransferRequest(p); permission(p); durableBrowserStorage().setItem(transferStorageKey('pending'), JSON.stringify(p)); return retry()
}
export const stockTransfers = {
  pending, retry,
  accepted() { const raw = durableBrowserStorage().getItem(transferStorageKey('accepted')); return raw ? parseTransferResult(JSON.parse(raw), owner().tenantId) : null },
  async list() {
    const s = owner(), rows: TransferHeader[] = []
    for (let page = 1; page <= 10000; page++) {
      const v: unknown = (await api.get(root, { authSession: s, params: { page, per_page: 100 }, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (v: unknown) => record(v) && !v.error ? { data: v.data, meta: v.meta } : v] })).data
      if (!record(v) || !Array.isArray(v.data) || !record(v.meta) || v.meta.page !== page || !count(v.meta.per_page) || !v.meta.per_page || !(count(v.meta.total) || v.meta.total === undefined && !v.data.length)) throw new Error('Transferliste konnte nicht vollständig geladen werden.')
      for (const row of v.data) { const h = parseTransferHeader(row, s.tenantId); if (rows.some(r => r.id === h.id)) throw new Error('Doppelte Transferantwort.'); rows.push(h) }
      if (rows.length === (v.meta.total ?? 0)) { assertAuthSession(s); return rows }
      if (!v.data.length || rows.length > Number(v.meta.total)) throw new Error('Transferliste ist unvollständig.')
    }
    throw new Error('Transferliste ist zu groß.')
  },
  async detail(id: string) { if (!uuid(id)) throw new Error('Ungültige Transferkennung.'); const s = owner(), d = parseTransferDetail(unwrapStock((await api.get(`${root}/${id}`, { authSession: s })).data), s.tenantId); assertAuthSession(s); if (d.transfer.id !== id) throw new Error('Falscher Transfer.'); return d },
  async history(id: string) {
    const s = owner(), rows: TransferResult[] = []
    for (let page = 1; page <= 10000; page++) {
      const v: unknown = (await api.get(`${root}/${id}/history`, { params: { page, per_page: 100 }, authSession: s, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (v: unknown) => record(v) && !v.error ? { data: v.data, meta: v.meta } : v] })).data
      if (!record(v) || !Array.isArray(v.data) || !record(v.meta) || v.meta.page !== page || !(count(v.meta.total) || v.meta.total === undefined && !v.data.length)) throw new Error('Transferhistorie konnte nicht vollständig geladen werden.')
      for (const r of v.data) { const receipt = parseTransferResult(r, s.tenantId); if (receipt.transfer_id !== id || rows.some(row => row.operation_id === receipt.operation_id)) throw new Error('Falscher oder doppelter Transferbeleg.'); rows.push(receipt) }
      if (rows.length === (v.meta.total ?? 0)) { assertAuthSession(s); return rows }
      if (!v.data.length || rows.length > Number(v.meta.total)) throw new Error('Transferhistorie ist unvollständig.')
    }
    throw new Error('Transferhistorie ist zu groß.')
  },
  create: (notes: string, items: TransferPlanLine[]) => prepare(null, { notes, items }),
  command(before: TransferDetail, action: Exclude<TransferAction, 'create'>, reason: string, items?: TransferItem[]) {
    const ids = new Set((action === 'dispatch' ? before.lines : before.lines.filter(l => items?.some(i => i.line_id === l.id))).map(l => l.equipment_id))
    return prepare(before, { action, reason: reason.trim(), expected_revision: before.transfer.revision, ...(items ? { items } : {}), ...(action === 'cancel' ? {} : { expected_stock_revisions: before.equipment.filter(e => ids.has(e.equipment_id)).map(e => ({ equipment_id: e.equipment_id, expected_revision: e.stock.stock_revision })) }) })
  },
}
