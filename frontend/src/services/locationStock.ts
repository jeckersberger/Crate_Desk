import axios from 'axios'
import { api } from './api'
import { assertAuthSession, captureAuthSession } from './authSession'
import { record, count, parseStock, unwrapStock, type EquipmentStock } from '../types/equipmentStock'
import { RentalOperationQueue, isDefinitiveRejection, type PendingRentalWrite } from './rentalOperations'
import { useAuthStore } from '../stores/authStore'
export interface StockLocation { id: string; code: string; tenant_id: string; is_active: boolean }
export type LocatedStock = EquipmentStock & { locations: { location_id: string; quantity_available: number; quantity_blocked: number }[]; unassigned_available: number; unassigned_blocked: number }
export const uuid = (value: unknown): value is string => typeof value === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value)
export function parseLocatedStock(value: unknown, id: string): LocatedStock {
  const stock = parseStock(value, id)
  if (!record(value) || !Array.isArray(value.locations) || !count(value.unassigned_available) || !count(value.unassigned_blocked)) throw new Error('Lagerortbestand ist unvollständig. Bitte erneut laden.')
  const seen = new Set<string>()
  const locations = value.locations.map(row => {
    if (!record(row) || !uuid(row.location_id) || seen.has(row.location_id) || !count(row.quantity_available) || !count(row.quantity_blocked)) throw new Error('Ungültige Lagerortverteilung.')
    seen.add(row.location_id)
    return { location_id: row.location_id, quantity_available: row.quantity_available, quantity_blocked: row.quantity_blocked }
  })
  if (locations.reduce((n, r) => n + r.quantity_available, value.unassigned_available) !== stock.quantity_available || locations.reduce((n, r) => n + r.quantity_blocked, value.unassigned_blocked) !== stock.quantity_blocked) throw new Error('Lagerortverteilung stimmt nicht mit dem Gesamtbestand überein.')
  return { ...stock, locations, unassigned_available: value.unassigned_available, unassigned_blocked: value.unassigned_blocked }
}
function owner() {
  const scope = captureAuthSession()
  if (!scope.userId || !scope.tenantId || !useAuthStore.getState().token) throw new Error('Bitte anmelden.')
  return scope
}
const server = () => new URL(api.defaults.baseURL || '/', window.location.origin).href
const queue = (id: string, scope = owner()) => new RentalOperationQueue(localStorage, `location-write:${server()}:${scope.tenantId}:${scope.userId}:${id}`, () => crypto.randomUUID())
const base = (id: string) => `/api/v1/equipment/${id}`
export const bucket = (s: LocatedStock, id: string | null, kind: 'available' | 'blocked') => id === null ? s[`unassigned_${kind}`] : s.locations.find(r => r.location_id === id)?.[`quantity_${kind}`] || 0
export function canMoveStock() {
  try { const claims: unknown = JSON.parse(atob((useAuthStore.getState().token || '').split('.')[1].replace(/-/g, '+').replace(/_/g, '/'))); return record(claims) && ['admin', 'manager', 'user'].includes(String(claims.role)) } catch { return false }
}
export async function locationCatalog(): Promise<StockLocation[]> {
  const scope = owner(), result: StockLocation[] = []
  for (let page = 1; page <= 10000; page++) {
    const body: unknown = (await api.get('/api/v1/locations', { params: { page, per_page: 100 }, authSession: scope, transformResponse: [
      ...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []),
      (value: unknown) => record(value) && !value.error ? { data: value.data, meta: value.meta } : value,
    ] })).data
    if (record(body) && Array.isArray(body.data) && body.data.length === 0 && record(body.meta) && body.meta.total === undefined) body.meta.total = 0
    if (!record(body) || !Array.isArray(body.data) || !record(body.meta) || body.meta.page !== page || !count(body.meta.total) || !count(body.meta.per_page) || body.meta.per_page < 1) throw new Error('Lagerortkatalog konnte nicht vollständig geladen werden.')
    for (const row of body.data) {
      if (!record(row) || !uuid(row.id) || typeof row.code !== 'string' || !row.code.trim() || row.tenant_id !== scope.tenantId || typeof row.is_active !== 'boolean' || result.some(r => r.id === row.id)) throw new Error('Ungültiger Lagerortkatalog.')
      result.push({ id: row.id, code: row.code, tenant_id: row.tenant_id as string, is_active: row.is_active })
    }
    if (result.length === body.meta.total) { assertAuthSession(scope); return result }
    if (!body.data.length || result.length > body.meta.total) throw new Error('Unvollständiger Lagerortkatalog.')
  }
  throw new Error('Lagerortkatalog ist zu groß.')
}
export interface MoveInput { from_location_id: string | null; to_location_id: string | null; quantity: number; stock_class: 'available' | 'blocked'; reason: string }
export interface LocationReceipt extends MoveInput { operation_id: string; equipment_id: string; actor_id: string; accepted_at: string; action: 'move_stock'; before: LocatedStock; after: LocatedStock }
function receipt(value: unknown, id: string): LocationReceipt {
  if (!record(value) || value.equipment_id !== id || !uuid(value.operation_id) || value.action !== 'move_stock' || !uuid(value.actor_id) || typeof value.accepted_at !== 'string' || !Number.isFinite(Date.parse(value.accepted_at)) || typeof value.reason !== 'string' || !value.reason.trim() || !count(value.quantity) || value.quantity < 1 || !['available', 'blocked'].includes(String(value.stock_class)) || !(value.from_location_id === null || uuid(value.from_location_id)) || !(value.to_location_id === null || uuid(value.to_location_id))) throw new Error('Ungültiger Umlagerungsbeleg.')
  return { ...value, before: parseLocatedStock(value.before, id), after: parseLocatedStock(value.after, id) } as LocationReceipt
}
function validate(before: LocatedStock, input: MoveInput) {
  if (!canMoveStock() || before.reconciliation_required || !(input.from_location_id === null || uuid(input.from_location_id)) || !(input.to_location_id === null || uuid(input.to_location_id)) || input.from_location_id === input.to_location_id || !['available', 'blocked'].includes(input.stock_class) || !count(input.quantity) || input.quantity < 1 || input.quantity > bucket(before, input.from_location_id, input.stock_class) || typeof input.reason !== 'string' || !input.reason.trim() || new TextEncoder().encode(input.reason).length > 2000) throw new Error('Bitte unterschiedliche Lagerorte, eine vorhandene Menge und einen Grund angeben.')
}
async function send(id: string, op: PendingRentalWrite, scope = owner()) {
  assertAuthSession(scope)
  const before = parseLocatedStock(op.body.before, id), command = op.body.command
  if (!record(command) || op.method !== 'POST' || op.url !== `${base(id)}/location-commands` || !uuid(op.operationId) || command.operation_id !== op.operationId || command.action !== 'move_stock' || command.expected_revision !== before.stock_revision || op.body.server !== server() || op.body.tenant !== scope.tenantId || op.body.actor !== scope.userId) throw new Error('Gespeicherte Umlagerung gehört nicht zu dieser Sitzung.')
  validate(before, command as unknown as MoveInput)
  const saved = queue(id, scope)
  saved.markUncertain(op.operationId)
  let response: unknown
  try { response = (await api.post(op.url, command, { authSession: scope, headers: { 'Idempotency-Key': op.operationId } })).data } catch (error) {
    if (!op.uncertain && axios.isAxiosError(error) && isDefinitiveRejection(error.response?.status)) saved.settle(op.operationId)
    throw error
  }
  const result = receipt(unwrapStock(response), id)
  assertAuthSession(scope)
  const fail = () => { throw new Error('Bestätigung passt nicht zur Umlagerung. Dieselbe Umlagerung erneut senden.') }
  if (result.operation_id !== op.operationId || result.actor_id !== scope.userId || result.after.stock_revision !== before.stock_revision + 1) fail()
  for (const key of ['reason', 'stock_class', 'quantity', 'from_location_id', 'to_location_id'] as const) if (result[key] !== command[key]) fail()
  for (const key of ['quantity_total', 'quantity_available', 'quantity_blocked', 'quantity_outstanding', 'quantity_in_transit', 'condition', 'status', 'is_active', 'reconciliation_required'] as const) if (result.before[key] !== before[key] || result.after[key] !== before[key]) fail()
  if (result.before.stock_revision !== before.stock_revision || result.before.prepared_remaining !== result.after.prepared_remaining || JSON.stringify(result.after.conflicts) !== JSON.stringify(result.before.conflicts)) fail()
  const ids = new Set([null, ...before.locations.map(r => r.location_id), ...result.before.locations.map(r => r.location_id), ...result.after.locations.map(r => r.location_id), result.from_location_id, result.to_location_id])
  for (const location of ids) for (const kind of ['available', 'blocked'] as const) {
    const expected = bucket(before, location, kind) + (kind === result.stock_class ? (location === result.to_location_id ? result.quantity : 0) - (location === result.from_location_id ? result.quantity : 0) : 0)
    if (bucket(result.before, location, kind) !== bucket(before, location, kind) || bucket(result.after, location, kind) !== expected) fail()
  }
  saved.settle(op.operationId)
}
export const locationStock = {
  async snapshot(id: string) { const scope = owner(); const result = parseLocatedStock(unwrapStock((await api.get(`${base(id)}/stock`, { authSession: scope })).data), id); assertAuthSession(scope); return result },
  async history(id: string) { const scope = owner(); const data = unwrapStock((await api.get(`${base(id)}/location-history`, { authSession: scope })).data); if (!Array.isArray(data)) throw new Error('Umlagerungshistorie konnte nicht geladen werden.'); return data.map(row => receipt(row, id)) },
  pending: (id: string) => queue(id).pending(),
  async retry(id: string) { const scope = owner(), op = queue(id, scope).pending(); if (op) await send(id, op, scope) },
  async move(before: LocatedStock, input: MoveInput) {
    const scope = owner(); validate(before, input)
    const operationId = crypto.randomUUID()
    const saved = new RentalOperationQueue(localStorage, `location-write:${server()}:${scope.tenantId}:${scope.userId}:${before.equipment_id}`, () => operationId)
    const op = saved.prepare('POST', `${base(before.equipment_id)}/location-commands`, { before, server: server(), tenant: scope.tenantId, actor: scope.userId,
      command: { ...input, action: 'move_stock', operation_id: operationId, expected_revision: before.stock_revision } })
    await send(before.equipment_id, op, scope)
  },
}
