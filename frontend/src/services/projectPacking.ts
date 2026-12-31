import axios from 'axios'
import { bucket, locationCatalog, locationStock } from './locationStock'
import { api } from './api'
import { useAuthStore } from '../stores/authStore'
import { assertAuthSession, captureAuthSession, type AuthSession } from './authSession'
import { RentalOperationQueue, isDefinitiveRejection, rentalUuidV5, type PendingRentalWrite } from './rentalOperations'
import { isRecord, isUuid, integer, parsePackItem, parsePacklist, unwrapPacking, type PackItem, type Packlist, type PackingEquipment } from './packingTypes'
import { damagedReturn, type DamagedReturn } from './damagedReturns'
import { deviceName } from './scanResolve'
import type { ProjectAllocation } from './projectRental'
export type { PackItem, Packlist, PackingEquipment } from './packingTypes'
type Kind = 'create' | 'bind' | 'packed' | 'remove' | 'reconcile' | 'movement' | 'status'

function session(): AuthSession {
  const scope = captureAuthSession()
  if (!scope.tenantId || !scope.userId || !useAuthStore.getState().token) throw new Error('Bitte anmelden, bevor Sie die Packliste ändern.')
  return scope
}
const server = () => new URL(api.defaults.baseURL || '/', window.location.origin).href
function queue(projectId: string, scope = session()) {
  return new RentalOperationQueue(localStorage, `packing-write:${scope.tenantId}:${scope.userId}:${projectId}`, () => crypto.randomUUID())
}
async function list(projectId: string, scope = session()): Promise<Packlist[]> {
  const data = unwrapPacking((await api.get<unknown>('/api/v1/packlists', { params: { project_id: projectId }, authSession: scope })).data)
  if (!Array.isArray(data)) throw new Error('Packlisten konnten nicht geladen werden.')
  return data.map(row => parsePacklist(row, projectId))
}
async function items(projectId: string, packlistId: string): Promise<PackItem[]> {
  const scope = session()
  if (!(await list(projectId, scope)).some(row => row.id === packlistId)) throw new Error('Packliste gehört nicht zu diesem Projekt.')
  const data = unwrapPacking((await api.get<unknown>(`/api/v1/packlists/${packlistId}/items`, { authSession: scope })).data)
  if (!Array.isArray(data)) throw new Error('Packpositionen konnten nicht geladen werden.')
  return data.map(row => parsePackItem(row, packlistId))
}
async function send(projectId: string, op: PendingRentalWrite, scope: AuthSession): Promise<DamagedReturn | null> {
  assertAuthSession(scope)
  const { kind, request, expected } = op.body
  if ('server' in op.body && (op.body.server !== server() || op.body.tenant !== scope.tenantId || op.body.actor !== scope.userId)) throw new Error('Gespeicherte Packänderung gehört zu einem anderen Server oder Konto.')
  if (!isRecord(request) || !isRecord(expected) || expected.project_id !== projectId || !isUuid(op.operationId)) throw new Error('Gespeicherte Packänderung ist ungültig.')
  const base = `/api/v1/packlists/${expected.packlist_id}`
  const rowPath = `${base}/items/${expected.id}`
  const allowed = kind === 'create' && op.method === 'POST' && op.url === '/api/v1/packlists' && request.project_id === projectId && request.name === expected.name ||
    isUuid(expected.packlist_id) && (
      kind === 'bind' && op.method === 'POST' && op.url === `${base}/items` && request.allocation_id === expected.allocation_id ||
      kind === 'status' && op.method === 'PATCH' && op.url === `${base}/status` && request.status === expected.status ||
      isUuid(expected.id) && (
        kind === 'packed' && op.method === 'PATCH' && op.url === `${rowPath}/packed` && request.quantity_packed === expected.quantity_packed && request.expected_revision === expected.prior_revision ||
        kind === 'remove' && op.method === 'DELETE' && op.url === rowPath && request.expected_revision === expected.prior_revision ||
        kind === 'reconcile' && op.method === 'POST' && op.url === `${rowPath}/reconcile` && request.allocation_id === expected.allocation_id ||
        kind === 'movement' && op.method === 'POST' && op.url === `${rowPath}/movements` && request.action === expected.action && request.quantity === expected.quantity && request.disposition === expected.disposition))
  const explicitLocation = kind === 'movement' && ('location_id' in request || 'source_unassigned' in request)
  if (explicitLocation && (!(request.location_id === null || isUuid(request.location_id) || request.action === 'checkout' && request.source_unassigned === true && !('location_id' in request)) ||
      request.location_id !== expected.location_id || request.source_unassigned !== expected.source_unassigned || request.notes !== expected.notes)) throw new Error('Gespeicherter Lagerort passt nicht zur Packbuchung.')
  if (!allowed) throw new Error('Gespeicherte Packänderung passt nicht zum Auftrag. Bitte Support verständigen.')
  if (kind !== 'create' && !(await list(projectId, scope)).some(row => row.id === expected.packlist_id)) throw new Error('Packliste gehört nicht zu diesem Projekt.')
  assertAuthSession(scope)
  const saved = queue(projectId, scope)
  saved.markUncertain(op.operationId)
  try {
    const data = unwrapPacking((await api.request<unknown>({ method: op.method, url: op.url, data: request,
      headers: { 'Idempotency-Key': op.operationId }, authSession: scope })).data)
    assertAuthSession(scope)
    const invalid = () => { throw new Error('Unvollständige Packbestätigung. Bitte dieselbe Änderung erneut senden.') }
    if (kind === 'create' || kind === 'status') {
      const result = parsePacklist(data, projectId)
      const id = kind === 'create' ? await rentalUuidV5(scope.tenantId!, 'packlist:' + op.operationId) : expected.packlist_id
      if (result.id !== id || result.operation_id !== op.operationId || result.name !== expected.name ||
          result.status !== (kind === 'create' ? 'draft' : expected.status)) invalid()
    } else {
      if (!isRecord(data) || data.operation_id !== op.operationId) invalid()
      const result = parsePackItem(kind === 'movement' && isRecord(data) ? data.item : data, String(expected.packlist_id))
      const id = kind === 'bind' ? await rentalUuidV5(scope.tenantId!, 'packitem:' + op.operationId) : expected.id
      if (result.id !== id || result.equipment_id !== expected.equipment_id || result.allocation_id !== expected.allocation_id ||
          result.reconciliation_required) invalid()
      if (kind === 'movement') {
        if (!isRecord(data) || data.action !== expected.action || data.quantity !== expected.quantity ||
            (expected.action === 'checkin' ? data.disposition !== expected.disposition : data.disposition != null && data.disposition !== '') ||
            !integer(expected.prior_revision) || result.packing_revision < expected.prior_revision) invalid()
        if (explicitLocation && (!isRecord(data) || !integer(data.stock_revision) || data.stock_revision < 1 ||
            data.from_location_id !== (expected.action === 'checkout' ? expected.location_id ?? null : null) ||
            data.to_location_id !== (expected.action === 'checkin' ? expected.location_id : null))) invalid()
      } else if (result.packing_revision !== expected.packing_revision ||
        (kind === 'packed' && result.quantity_packed !== expected.quantity_packed) || (kind === 'remove' && result.status !== 'removed')) invalid()
    }
    assertAuthSession(scope)
    saved.settle(op.operationId)
    return kind === 'movement' ? damagedReturn(op) : null
  } catch (error) {
    if (!op.uncertain && axios.isAxiosError(error) && isDefinitiveRejection(error.response?.status)) saved.settle(op.operationId)
    throw error
  }
}
async function prepare(projectId: string, kind: Kind, method: PendingRentalWrite['method'], url: string, request: Record<string, unknown>, expected: Record<string, unknown>) {
  const scope = session()
  const operation = queue(projectId, scope).prepare(method, url, { kind, request, server: server(), tenant: scope.tenantId, actor: scope.userId, expected: { ...expected, project_id: projectId } })
  const damage = await send(projectId, operation, scope)
  return { damage, operationId: operation.operationId, tenantId: scope.tenantId! }
}
function identity(item: PackItem) {
  return { id: item.id, packlist_id: item.packlist_id, equipment_id: item.equipment_id, allocation_id: item.allocation_id,
    quantity_planned: item.quantity_planned, prior_revision: item.packing_revision, packing_revision: item.packing_revision + 1 }
}
export const projectPacking = {
  list, items,
  async equipment(id: string): Promise<PackingEquipment> {
    const data = unwrapPacking((await api.get<unknown>(`/api/v1/equipment/${id}`)).data)
    if (!isRecord(data) || data.id !== id || typeof data.name !== 'string') throw new Error('Equipmentdetails konnten nicht geladen werden.')
    const loan = isRecord(data.loan) ? data.loan : {}, code = data.barcode || loan.barcode
    return { id, name: deviceName(data), barcode: typeof code === 'string' ? code : '',
      location: typeof data.storage_location === 'string' ? data.storage_location : typeof data.location_name === 'string' ? data.location_name :
        typeof data.location_id === 'string' ? `Lagerort ${data.location_id}` : 'Lagerort nicht hinterlegt' }
  },
  pending: (projectId: string) => queue(projectId).pending(),
  async retry(projectId: string) { const scope = session(); const op = queue(projectId, scope).pending(); return op && send(projectId, op, scope) },
  async create(projectId: string, name: string) {
    if (!name.trim()) throw new Error('Bitte einen Packlistennamen angeben.')
    const accepted = await prepare(projectId, 'create', 'POST', '/api/v1/packlists', { project_id: projectId, name: name.trim() }, { name: name.trim() })
    return rentalUuidV5(accepted.tenantId, 'packlist:' + accepted.operationId)
  },
  async bind(projectId: string, packlistId: string, allocation: ProjectAllocation, legacy?: PackItem) {
    if (allocation.project_id !== projectId || allocation.status === 'released' || !isUuid(allocation.id) ||
        legacy && legacy.equipment_id !== allocation.equipment_id) throw new Error('Bitte eine passende aktive Projektzuweisung wählen.')
    await prepare(projectId, legacy ? 'reconcile' : 'bind', 'POST', `/api/v1/packlists/${packlistId}/items${legacy ? `/${legacy.id}/reconcile` : ''}`,
      { allocation_id: allocation.id }, { id: legacy?.id, packlist_id: packlistId, equipment_id: allocation.equipment_id,
        allocation_id: allocation.id, quantity_planned: allocation.quantity, packing_revision: 1 })
  },
  async packed(projectId: string, item: PackItem, quantity: number) {
    if (item.reconciliation_required || !integer(quantity) || quantity < item.quantity_checked_out || quantity > item.quantity_planned) throw new Error('Ungültige Packmenge.')
    await prepare(projectId, 'packed', 'PATCH', `/api/v1/packlists/${item.packlist_id}/items/${item.id}/packed`,
      { quantity_packed: quantity, expected_revision: item.packing_revision }, { ...identity(item), quantity_packed: quantity })
  },
  async remove(projectId: string, item: PackItem) {
    if (item.reconciliation_required || item.quantity_checked_out || item.quantity_packed) throw new Error('Nur ungepackte, noch nie ausgegebene Positionen können entfernt werden.')
    await prepare(projectId, 'remove', 'DELETE', `/api/v1/packlists/${item.packlist_id}/items/${item.id}`,
      { expected_revision: item.packing_revision }, identity(item))
  },
  async move(projectId: string, item: PackItem, action: 'checkout' | 'checkin', quantity: number, disposition: 'serviceable' | 'damaged', notes: string, locationId: string | null) {
    const scope = session()
    if (locationId !== null && !isUuid(locationId)) throw new Error('Bitte einen Lagerort auswählen.')
    const [catalog, stock] = await Promise.all([locationCatalog(), locationStock.snapshot(item.equipment_id)])
    assertAuthSession(scope)
    const location = catalog.find(row => row.id === locationId)
    if (locationId !== null && (!location || action === 'checkin' && !location.is_active)) throw new Error('Der gewählte Lagerort ist nicht für diese Bewegung verfügbar.')
    if (stock.reconciliation_required || action === 'checkout' && quantity > bucket(stock, locationId, 'available')) throw new Error('Am gewählten Lagerort ist nicht genügend geprüfter Bestand vorhanden.')
    const maximum = action === 'checkout' ? item.quantity_packed - item.quantity_checked_out : item.outstanding
    if (item.reconciliation_required || !integer(quantity) || quantity < 1 || quantity > maximum) throw new Error('Ungültige Bewegungsmenge.')
    const request = { action, quantity, notes, ...(action === 'checkout' && locationId === null ? { source_unassigned: true } : { location_id: locationId }), ...(action === 'checkin' ? { disposition } : {}) }
    return (await prepare(projectId, 'movement', 'POST', `/api/v1/packlists/${item.packlist_id}/items/${item.id}/movements`, request, { ...identity(item), ...request })).damage
  },
  async status(projectId: string, packlist: Packlist, status: 'packing' | 'complete') {
    await prepare(projectId, 'status', 'PATCH', `/api/v1/packlists/${packlist.id}/status`, { status }, { packlist_id: packlist.id, name: packlist.name, status })
  },
}
