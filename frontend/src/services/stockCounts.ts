import axios from 'axios'
import { api } from './api'
import { captureAuthSession, assertAuthSession } from './authSession'
import { browserStorage, durableBrowserStorage } from './localBrowserStorage'
import { useAuthStore } from '../stores/authStore'
import { isDefinitiveRejection } from './rentalOperations'
import { record, count } from '../types/equipmentStock'
import { canManageStock } from './equipmentStock'
import { bucket, uuid, canMoveStock } from './locationStock'
import { cellKey, parseCountDetail, parseCountHeader, parseCountResult, unwrapStock, type CountDetail, type CountHeader, type CountLine, type CountResult } from '../types/stockCounts'
import { assertCountSelection, countEquipmentPage, countScopeLimit } from './countEquipment'
import type { CountScope } from '../pages/Warehouse/StockCountSetup'
import { withTabLock } from '../utils/tabLock'
const root = '/api/v1/stock-counts'
function owner() { const s = captureAuthSession(); if (!s.tenantId || !s.userId || !useAuthStore.getState().token) throw new Error('Bitte anmelden.'); return { ...s, tenantId: s.tenantId, userId: s.userId } }
const server = () => new URL(api.defaults.baseURL || '/', window.location.origin).href
export const countStorageKey = (suffix = '') => { const s = owner(); return `stock-count:${server()}:${s.tenantId}:${s.userId}:${suffix}` }
interface QueuedCommand { id: string; request: Record<string, unknown>; uncertain: boolean; resolving?: boolean }
interface Batch { server: string; tenant: string; actor: string; countId: string | null; before: CountDetail | null; commands: QueuedCommand[]; cursor: number }
function pending(): Batch | null {
  const raw = durableBrowserStorage().getItem(countStorageKey('pending')); if (!raw) return null
  const v: unknown = JSON.parse(raw), s = owner()
  if (!record(v) || v.server !== server() || v.tenant !== s.tenantId || v.actor !== s.userId || !(v.countId === null || uuid(v.countId)) || !count(v.cursor) || !Array.isArray(v.commands) || !v.commands.length || v.cursor >= v.commands.length || v.commands.some(c => !record(c) || !uuid(c.id) || !record(c.request) || c.request.operation_id !== c.id || typeof c.uncertain !== 'boolean' || c.resolving !== undefined && typeof c.resolving !== 'boolean')) throw new Error('Gespeicherte Inventurbuchung ist ungültig oder gehört zu einem anderen Konto.')
  const batch = v as unknown as Batch
  if (batch.before !== null) batch.before = parseCountDetail(batch.before, s.tenantId)
  if (batch.countId !== (batch.before?.check.id || null)) throw new Error('Gespeicherter Inventurbezug stimmt nicht überein.')
  for (const [index, command] of batch.commands.entries()) validateRequest(batch.before, command.request, index)
  return batch
}
function validateRequest(before: CountDetail | null, r: Record<string, unknown>, index: number) {
  const fail = () => { throw new Error('Ungültige gespeicherte Inventuränderung.') }
  if (!uuid(r.operation_id)) fail()
  if (!before) {
    if (!Array.isArray(r.location_ids) || !r.location_ids.length || r.location_ids.length > 50 || !r.location_ids.every(id => id === null || uuid(id)) || new Set(r.location_ids).size !== r.location_ids.length || typeof r.notes !== 'string' || !r.notes.trim() || new TextEncoder().encode(r.notes).length > 2000 || 'equipment_ids' in r && (!Array.isArray(r.equipment_ids) || !r.equipment_ids.length || r.equipment_ids.length > 500 || r.equipment_ids.length * r.location_ids.length > 5000 || !r.equipment_ids.every(uuid) || new Set(r.equipment_ids).size !== r.equipment_ids.length)) fail()
    return
  }
  if (r.expected_revision !== before.check.revision + index || !['measure', 'include_equipment', 'recount_equipment', 'complete', 'cancel'].includes(String(r.action))) fail()
  if (r.action === 'measure') {
    if (!uuid(r.equipment_id) || !(r.location_id === null || uuid(r.location_id)) || !before.lines.some(l => l.equipment_id === r.equipment_id && l.location_id === r.location_id) || !count(r.measured_available) || !count(r.measured_blocked) || Number(r.measured_available) > 2147483647 || Number(r.measured_blocked) > 2147483647 || typeof r.notes !== 'string' || new TextEncoder().encode(r.notes).length > 2000) fail()
  } else if (r.action === 'include_equipment' || r.action === 'recount_equipment') { if (!uuid(r.equipment_id)) fail() }
  else if (typeof r.reason !== 'string' || !r.reason.trim() || new TextEncoder().encode(r.reason).length > 2000) fail()
}
function proof(result: CountResult, queued: QueuedCommand, batch: Batch) {
  const r = queued.request, before = batch.before, fail = () => { throw new Error('Inventurbestätigung passt nicht zur gespeicherten Änderung. Dieselbe Buchung erneut senden.') }
  const action = batch.countId ? r.action : 'create'
  if (result.operation_id !== queued.id || result.actor_id !== batch.actor || result.action !== action || batch.countId && result.count_id !== batch.countId) fail()
  if (action === 'create') {
    if (result.lines.length !== 0 || result.changes.length !== 0 || result.check.measured_line_count !== 0 || result.check.equipment_count > 500 || result.check.line_count !== result.check.equipment_count * result.check.location_ids.length || result.check.line_count > 5000 || result.check.created_by !== batch.actor || result.check.completed_by !== null || result.check.completed_at !== null || result.check.status !== 'in_progress' || result.check.scope_mode !== ('equipment_ids' in r ? 'subset' : 'all') || Array.isArray(r.equipment_ids) && result.check.equipment_count !== r.equipment_ids.length || result.check.revision !== 1 || result.check.notes !== r.notes || JSON.stringify([...result.check.location_ids].sort()) !== JSON.stringify([...(r.location_ids as (string | null)[])].sort())) fail()
    return
  }
  if (!before || result.check.revision !== Number(r.expected_revision) + 1 || JSON.stringify(result.check.location_ids) !== JSON.stringify(before.check.location_ids)) fail()
  if (action === 'measure') {
    const line = result.lines.find(l => l.equipment_id === r.equipment_id && l.location_id === r.location_id)
    const old = before?.lines.find(l => l.equipment_id === r.equipment_id && l.location_id === r.location_id)
    if (result.lines.length !== 1 || !line || !old || line.measured_available !== r.measured_available || line.measured_blocked !== r.measured_blocked || line.notes !== (r.notes || '') || line.recorded_by !== batch.actor || line.expected_stock_revision !== old.expected_stock_revision || line.expected_available !== old.expected_available || line.expected_blocked !== old.expected_blocked) fail()
  }
  if ((action === 'complete' || action === 'cancel') && result.reason !== r.reason) fail()
  if (action === 'cancel' && result.check.status !== 'cancelled') fail()
  if (action === 'recount_equipment' && (result.lines.length !== before?.check.location_ids.length || result.lines.some(l => l.equipment_id !== r.equipment_id || l.measured_available !== null || l.measured_blocked !== null))) fail()
  if (action === 'include_equipment' && (result.lines.length !== before?.check.location_ids.length || result.lines.some(l => l.equipment_id !== r.equipment_id))) fail()
  if (action === 'complete' && before) {
    if (result.check.status !== 'completed' || result.check.completed_by !== batch.actor || !result.check.completed_at || result.changes.length !== before.equipment.length || result.lines.length !== before.lines.length || new Set(result.changes.map(c => c.equipment_id)).size !== result.changes.length) fail()
    for (const oldLine of before.lines) { const next = result.lines.find(l => cellKey(l) === cellKey(oldLine)); if (!next || next.measured_available !== oldLine.measured_available || next.measured_blocked !== oldLine.measured_blocked || next.expected_available !== oldLine.expected_available || next.expected_blocked !== oldLine.expected_blocked) fail() }
    for (const change of result.changes) {
      const frozen = before.equipment.find(e => e.equipment_id === change.equipment_id)?.baseline
      if (!frozen || change.before.stock_revision !== frozen.stock_revision || change.after.stock_revision !== frozen.stock_revision + 1 || change.after.quantity_outstanding !== change.before.quantity_outstanding || change.after.quantity_in_transit !== change.before.quantity_in_transit || change.after.condition !== change.before.condition || change.after.is_active !== change.before.is_active) fail()
      if (!frozen) continue
      for (const field of ['quantity_total', 'quantity_available', 'quantity_blocked', 'quantity_outstanding', 'quantity_in_transit', 'condition', 'status', 'is_active'] as const) if (change.before[field] !== frozen[field]) fail()
      const ids = new Set([null, ...frozen.locations.map(l => l.location_id), ...change.before.locations.map(l => l.location_id), ...change.after.locations.map(l => l.location_id), ...before.check.location_ids])
      for (const id of ids) for (const kind of ['available', 'blocked'] as const) {
        const line = before.lines.find(l => l.equipment_id === change.equipment_id && l.location_id === id)
        const expected = before.check.location_ids.includes(id) && line ? line[kind === 'available' ? 'measured_available' : 'measured_blocked'] : bucket(frozen, id, kind)
        if (bucket(change.before, id, kind) !== bucket(frozen, id, kind) || bucket(change.after, id, kind) !== expected) fail()
      }
    }
  }
}
export function assertCountOriginalScope(detail: CountDetail) {
  const raw = browserStorage().getItem(countStorageKey(`subset-origin:${detail.check.id}`)); if (!raw) return
  const origin: unknown = JSON.parse(raw), scope = owner()
  if (!record(origin) || origin.owner_key !== countStorageKey('subset-origin') || !record(origin.request) || !Array.isArray(origin.request.equipment_ids)) throw new Error('Gespeicherter ursprünglicher Inventurumfang ist ungültig.')
  validateRequest(null, origin.request, 0)
  const receipt = parseCountResult(origin.receipt, scope.tenantId)
  proof(receipt, { id: String(origin.request.operation_id), request: origin.request, uncertain: false }, { actor: scope.userId, tenant: scope.tenantId, server: server(), countId: null, before: null, cursor: 0, commands: [] })
  if (detail.check.revision === receipt.check.revision && (detail.check.status !== 'in_progress' || detail.check.completed_by !== null || detail.check.completed_at !== null || detail.check.measured_line_count !== 0 || detail.completion !== null || detail.lines.some(line => line.measured_available !== null || line.measured_blocked !== null || line.recorded_by !== null || line.recorded_at !== null || line.notes !== ''))) throw new Error('Der initiale Inventurumfang enthält unerwartete Zählwerte.')
  const original = origin.request.equipment_ids as string[], actual = new Set(detail.equipment.map(e => e.equipment_id))
  if (receipt.count_id !== detail.check.id || JSON.stringify([...detail.check.location_ids].sort()) !== JSON.stringify([...receipt.check.location_ids].sort()) || detail.check.created_by !== receipt.check.created_by || detail.check.created_at !== receipt.check.created_at || detail.check.notes !== receipt.check.notes || detail.check.scope_mode !== 'subset' || detail.check.revision < receipt.check.revision || original.some(id => !actual.has(id)) || detail.check.revision === receipt.check.revision && actual.size !== original.length) throw new Error('Der geladene Inventurumfang stimmt nicht mit den ursprünglich ausgewählten Artikeln überein. Keine Zählwerte übernehmen.')
}
const canonical = (v: unknown): string => Array.isArray(v) ? `[${v.map(canonical).join(',')}]` : record(v) ? `{${Object.keys(v).sort().map(k => `${JSON.stringify(k)}:${canonical(v[k])}`).join(',')}}` : JSON.stringify(v)
function preserveMeasurements(batch: Batch) {
  if (!batch.before) return
  const key = countStorageKey(`draft:${batch.countId}`), raw = browserStorage().getItem(key)
  const existing: unknown = raw ? JSON.parse(raw) : null
  if (existing !== null && (!record(existing) || !record(existing.rows) || !Number.isSafeInteger(existing.revision))) throw new Error('Lokaler Entwurf ist beschädigt; vor der Klärung sichern.')
  const rows: Record<string, unknown> = {}
  for (const queued of batch.commands.slice(batch.cursor)) { const r = queued.request; if (r.action === 'measure') rows[cellKey({ equipment_id: String(r.equipment_id), location_id: r.location_id as string | null })] = { available: String(r.measured_available), blocked: String(r.measured_blocked), notes: String(r.notes || '') } }
  browserStorage().setItem(key, JSON.stringify({ revision: record(existing) ? existing.revision : batch.before.check.revision, rows: { ...rows, ...(record(existing) ? existing.rows as object : {}) } }))
}
export interface CountResolution { operation_id: string; count_id: string; actor_id: string; tenant_id: string; action: string; outcome: 'accepted' | 'cancelled'; command_hash: string; resolved_at: string; command: Record<string, unknown>; receipt: CountResult | null }
export function parseCountResolution(v: unknown, request: Record<string, unknown>, countId: string | null, before: CountDetail | null, actor: string, tenant: string): CountResolution {
  const queued: QueuedCommand = { id: String(request.operation_id), request, uncertain: true }, batch: Batch = { server: '', tenant, actor, countId, before, commands: [queued], cursor: 0 }
  if (!record(v) || v.operation_id !== queued.id || !uuid(v.count_id) || batch.countId !== null && v.count_id !== batch.countId || v.actor_id !== actor || v.tenant_id !== tenant || v.action !== (batch.countId ? queued.request.action : 'create') || !['accepted', 'cancelled'].includes(String(v.outcome)) || typeof v.command_hash !== 'string' || !/^[0-9a-f]{64}$/.test(v.command_hash) || typeof v.resolved_at !== 'string' || !Number.isFinite(Date.parse(v.resolved_at)) || canonical(v.command) !== canonical(queued.request)) throw new Error('Klärungsbeleg passt nicht zur gespeicherten Inventurbuchung. Auftrag bleibt erhalten.')
  let receipt: CountResult | null = null
  if (v.outcome === 'accepted') { receipt = parseCountResult(v.receipt, tenant); proof(receipt, queued, batch); if (receipt.count_id !== v.count_id) throw new Error('Abweichender Inventurbezug im Klärungsbeleg.') }
  else if (v.receipt !== null) throw new Error('Widersprüchlicher Klärungsbeleg.')
  return { ...(v as unknown as CountResolution), receipt }
}
async function resolveCommand(batch: Batch, queued: QueuedCommand): Promise<CountResult | null> {
  const scope = owner(), key = countStorageKey('pending')
  queued.resolving = true; durableBrowserStorage().setItem(key, JSON.stringify(batch)); assertAuthSession(scope)
  const v: unknown = unwrapStock((await api.post(`${root}/operations/${queued.id}/resolve`, { count_id: batch.countId, command: queued.request }, { authSession: scope })).data)
  assertAuthSession(scope); if (server() !== batch.server) throw new Error('Der Server wurde gewechselt. Klärung im ursprünglichen Server prüfen.')
  const resolution = parseCountResolution(v, queued.request, batch.countId, batch.before, scope.userId, scope.tenantId), receipt = resolution.receipt
  durableBrowserStorage().setItem(countStorageKey('resolution'), JSON.stringify({ result: v, before: batch.before, countId: batch.countId, request: queued.request }))
  if (!receipt) { preserveMeasurements(batch); durableBrowserStorage().removeItem(key) }
  return receipt
}
async function retry(): Promise<CountResult | null> {
  const batch = pending(); if (!batch) return null
  const scope = owner(), key = countStorageKey('pending'); let receipt: CountResult | null = null
  for (; batch.cursor < batch.commands.length;) {
    const queued = batch.commands[batch.cursor], wasUncertain = queued.uncertain
    queued.uncertain = true; durableBrowserStorage().setItem(key, JSON.stringify(batch)); assertAuthSession(scope)
    try {
      if (queued.resolving) { receipt = await resolveCommand(batch, queued); if (!receipt) return null }
      else receipt = parseCountResult(unwrapStock((await api.post(batch.countId ? `${root}/${batch.countId}/commands` : root, queued.request, { authSession: scope, headers: { 'Idempotency-Key': queued.id } })).data), scope.tenantId)
      assertAuthSession(scope); if (server() !== batch.server) throw new Error('Der Server wurde gewechselt. Buchung im ursprünglichen Server prüfen.'); proof(receipt, queued, batch)
    } catch (e) {
      if (!queued.resolving && !wasUncertain && axios.isAxiosError(e) && isDefinitiveRejection(e.response?.status)) durableBrowserStorage().removeItem(key)
      throw e
    }
    if (receipt.action === 'create' && Array.isArray(queued.request.equipment_ids)) durableBrowserStorage().setItem(countStorageKey(`subset-origin:${receipt.count_id}`), JSON.stringify({ owner_key: countStorageKey('subset-origin'), request: queued.request, receipt }))
    // Keep proof across reload even when the following read is unavailable.
    durableBrowserStorage().setItem(countStorageKey('accepted'), JSON.stringify(receipt))
    batch.cursor++
    if (batch.cursor === batch.commands.length) durableBrowserStorage().removeItem(key)
    else durableBrowserStorage().setItem(key, JSON.stringify(batch))
  }
  return receipt
}
async function prepare(before: CountDetail | null, requests: Record<string, unknown>[]) {
  if (!canMoveStock() || requests.some(r => r.action !== 'measure') && !canManageStock(useAuthStore.getState().token)) throw new Error('Keine Berechtigung für diese Inventuränderung.')
  if (pending()) throw new Error('Zuerst die gespeicherte Inventurbuchung bestätigen.')
  const s = owner(), batch: Batch = { server: server(), tenant: s.tenantId, actor: s.userId, countId: before?.check.id || null, before, cursor: 0, commands: requests.map(request => { const id = crypto.randomUUID(); return { id, request: { ...request, operation_id: id }, uncertain: false } }) }
  batch.commands.forEach((c, i) => validateRequest(before, c.request, i))
  if (!batch.commands.length) throw new Error('Keine Zählwerte zum Speichern.')
  durableBrowserStorage().setItem(countStorageKey('pending'), JSON.stringify(batch)); return retry()
}
async function locked<T>(work: () => Promise<T>): Promise<T> { const scope = owner(), endpoint = server(), key = countStorageKey('write-lock'); if (!navigator.locks) throw new Error('Dieser Browser unterstützt keine sichere Inventurwarteschlange. Bitte einen aktuellen Browser verwenden.'); return withTabLock(key, async () => { assertAuthSession(scope); if (server() !== endpoint) throw new Error('Der Server wurde gewechselt. Inventuränderung erneut prüfen.'); return work() }) }
export const stockCounts = {
  pending, retry: () => locked(retry),
  resolution(): CountResolution | null { const raw = durableBrowserStorage().getItem(countStorageKey('resolution')); if (!raw) return null; const saved: unknown = JSON.parse(raw), scope = owner(); if (!record(saved) || !record(saved.request) || !(saved.countId === null || uuid(saved.countId))) throw new Error('Gespeicherter Klärungsbeleg ist beschädigt.'); return parseCountResolution(saved.result, saved.request, saved.countId as string | null, saved.before === null ? null : parseCountDetail(saved.before, scope.tenantId), scope.userId, scope.tenantId) },
  resolve: () => locked(async () => { const batch = pending(); if (!batch) return null; batch.commands[batch.cursor].resolving = true; durableBrowserStorage().setItem(countStorageKey('pending'), JSON.stringify(batch)); return retry() }),
  accepted(): CountResult | null { const raw = durableBrowserStorage().getItem(countStorageKey('accepted')); return raw ? parseCountResult(JSON.parse(raw), owner().tenantId) : null },
  async list(): Promise<CountHeader[]> {
    const scope = owner(), rows: CountHeader[] = []
    for (let page = 1; page <= 10000; page++) {
      const v: unknown = (await api.get(root, { params: { page, per_page: 100 }, authSession: scope, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (value: unknown) => record(value) && !value.error ? { data: value.data, meta: value.meta } : value] })).data
      if (!record(v) || !Array.isArray(v.data) || !record(v.meta) || v.meta.page !== page || !(count(v.meta.total) || v.meta.total === undefined && v.data.length === 0)) throw new Error('Inventurliste konnte nicht vollständig geladen werden.')
      rows.push(...v.data.map(row => parseCountHeader(row, scope.tenantId)))
      if (rows.length === (v.meta.total ?? 0)) return rows
      if (!v.data.length || rows.length > Number(v.meta.total)) throw new Error('Unvollständige Inventurliste.')
    }
    throw new Error('Inventurliste ist zu groß.')
  },
  async detail(id: string) { const s = owner(); const d = parseCountDetail(unwrapStock((await api.get(`${root}/${id}`, { authSession: s })).data), s.tenantId); if (d.check.id !== id) throw new Error('Falsche Inventurantwort.'); assertCountOriginalScope(d); return d },
  create: (scope: CountScope) => locked(async () => {
    assertCountSelection(scope.selectionOwner)
    const articles = scope.equipment_ids ? scope.equipment_ids.length : (await countEquipmentPage(scope.selectionOwner, '', 1)).total
    const limit = countScopeLimit(articles, scope.location_ids.length); if (limit) throw new Error(limit)
    assertCountSelection(scope.selectionOwner)
    return prepare(null, [{ notes: scope.name, location_ids: scope.location_ids, ...('equipment_ids' in scope ? { equipment_ids: scope.equipment_ids } : {}) }])
  }),
  measure: (before: CountDetail, rows: Pick<CountLine, 'equipment_id' | 'location_id' | 'measured_available' | 'measured_blocked' | 'notes'>[]) => locked(() => prepare(before, rows.map((row, index) => ({ ...row, action: 'measure', expected_revision: before.check.revision + index })))),
  command: (before: CountDetail, action: 'complete' | 'cancel' | 'include_equipment' | 'recount_equipment', fields: Record<string, unknown>) => locked(async () => {
    if (action === 'complete') { const fresh = await stockCounts.detail(before.check.id); if (fresh.check.revision !== before.check.revision || fresh.equipment.some(e => e.current_stock_revision !== e.baseline.stock_revision)) throw new Error('Inventur oder Bestand wurde geändert. Aktuelle Daten laden und Zählwerte prüfen.'); }
    return prepare(before, [{ ...fields, action, expected_revision: before.check.revision }])
  }),
}
