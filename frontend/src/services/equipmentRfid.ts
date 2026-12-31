import axios from 'axios'
import { api } from './api'
import { useAuthStore } from '../stores/authStore'
import { assertAuthSession, captureAuthSession, type AuthSession } from './authSession'
import { RentalOperationQueue, isDefinitiveRejection, type PendingRentalWrite } from './rentalOperations'
import { parseRfidReceipt, parseRfidSnapshot, unwrapRfid, type EquipmentRfidCommand, type EquipmentRfidSnapshot } from '../types/equipmentRfid'

type Owner = AuthSession & { tenantId: string; userId: string }
const uuid = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i
const nilUuid = '00000000-0000-0000-0000-000000000000'
const validUuid = (id: string) => uuid.test(id) && id.toLowerCase() !== nilUuid
const epc = /^(?:[0-9A-F]{2}){1,64}$/
const path = (id: string) => {
  if (!validUuid(id)) throw new Error('Ungültige Equipment-ID.')
  return `/api/v1/equipment/${id}`
}

function owner(): Owner {
  const scope = captureAuthSession()
  if (!scope.tenantId || !scope.userId || !useAuthStore.getState().token) throw new Error('Bitte anmelden, um die RFID-Zuordnung zu prüfen.')
  return { ...scope, tenantId: scope.tenantId, userId: scope.userId }
}

export function canManageRfid(token: string | null): boolean {
  try {
    const claims: unknown = JSON.parse(atob((token || '').split('.')[1].replace(/-/g, '+').replace(/_/g, '/')))
    return !!claims && typeof claims === 'object' && 'role' in claims && (claims.role === 'admin' || claims.role === 'manager')
  } catch { return false }
}

const queue = (id: string, scope: Owner, operationId?: string) =>
  new RentalOperationQueue(localStorage, `equipment-rfid-write:${scope.tenantId}:${scope.userId}:${id}`, () => operationId || crypto.randomUUID())

export function normalizeRfidTag(tag: string): string {
  const normalized = tag.trim().toUpperCase()
  if (!epc.test(normalized)) throw new Error('RFID-Tag muss aus 2 bis 128 geraden Hex-Zeichen bestehen.')
  return normalized
}

function validateCommand(value: unknown, before: EquipmentRfidSnapshot, operationId: string): EquipmentRfidCommand {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('Gespeicherter RFID-Befehl ist ungültig.')
  const command = value as Record<string, unknown>
  if (!validUuid(operationId) || command.operation_id !== operationId ||
      (command.action !== 'bind' && command.action !== 'unbind') ||
      command.expected_revision !== before.rfid_revision ||
      typeof command.reason !== 'string' || !command.reason.trim() || command.reason !== command.reason.trim() ||
      new TextEncoder().encode(command.reason).length > 2000) throw new Error('Gespeicherter RFID-Befehl ist ungültig.')
  const keys = Object.keys(command).sort().join(',')
  if (command.action === 'bind') {
    if (keys !== 'action,expected_revision,operation_id,reason,rfid_tag' ||
        typeof command.rfid_tag !== 'string' || !epc.test(command.rfid_tag) ||
        command.rfid_tag === before.rfid_tag) throw new Error('Gespeicherte RFID-Bindung ist ungültig.')
    return { operation_id: operationId, action: 'bind', expected_revision: before.rfid_revision, reason: command.reason, rfid_tag: command.rfid_tag }
  }
  if (keys !== 'action,expected_revision,operation_id,reason' || before.rfid_tag === null) throw new Error('Gespeicherte RFID-Lösung ist ungültig.')
  return { operation_id: operationId, action: 'unbind', expected_revision: before.rfid_revision, reason: command.reason }
}

async function snapshot(id: string, scope = owner()): Promise<EquipmentRfidSnapshot> {
  const result = await api.get<unknown>(`${path(id)}/rfid`, { authSession: scope })
  assertAuthSession(scope)
  return parseRfidSnapshot(unwrapRfid(result.data), id)
}

async function send(id: string, operation: PendingRentalWrite, scope: Owner): Promise<void> {
  assertAuthSession(scope)
  if (!canManageRfid(useAuthStore.getState().token)) throw new Error('RFID-Änderungen sind nur für Administratoren und Manager möglich.')
  if (operation.method !== 'POST' || operation.url !== `${path(id)}/rfid-commands` ||
      !operation.body || typeof operation.body !== 'object' || Array.isArray(operation.body) ||
      Object.keys(operation.body).sort().join(',') !== 'before,command') throw new Error('Gespeicherte RFID-Änderung gehört nicht zu diesem Gerät.')
  const before = parseRfidSnapshot(operation.body.before, id)
  const command = validateCommand(operation.body.command, before, operation.operationId)
  const saved = queue(id, scope)
  saved.markUncertain(operation.operationId)
  try {
    const response = await api.post<unknown>(operation.url, command, {
      headers: { 'Idempotency-Key': operation.operationId }, authSession: scope,
    })
    assertAuthSession(scope)
    const receipt = parseRfidReceipt(unwrapRfid(response.data), id)
    if (receipt.operation_id !== operation.operationId || receipt.action !== command.action ||
        receipt.reason !== command.reason || receipt.actor_id !== scope.userId ||
        receipt.before.rfid_revision !== before.rfid_revision || receipt.before.rfid_tag !== before.rfid_tag ||
        receipt.after.rfid_revision !== before.rfid_revision + 1 ||
        receipt.after.rfid_tag !== (command.action === 'bind' ? command.rfid_tag : null)) {
      throw new Error('RFID-Bestätigung passt nicht zur Änderung. Gespeicherten Befehl erneut senden.')
    }
    assertAuthSession(scope)
    saved.settle(operation.operationId)
  } catch (error) {
    if (!operation.uncertain && axios.isAxiosError(error) && isDefinitiveRejection(error.response?.status)) saved.settle(operation.operationId)
    throw error
  }
}

async function prepare(before: EquipmentRfidSnapshot, action: 'bind' | 'unbind', reason: string, tag?: string): Promise<void> {
  const scope = owner()
  if (!canManageRfid(useAuthStore.getState().token)) throw new Error('Keine Berechtigung für RFID-Änderungen.')
  const current = parseRfidSnapshot(before, before.equipment_id)
  const trimmedReason = reason.trim()
  if (!trimmedReason || new TextEncoder().encode(trimmedReason).length > 2000) throw new Error('Bitte einen Grund mit höchstens 2000 UTF-8-Bytes angeben.')
  if (action === 'unbind' && current.rfid_tag === null) throw new Error('Dieses Gerät hat keinen RFID-Tag.')
  const normalized = action === 'bind' ? normalizeRfidTag(tag || '') : undefined
  if (normalized && current.rfid_tag === normalized) throw new Error('Dieser RFID-Tag ist bereits zugeordnet.')
  const operationId = crypto.randomUUID()
  const saved = queue(current.equipment_id, scope, operationId)
  const command: EquipmentRfidCommand = {
    operation_id: operationId, action, expected_revision: current.rfid_revision, reason: trimmedReason,
    ...(action === 'bind' ? { rfid_tag: normalized } : {}),
  }
  const pending = saved.prepare('POST', `${path(current.equipment_id)}/rfid-commands`, { command, before: current })
  await send(current.equipment_id, pending, scope)
}

export const equipmentRfid = {
  snapshot,
  pending: (id: string) => queue(id, owner()).pending(),
  async retry(id: string) {
    const scope = owner()
    const pending = queue(id, scope).pending()
    if (pending) await send(id, pending, scope)
  },
  bind: (before: EquipmentRfidSnapshot, tag: string, reason: string) => prepare(before, 'bind', reason, tag),
  unbind: (before: EquipmentRfidSnapshot, reason: string) => prepare(before, 'unbind', reason),
}
