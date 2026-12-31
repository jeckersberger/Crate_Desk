export interface EquipmentRfidSnapshot {
  equipment_id: string
  rfid_revision: number
  rfid_tag: string | null
}

export type EquipmentRfidAction = 'bind' | 'unbind'

export interface EquipmentRfidCommand {
  operation_id: string
  action: EquipmentRfidAction
  expected_revision: number
  reason: string
  rfid_tag?: string
}

export interface EquipmentRfidReceipt {
  operation_id: string
  action: EquipmentRfidAction
  reason: string
  actor_id: string
  accepted_at: string
  before: EquipmentRfidSnapshot
  after: EquipmentRfidSnapshot
}

const record = (value: unknown): value is Record<string, unknown> =>
  !!value && typeof value === 'object' && !Array.isArray(value)

const invalid = (): never => {
  throw new Error('RFID-Daten sind unvollständig. Bitte die Zuordnung erneut laden.')
}

export function unwrapRfid(value: unknown): unknown {
  return record(value) && 'data' in value ? value.data : value
}

export function parseRfidSnapshot(value: unknown, equipmentId: string): EquipmentRfidSnapshot {
  if (!record(value) || value.equipment_id !== equipmentId ||
      typeof value.rfid_revision !== 'number' || !Number.isSafeInteger(value.rfid_revision) || value.rfid_revision < 0 ||
      !Object.prototype.hasOwnProperty.call(value, 'rfid_tag') ||
      value.rfid_tag !== null && (typeof value.rfid_tag !== 'string' || !value.rfid_tag)) return invalid()
  return { equipment_id: equipmentId, rfid_revision: value.rfid_revision, rfid_tag: value.rfid_tag as string | null }
}

export function parseRfidReceipt(value: unknown, equipmentId: string): EquipmentRfidReceipt {
  if (!record(value) || typeof value.operation_id !== 'string' ||
      (value.action !== 'bind' && value.action !== 'unbind') ||
      typeof value.reason !== 'string' || !value.reason.trim() ||
      typeof value.actor_id !== 'string' || !value.actor_id ||
      typeof value.accepted_at !== 'string' || !Number.isFinite(Date.parse(value.accepted_at))) return invalid()
  return {
    operation_id: value.operation_id,
    action: value.action,
    reason: value.reason,
    actor_id: value.actor_id,
    accepted_at: value.accepted_at,
    before: parseRfidSnapshot(value.before, equipmentId),
    after: parseRfidSnapshot(value.after, equipmentId),
  }
}
