import axios from 'axios'
import { api } from './api'
import { useAuthStore } from '../stores/authStore'
import { assertAuthSession, captureAuthSession, type AuthSession } from './authSession'
import { RentalOperationQueue, isDefinitiveRejection, type PendingRentalWrite } from './rentalOperations'
import { equipmentInput, itemBatch, typeInput } from './equipmentInputs'
import { object, rawTimestamp, uuid } from './equipmentWire'
import { masterdataActions, parseMasterdataReceipt, type MasterdataKind, type MasterdataReceipt, type EquipmentCreateReceipt,
  type EquipmentUpdateReceipt, type TypeCreateReceipt, type TypeUpdateReceipt, type TypeItemsReceipt } from './equipmentMasterdataReceipts'
import type { EquipmentInput, EquipmentMetadataInput, EquipmentTypeInput, EquipmentTypeMetadataInput, ItemBatchInput } from '../types/equipment'
export type { MasterdataReceipt, MasterdataKind } from './equipmentMasterdataReceipts'

type Owner = AuthSession & { tenantId: string; userId: string; server: string }
export interface PendingMasterdata extends PendingRentalWrite { kind: MasterdataKind }
function owner(): Owner {
  const scope = captureAuthSession()
  if (!uuid(scope.tenantId) || !uuid(scope.userId) || !useAuthStore.getState().token) throw new Error('Bitte anmelden.')
  return { ...scope, tenantId: scope.tenantId, userId: scope.userId, server: new URL(api.defaults.baseURL || '/', window.location.origin).href }
}
function assertOwner(scope: Owner) {
  assertAuthSession(scope)
  if (owner().server !== scope.server) throw new Error('Server wurde gewechselt. Vorgang im ursprünglichen System prüfen.')
}
function writable() {
  try {
    const claims: unknown = JSON.parse(atob((useAuthStore.getState().token || '').split('.')[1].replace(/-/g, '+').replace(/_/g, '/')))
    if (object(claims) && (claims.role === 'admin' || claims.role === 'manager')) return
  } catch { /* Deny malformed role claims. */ }
  throw new Error('Stammdatenänderungen sind nur für Administratoren und Manager möglich.')
}
const queue = (scope: Owner, operationId?: string) => new RentalOperationQueue(localStorage,
  `equipment-masterdata:${encodeURIComponent(scope.server)}:${scope.tenantId}:${scope.userId}`, () => operationId || crypto.randomUUID())
function kindOf(operation: PendingRentalWrite): MasterdataKind {
  const kind = operation.body.kind
  if (typeof kind !== 'string' || !(kind in masterdataActions) || !object(operation.body.command)) throw new Error('Gespeicherter Stammdatenvorgang ist ungültig.')
  return kind as MasterdataKind
}
function endpoint(kind: MasterdataKind, id?: string): string {
  if (kind === 'equipment_create') return '/api/v1/equipment/create-commands'
  if (kind === 'type_create') return '/api/v1/equipment-types/create-commands'
  if (!uuid(id)) throw new Error('Ungültige Equipment- oder Typ-ID.')
  return `/api/v1/${kind === 'equipment_update' ? 'equipment' : 'equipment-types'}/${id}/${kind === 'type_items' ? 'item-commands' : 'metadata-commands'}`
}
async function send(operation: PendingRentalWrite, scope: Owner): Promise<MasterdataReceipt> {
  assertOwner(scope); writable()
  const kind = kindOf(operation), command = operation.body.command as Record<string, unknown>
  const resourceId = operation.body.resourceId === undefined ? undefined : String(operation.body.resourceId)
  if (operation.method !== 'POST' || operation.url !== endpoint(kind, resourceId) || command.operation_id !== operation.operationId || !uuid(operation.operationId)) throw new Error('Gespeicherter Vorgang passt nicht zum Ziel.')
  if ('expected_updated_at' in command) rawTimestamp(command.expected_updated_at)
  const saved = queue(scope)
  saved.markUncertain(operation.operationId)
  try {
    const response = await api.post<unknown>(operation.url, command, { headers: { 'Idempotency-Key': operation.operationId }, authSession: scope })
    assertOwner(scope)
    const receipt = parseMasterdataReceipt(response.data, kind, operation.operationId, command, scope.tenantId, scope.userId, resourceId)
    // Receipt is a frozen acknowledgement, not the current equipment snapshot.
    saved.settle(operation.operationId)
    return receipt
  } catch (error) {
    if (!operation.uncertain && axios.isAxiosError(error) && isDefinitiveRejection(error.response?.status)) saved.settle(operation.operationId)
    throw error
  }
}
function prepare(kind: MasterdataKind, body: Record<string, unknown>, id?: string, suppliedOperationId?: string): Promise<MasterdataReceipt> {
  if (suppliedOperationId !== undefined && !uuid(suppliedOperationId)) throw new Error('Ungültige Vorgangs-ID.')
  const scope = owner(); writable()
  const operationId = suppliedOperationId ?? crypto.randomUUID()
  const saved = queue(scope, operationId)
  const pending = saved.prepare('POST', endpoint(kind, id), { kind, command: { operation_id: operationId, ...body }, ...(id ? { resourceId: id } : {}) })
  return send(pending, scope)
}
export const equipmentMasterdata = {
  createEquipment: (input: EquipmentInput, operationId?: string) => prepare('equipment_create', { equipment: equipmentInput(input, true) }, undefined, operationId) as Promise<EquipmentCreateReceipt>,
  updateEquipmentMetadata: (id: string, expectedUpdatedAt: string, changes: EquipmentMetadataInput) =>
    prepare('equipment_update', { expected_updated_at: rawTimestamp(expectedUpdatedAt), changes: equipmentInput(changes, false) }, id) as Promise<EquipmentUpdateReceipt>,
  createType: (input: EquipmentTypeInput, initialItems?: ItemBatchInput) =>
    prepare('type_create', { type: typeInput(input, true), ...(initialItems ? { initial_items: itemBatch(initialItems) } : {}) }) as Promise<TypeCreateReceipt>,
  updateType: (id: string, expectedUpdatedAt: string, changes: EquipmentTypeMetadataInput) =>
    prepare('type_update', { expected_updated_at: rawTimestamp(expectedUpdatedAt), changes: typeInput(changes, false) }, id) as Promise<TypeUpdateReceipt>,
  addTypeItems: (id: string, expectedUpdatedAt: string, items: ItemBatchInput) =>
    prepare('type_items', { expected_updated_at: rawTimestamp(expectedUpdatedAt), items: itemBatch(items) }, id) as Promise<TypeItemsReceipt>,
  pending(): PendingMasterdata | null {
    const pending = queue(owner()).pending()
    return pending ? { ...pending, kind: kindOf(pending) } : null
  },
  async retry(): Promise<MasterdataReceipt | null> {
    const scope = owner(), pending = queue(scope).pending()
    return pending ? send(pending, scope) : null
  },
  dismissRejected(): never {
    // Definitive first-attempt rejection is already removed; uncertain writes
    // cannot be forgotten, even when a later retry receives 403 or 409.
    throw new Error('Unbestätigte Vorgänge dürfen nicht gelöscht werden. Bitte exakt erneut prüfen.')
  },
}
