import type { Equipment, EquipmentType } from '../types/equipment'
import { object, parseEquipment, parseEquipmentType, rawTimestamp, unwrapEquipment, uuid } from './equipmentWire'

export type MasterdataKind = 'equipment_create' | 'equipment_update' | 'type_create' | 'type_update' | 'type_items'
interface ReceiptBase { operation_id: string; action: string; actor_id: string; accepted_at: string }
export interface EquipmentCreateReceipt extends ReceiptBase { kind: 'equipment_create'; equipment: Equipment }
export interface EquipmentUpdateReceipt extends ReceiptBase { kind: 'equipment_update'; before: Equipment; after: Equipment }
export interface TypeCreateReceipt extends ReceiptBase { kind: 'type_create'; equipment_type: EquipmentType; items: Equipment[] }
export interface TypeUpdateReceipt extends ReceiptBase { kind: 'type_update'; before: EquipmentType; after: EquipmentType }
export interface TypeItemsReceipt extends ReceiptBase { kind: 'type_items'; equipment_type_id: string; updated_at: string; items: Equipment[] }
export type MasterdataReceipt = EquipmentCreateReceipt | EquipmentUpdateReceipt | TypeCreateReceipt | TypeUpdateReceipt | TypeItemsReceipt
export const masterdataActions: Record<MasterdataKind, string> = { equipment_create: 'create_equipment', equipment_update: 'update_equipment_metadata', type_create: 'create_type', type_update: 'update_type_metadata', type_items: 'add_type_items' }
const optionalTexts = new Set(['description', 'sku', 'serial_number', 'manufacturer', 'model', 'notes', 'image_url', 'sku_prefix', 'shop_description'])
const nullableFields = new Set([...optionalTexts, 'category_id', 'equipment_type_id', 'purchase_date', 'weight_grams', 'width_mm', 'height_mm', 'depth_mm', 'tags', 'custom_fields'])
const specFields = new Set(['manufacturer', 'model', 'sku_prefix', 'tags', 'weight_grams', 'width_mm', 'height_mm', 'depth_mm', 'custom_fields'])
function equal(left: unknown, right: unknown): boolean {
  if (left === right) return true
  if (Array.isArray(left) && Array.isArray(right)) return left.length === right.length && left.every((v, i) => equal(v, right[i]))
  if (object(left) && object(right)) return Object.keys(left).length === Object.keys(right).length && Object.keys(left).every(key => equal(left[key], right[key]))
  return false
}
function requestedFields(row: Record<string, unknown>, requested: unknown, type = false) {
  if (!object(requested)) throw new Error('Gespeicherter Stammdatenbefehl ist ungültig.')
  for (const [key, value] of Object.entries(requested)) {
    const container = type && specFields.has(key) ? (object(row.specifications) ? row.specifications : {}) : row
    const actual = container[key]
    if (key === 'barcode' && value === '') {
      if (typeof actual !== 'string' || !actual.trim()) throw new Error('Bestätigter Barcode fehlt.')
    } else if (key === 'specifications') {
      if (!object(value)) throw new Error('Typdaten fehlen.')
      requestedFields(row, value, true)
    } else if (nullableFields.has(key) && (value === null || value === '' && optionalTexts.has(key)) && (actual == null || actual === '')) {
      continue
    } else if (key === 'purchase_date' && typeof value === 'string' && typeof actual === 'string' && actual.slice(0, 10) === value) {
      continue
    } else if (!equal(actual, value)) throw new Error(`Bestätigung passt nicht zum Feld ${key}. Gespeicherten Vorgang erneut prüfen.`)
  }
}
export function parseMasterdataReceipt(value: unknown, kind: MasterdataKind, operationId: string,
  command: Record<string, unknown>, tenantId: string, actorId: string, resourceId?: string): MasterdataReceipt {
  const data = unwrapEquipment(value)
  if (!object(data) || data.operation_id !== operationId || data.actor_id !== actorId || data.action !== masterdataActions[kind]) throw new Error('Stammdatenbestätigung gehört nicht zum Vorgang.')
  const base = { operation_id: operationId, actor_id: actorId, action: masterdataActions[kind], accepted_at: rawTimestamp(data.accepted_at) }
  function row(raw: unknown, id?: string): Record<string, unknown> {
    if (!object(raw) || !uuid(raw.id) || raw.tenant_id !== tenantId || id && raw.id !== id) throw new Error('Bestätigung gehört nicht zum Equipment oder Mandanten.')
    return raw
  }
  const receivedItems = data.items
  function items(typeId: string, count: number): Equipment[] {
    if (!Array.isArray(receivedItems) || receivedItems.length !== count) throw new Error('Unvollständige Geräteerstellung.')
    const result = receivedItems.map(raw => {
      const item = row(raw)
      if (item.status !== 'available' || item.condition !== 'operational' || item.equipment_type_id !== typeId || item.quantity_total !== 1 || item.quantity_available !== 1 || item.quantity_blocked !== 0 || typeof item.barcode !== 'string' || !item.barcode.trim()) throw new Error('Erstellte Instanz passt nicht zum Typ.')
      if (object(command.type)) {
        for (const field of ['rental_price_day', 'rental_price_week', 'replacement_value']) {
          if (item[field] !== command.type[`default_${field}`]) throw new Error('Instanzpreis passt nicht zum Typ.')
        }
        if (object(command.type.specifications)) {
          const specs = command.type.specifications
          for (const field of ['manufacturer', 'model', 'weight_grams', 'width_mm', 'height_mm', 'depth_mm']) {
            if (field in specs) requestedFields(item, { [field]: specs[field] })
          }
          const custom = object(specs.custom_fields) ? { ...specs.custom_fields } : {}
          if (Array.isArray(specs.tags) && specs.tags.length) custom.tags = specs.tags
          requestedFields(item, { custom_fields: custom })
        }
      }
      for (const field of ['rental_price_day', 'rental_price_week', 'replacement_value', 'purchase_price']) {
        if (!Number.isSafeInteger(item[field]) || Number(item[field]) < 0) throw new Error('Ungültiger initialer Instanzpreis.')
      }
      return parseEquipment(item)
    })
    if (new Set(result.map(item => item.id)).size !== count || new Set(result.map(item => item.barcode)).size !== count) throw new Error('Doppelte Instanzen in der Bestätigung.')
    return result
  }
  if (kind === 'equipment_create') {
    const equipment = row(data.equipment)
    requestedFields(equipment, command.equipment)
    if (!object(command.equipment) || equipment.quantity_available !== command.equipment.quantity_total || equipment.quantity_blocked !== 0 || typeof equipment.barcode !== 'string' || !equipment.barcode.trim()) throw new Error('Erstellter Bestand oder Barcode fehlt.')
    return { ...base, kind, equipment: parseEquipment(equipment) }
  }
  if (kind === 'type_create') {
    const type = row(data.equipment_type)
    requestedFields(type, command.type, true)
    const count = object(command.initial_items) ? Number(command.initial_items.count) : 0
    return { ...base, kind, equipment_type: parseEquipmentType(type), items: items(String(type.id), count) }
  }
  if (kind === 'type_items') {
    if (data.equipment_type_id !== resourceId || !object(command.items)) throw new Error('Instanzbestätigung gehört nicht zum Typ.')
    return { ...base, kind, equipment_type_id: String(resourceId), updated_at: rawTimestamp(data.updated_at), items: items(String(resourceId), Number(command.items.count)) }
  }
  const before = row(data.before, resourceId), after = row(data.after, resourceId)
  if (before.updated_at !== command.expected_updated_at) throw new Error('Bestätigung verwendet einen anderen Änderungsstand.')
  requestedFields(after, command.changes, kind === 'type_update')
  if (kind === 'equipment_update') {
    for (const field of ['quantity_total', 'quantity_available', 'quantity_blocked', 'status', 'condition', 'rfid_tag', 'rfid_revision', 'location_id', 'is_active']) {
      if (!equal(before[field], after[field])) throw new Error('Metadatenbestätigung enthält eine unzulässige Bestandsänderung.')
    }
    return { ...base, kind, before: parseEquipment(before), after: parseEquipment(after) }
  }
  return { ...base, kind, before: parseEquipmentType(before), after: parseEquipmentType(after) }
}
