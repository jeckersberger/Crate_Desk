import { parseHolds } from '../types/equipmentHold'
import type { ArticleKind, Equipment, EquipmentLoan, EquipmentType, EquipmentListResponse } from '../types/equipment'

export const object = (value: unknown): value is Record<string, unknown> => !!value && typeof value === 'object' && !Array.isArray(value)
export function unwrapEquipment(value: unknown): unknown { return object(value) && 'data' in value ? value.data : value }
export function uuid(value: unknown): value is string {
  return typeof value === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value) && value !== '00000000-0000-0000-0000-000000000000'
}
export function rawTimestamp(value: unknown): string {
  if (typeof value !== 'string' || !/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d{1,9})?(?:Z|[+-]\d{2}:\d{2})$/.test(value) || !Number.isFinite(Date.parse(value))) throw new Error('Ungültiger Änderungsstand.')
  return value
}
export function integer(value: unknown, name: string, minimum = 0): number {
  if (!Number.isSafeInteger(value) || Number(value) < minimum || Number(value) > 2147483647) throw new Error(`Ungültiger Wert: ${name}.`)
  return Number(value)
}
/** Parse a base-10 display value without multiplying a binary floating point value. */
export function decimalToInteger(value: unknown, places: number, field: string): number {
  if (typeof value !== 'number' && typeof value !== 'string') throw new Error(`Ungültiger Wert: ${field}.`)
  const match = /^(\d+)(?:\.(\d+))?$/.exec(String(value).trim())
  if (!match) throw new Error(`${field}: Bitte eine nichtnegative Dezimalzahl eingeben.`)
  const fraction = (match[2] || '').replace(/0+$/, '')
  if (fraction.length > places) throw new Error(`${field}: Zu viele Nachkommastellen.`)
  const units = BigInt(match[1]) * 10n ** BigInt(places) + BigInt(fraction.padEnd(places, '0') || '0')
  if (units > 2147483647n) throw new Error(`${field}: Wert ist zu groß.`)
  return Number(units)
}
const optionalText = (value: unknown): string | undefined => typeof value === 'string' ? value : undefined
const amount = (row: Record<string, unknown>, key: string) => row[key] == null ? undefined : integer(row[key], key) / 100
function measurements(row: Record<string, unknown>) {
  const scale = (key: string, factor: number) => row[key] == null ? undefined : integer(row[key], key) / factor
  return { weight: scale('weight_grams', 1000), dimensions: {
    length: scale('depth_mm', 10), width: scale('width_mm', 10), height: scale('height_mm', 10), unit: 'cm',
  } }
}
const kindOf = (value: unknown): ArticleKind | undefined => value === 'device' || value === 'consumable' ? value : undefined
function identity(value: unknown): Record<string, unknown> {
  if (!object(value) || !uuid(value.id) || !uuid(value.tenant_id) || typeof value.name !== 'string') throw new Error('Ungültige Equipmentantwort.')
  rawTimestamp(value.updated_at)
  return value
}
function parseLoan(row: Record<string, unknown>): EquipmentLoan {
  const text = (key: string) => typeof row[key] === 'string' ? row[key] : ''
  return { id: text('id'), partner: text('partner'), from: rawTimestamp(row.from), until: rawTimestamp(row.until), barcode: text('barcode'), rfid_tag: text('rfid_tag'), serial_number: text('serial_number') }
}
export function parseEquipment(value: unknown): Equipment {
  const row = identity(unwrapEquipment(value))
  const customFields = object(row.custom_fields) ? row.custom_fields : {}
  const tags = Array.isArray(row.tags) ? row.tags : customFields.tags
  if (typeof row.status !== 'string' || typeof row.condition !== 'string') throw new Error('Equipmentzustand fehlt.')
  const holds = parseHolds(row.holds)
  if (!holds) throw new Error('Verleihsperren sind unvollständig. Bitte erneut laden.')
  return {
    id: String(row.id), tenant_id: String(row.tenant_id), name: String(row.name), sku: optionalText(row.sku) || '',
    category_id: optionalText(row.category_id) || '', equipment_type_id: optionalText(row.equipment_type_id),
    description: optionalText(row.description), barcode: optionalText(row.barcode), serial_number: optionalText(row.serial_number),
    rfid_tag: optionalText(row.rfid_tag), location_id: optionalText(row.location_id), status: row.status as Equipment['status'], condition: row.condition as Equipment['condition'],
    purchase_date: optionalText(row.purchase_date), purchase_price: amount(row, 'purchase_price'),
    rental_price_day: amount(row, 'rental_price_day'), rental_price_week: amount(row, 'rental_price_week'), replacement_value: amount(row, 'replacement_value'),
    quantity_total: row.quantity_total == null ? undefined : integer(row.quantity_total, 'quantity_total'),
    quantity_available: row.quantity_available == null ? undefined : integer(row.quantity_available, 'quantity_available'),
    quantity_blocked: row.quantity_blocked == null ? undefined : integer(row.quantity_blocked, 'quantity_blocked'),
    quantity_held: row.quantity_held == null ? 0 : integer(row.quantity_held, 'quantity_held'), holds,
    kind: kindOf(row.kind), unit: optionalText(row.unit), minimum_stock: row.minimum_stock == null ? undefined : integer(row.minimum_stock, 'minimum_stock'),
    shop_visible: row.shop_visible === true, shop_description: optionalText(row.shop_description),
    ...measurements(row), manufacturer: optionalText(row.manufacturer), model: optionalText(row.model), notes: optionalText(row.notes),
    image_url: optionalText(row.image_url), custom_fields: customFields,
    tags: Array.isArray(tags) ? tags.filter((item): item is string => typeof item === 'string') : [],
    is_active: typeof row.is_active === 'boolean' ? row.is_active : undefined,
    created_at: optionalText(row.created_at) || '', updated_at: rawTimestamp(row.updated_at),
    ...(object(row.loan) ? { loan: parseLoan(row.loan) } : {}),
  }
}
export function parseEquipmentType(value: unknown): EquipmentType {
  const row = identity(unwrapEquipment(value)), specs = object(row.specifications) ? row.specifications : {}
  return {
    id: String(row.id), tenant_id: String(row.tenant_id), name: String(row.name), description: optionalText(row.description),
    category_id: optionalText(row.category_id), rental_price_day: amount(row, 'default_rental_price_day') ?? 0,
    rental_price_week: amount(row, 'default_rental_price_week') ?? 0, replacement_value: amount(row, 'default_replacement_value') ?? 0,
    specifications: specs, manufacturer: optionalText(specs.manufacturer), model: optionalText(specs.model), sku_prefix: optionalText(specs.sku_prefix),
    tags: Array.isArray(specs.tags) ? specs.tags.filter((item): item is string => typeof item === 'string') : [],
    custom_fields: object(specs.custom_fields) ? specs.custom_fields : {}, ...measurements(specs),
    image_url: optionalText(row.image_url),
    status_summary: object(row.status_summary) ? Object.fromEntries(Object.entries(row.status_summary).map(([key, count]) => [key, integer(count, key)])) : undefined,
    item_count: row.item_count == null ? undefined : integer(row.item_count, 'item_count'),
    created_at: optionalText(row.created_at) || '', updated_at: rawTimestamp(row.updated_at),
  }
}
export function parseEquipmentPage(value: unknown): EquipmentListResponse {
  if (!object(value) || !Array.isArray(value.data)) throw new Error('Equipmentliste ist unvollständig.')
  return { data: value.data.map(parseEquipment), total: integer(value.total, 'total'), limit: integer(value.limit, 'limit', 1), offset: integer(value.offset, 'offset') }
}

export interface EquipmentBundleItem {
  id: string
  bundle_id: string
  equipment_type_id: string
  equipment_type_name?: string
  quantity: number
  is_optional: boolean
  notes?: string
  sort_order: number
}

export interface EquipmentBundle {
  id: string
  tenant_id: string
  name: string
  description?: string
  category_id?: string
  is_active: boolean
  items?: EquipmentBundleItem[]
  created_at: string
  updated_at: string
}

function parseBundleItem(value: unknown): EquipmentBundleItem {
  if (!object(value) || !uuid(value.id) || !uuid(value.bundle_id) || !uuid(value.equipment_type_id)) throw new Error('Ungültiger Bundle-Artikel.')
  return {
    id: value.id, bundle_id: value.bundle_id, equipment_type_id: value.equipment_type_id,
    equipment_type_name: optionalText(value.equipment_type_name), quantity: integer(value.quantity, 'quantity', 1),
    is_optional: typeof value.is_optional === 'boolean' ? value.is_optional : false,
    notes: optionalText(value.notes), sort_order: integer(value.sort_order ?? 0, 'sort_order'),
  }
}

export function parseEquipmentBundle(value: unknown): EquipmentBundle {
  const row = object(value) && 'data' in value ? value.data : value
  if (!object(row) || !uuid(row.id) || !uuid(row.tenant_id) || typeof row.name !== 'string' || !row.name.trim()) throw new Error('Ungültige Bundle-Antwort.')
  if (row.items != null && !Array.isArray(row.items)) throw new Error('Ungültige Bundle-Artikel.')
  return {
    id: row.id, tenant_id: row.tenant_id, name: row.name, description: optionalText(row.description),
    category_id: optionalText(row.category_id), is_active: typeof row.is_active === 'boolean' ? row.is_active : true,
    items: Array.isArray(row.items) ? row.items.map(parseBundleItem) : undefined,
    created_at: rawTimestamp(row.created_at), updated_at: rawTimestamp(row.updated_at),
  }
}

export function parseEquipmentBundleList(value: unknown): EquipmentBundle[] {
  const rows = Array.isArray(value) ? value : object(value) && Array.isArray(value.data) ? value.data : null
  if (!rows) throw new Error('Bundle-Liste ist unvollständig.')
  return rows.map(parseEquipmentBundle)
}
