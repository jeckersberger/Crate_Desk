import axios from 'axios'
import { bucket, parseLocatedStock } from './locationStock'
import { api } from './api'
import { useAuthStore } from '../stores/authStore'
import { captureAuthSession, assertAuthSession, type AuthSession } from './authSession'
import { RentalOperationQueue, isDefinitiveRejection, type PendingRentalWrite } from './rentalOperations'
import { conditionValid, count, parseReceipt, parseStock, record, serviceState, unwrapStock, type EquipmentStock, type StockCorrection, type StockReceipt } from '../types/equipmentStock'

function owner() {
  const scope = captureAuthSession()
  if (!scope.tenantId || !scope.userId || !useAuthStore.getState().token) throw new Error('Bitte anmelden, um den Bestand zu prüfen.')
  return scope
}
export function canManageStock(token: string | null): boolean {
  const role = stockRole(token)
  return role === 'admin' || role === 'manager'
}
export function canAdministerStock(token: string | null): boolean {
  return stockRole(token) === 'admin'
}
function stockRole(token: string | null): unknown {
  try {
    const claims: unknown = JSON.parse(atob((token || '').split('.')[1].replace(/-/g, '+').replace(/_/g, '/')))
    return record(claims) ? claims.role : undefined
  } catch { return undefined }
}
const path = (id: string) => `/api/v1/equipment/${id}`
const queue = (id: string, scope: AuthSession) => new RentalOperationQueue(localStorage, `equipment-stock-write:${scope.tenantId}:${scope.userId}:${id}`, () => crypto.randomUUID())
function validateCommand(before: EquipmentStock, command: Record<string, unknown>) {
  if (command.expected_revision !== before.stock_revision || typeof command.reason !== 'string' || !command.reason.trim() || new TextEncoder().encode(command.reason).length > 2000) throw new Error('Bestandsrevision und Grund (höchstens 2000 UTF-8-Bytes) sind erforderlich.')
  const quantity = (value: unknown): value is number => count(value) && value <= 2147483647
  if (command.action === 'reconcile_stock') {
    if (!quantity(command.quantity_total) || !quantity(command.quantity_available) || !quantity(command.quantity_blocked) ||
        command.quantity_total !== command.quantity_available + command.quantity_blocked + before.quantity_outstanding + before.quantity_in_transit ||
        !conditionValid(command.condition) || !['ready', 'maintenance', 'retired'].includes(String(command.service_state)) ||
        ['damaged', 'decommissioned'].includes(command.condition) && command.quantity_available > 0) throw new Error('Ungültige Zählung oder widersprüchlicher Gesamtzustand.')
  } else if (command.action !== 'release_repaired' || !quantity(command.quantity) || command.quantity < 1 || command.quantity > before.quantity_blocked) throw new Error('Ungültige Freigabemenge.')
  if (before.locations) {
    const located = parseLocatedStock(before, before.equipment_id)
    if (command.action === 'reconcile_stock' && (Number(command.quantity_available) < located.quantity_available - located.unassigned_available || Number(command.quantity_blocked) < located.quantity_blocked - located.unassigned_blocked)) throw new Error('Lagerortzuordnungen bleiben erhalten. Die Zählung darf die zugeordneten Mengen nicht unterschreiten; zuerst umlagern.')
    if (command.action === 'release_repaired' && Number(command.quantity) > bucket(located, typeof command.source_location_id === 'string' ? command.source_location_id : null, 'blocked')) throw new Error('Die Freigabemenge überschreitet den gesperrten Bestand am gewählten Lagerort.')
  }

}
function readyStatus(total: number, available: number, blocked: number, outstanding: number, transit: number) {
  return available > 0 || total === 0 ? 'available' : blocked === total && total > 0 ? 'damaged' : outstanding > 0 ? 'checked_out' : transit > 0 ? 'in_transit' : 'damaged'
}
async function snapshot(id: string, scope = owner()): Promise<EquipmentStock> {
  return parseStock(unwrapStock((await api.get<unknown>(`${path(id)}/stock`, { authSession: scope })).data), id)
}
async function history(id: string, scope = owner()): Promise<StockReceipt[]> {
  const data = unwrapStock((await api.get<unknown>(`${path(id)}/stock-history`, { authSession: scope })).data)
  if (!Array.isArray(data)) throw new Error('Bestandshistorie konnte nicht geladen werden.')
  return data.map(row => {
    if (!record(row)) throw new Error('Unvollständiger Bestandsbeleg.')
    const result = parseReceipt(row.result, id)
    if (row.actor_id !== result.actor_id || row.reason !== result.reason) throw new Error('Widersprüchlicher Bestandsbeleg.')
    return result
  })
}
async function send(id: string, operation: PendingRentalWrite, scope: AuthSession): Promise<void> {
  assertAuthSession(scope)
  if (!canManageStock(useAuthStore.getState().token)) throw new Error('Bestandsänderungen sind nur für Administratoren und Manager möglich.')
  const { command, before: storedBefore } = operation.body
  const before = parseStock(storedBefore, id)
  if (!record(command) || !/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(operation.operationId) || operation.method !== 'POST' || operation.url !== `${path(id)}/stock-commands` ||
      command.expected_revision !== before.stock_revision || typeof command.reason !== 'string' || !command.reason.trim() ||
      !['reconcile_stock', 'release_repaired'].includes(String(command.action))) throw new Error('Gespeicherte Bestandsänderung ist ungültig. Bitte Support verständigen.')
  validateCommand(before, command)
  const saved = queue(id, scope)
  saved.markUncertain(operation.operationId)
  try {
    const response = await api.post<unknown>(operation.url, command, { headers: { 'Idempotency-Key': operation.operationId }, authSession: scope })
    assertAuthSession(scope)
    const result = parseReceipt(unwrapStock(response.data), id)
    const invalid = () => { throw new Error('Bestandsbestätigung passt nicht zur Buchung. Dieselbe Änderung erneut senden.') }
    if (result.operation_id !== operation.operationId || result.action !== command.action || result.reason !== command.reason ||
        result.actor_id !== scope.userId || result.before.stock_revision !== before.stock_revision ||
        result.after.stock_revision !== before.stock_revision + 1 || result.after.reconciliation_required) invalid()
    const fields = ['quantity_total', 'quantity_available', 'quantity_blocked', 'quantity_outstanding', 'quantity_in_transit', 'condition', 'status', 'is_active'] as const
    if (fields.some(field => result.before[field] !== before[field]) || result.after.quantity_outstanding !== before.quantity_outstanding || result.after.quantity_in_transit !== before.quantity_in_transit || result.after.is_active !== before.is_active) invalid()
    if (command.action === 'reconcile_stock') {
      if (result.after.quantity_total !== command.quantity_total || result.after.quantity_available !== command.quantity_available ||
          result.after.quantity_blocked !== command.quantity_blocked || result.after.condition !== command.condition ||
          serviceState(result.after) !== command.service_state) invalid()
    } else if (!count(command.quantity) || result.after.quantity_total !== before.quantity_total ||
        result.after.quantity_available !== before.quantity_available + command.quantity || result.after.quantity_blocked !== before.quantity_blocked - command.quantity || result.after.condition !== before.condition) invalid()
    if (before.locations) {
      const old = parseLocatedStock(before, id), next = parseLocatedStock(result.after, id)
      const acknowledgedBefore = parseLocatedStock(result.before, id)
      const source = typeof command.source_location_id === 'string' ? command.source_location_id : null
      const ids = new Set([null, ...old.locations.map(r => r.location_id), ...next.locations.map(r => r.location_id), ...acknowledgedBefore.locations.map(r => r.location_id)])
      for (const location of ids) for (const kind of ['available', 'blocked'] as const) {
        if (bucket(acknowledgedBefore, location, kind) !== bucket(old, location, kind)) invalid()
        if (command.action === 'release_repaired') {
          const delta = location === source ? Number(command.quantity) * (kind === 'available' ? 1 : -1) : 0
          if (bucket(next, location, kind) !== bucket(old, location, kind) + delta) invalid()
        } else if (location !== null && bucket(next, location, kind) !== bucket(old, location, kind)) invalid()
      }
    }
    const expectedStatus = command.action === 'reconcile_stock' && command.service_state !== 'ready' ? command.service_state === 'maintenance' ? 'in_maintenance' : 'retired' :
      readyStatus(result.after.quantity_total, result.after.quantity_available, result.after.quantity_blocked, result.after.quantity_outstanding, result.after.quantity_in_transit)
    if (result.after.status !== expectedStatus) invalid()
    assertAuthSession(scope)
    saved.settle(operation.operationId)
  } catch (error) {
    if (!operation.uncertain && axios.isAxiosError(error) && isDefinitiveRejection(error.response?.status)) saved.settle(operation.operationId)
    throw error
  }
}
async function prepare(stock: EquipmentStock, command: Record<string, unknown>) {
  const scope = owner()
  if (!canManageStock(useAuthStore.getState().token)) throw new Error('Keine Berechtigung für Bestandsänderungen.')
  validateCommand(stock, command)
  const saved = queue(stock.equipment_id, scope)
  await send(stock.equipment_id, saved.prepare('POST', `${path(stock.equipment_id)}/stock-commands`, { command, before: stock }), scope)
}
export const equipmentStock = {
  snapshot, history,
  async load(id: string) { const scope = owner(); const [stock, receipts] = await Promise.all([snapshot(id, scope), history(id, scope)]); assertAuthSession(scope); return { stock, receipts } },
  pending: (id: string) => queue(id, owner()).pending(),
  async retry(id: string) { const scope = owner(); const operation = queue(id, scope).pending(); if (operation) await send(id, operation, scope) },
  async reconcile(stock: EquipmentStock, correction: StockCorrection) {
    if (!correction.reason.trim()) throw new Error('Bitte einen Grund angeben.')
    await prepare(stock, { action: 'reconcile_stock', expected_revision: stock.stock_revision, ...correction, reason: correction.reason.trim() })
  },
  async release(stock: EquipmentStock, quantity: number, reason: string, sourceLocationId?: string) {
    if (!reason.trim() || !count(quantity) || quantity < 1 || quantity > stock.quantity_blocked) throw new Error('Bitte gültige Freigabemenge und Grund angeben.')
    await prepare(stock, { ...(sourceLocationId ? { source_location_id: sourceLocationId } : {}), action: 'release_repaired', expected_revision: stock.stock_revision, quantity, reason: reason.trim() })
  },
}
