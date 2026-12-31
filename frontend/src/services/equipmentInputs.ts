import { decimalToInteger, integer, object, uuid } from './equipmentWire'

const prices = ['rental_price_day', 'rental_price_week', 'replacement_value', 'purchase_price']
const texts = ['name', 'description', 'sku', 'barcode', 'serial_number', 'manufacturer', 'model', 'image_url', 'notes', 'shop_description']
const equipmentKeys = [...prices, ...texts, 'category_id', 'equipment_type_id', 'purchase_date', 'custom_fields', 'weight', 'dimensions', 'kind', 'unit', 'minimum_stock', 'shop_visible']
const specKeys = ['manufacturer', 'model', 'sku_prefix', 'tags', 'weight', 'dimensions', 'custom_fields']
const typeKeys = ['name', 'description', 'category_id', 'rental_price_day', 'rental_price_week', 'replacement_value', ...specKeys]
function record(value: unknown): Record<string, unknown> {
  if (!object(value)) throw new Error('Stammdaten fehlen.')
  return value
}
function keys(value: Record<string, unknown>, allowed: string[]) {
  for (const key of Object.keys(value)) if (value[key] !== undefined && !allowed.includes(key)) throw new Error(`Nicht unterstütztes Stammdatenfeld: ${key}.`)
}
function text(value: unknown, field: string, nullable = true): string | null {
  if (value === null && nullable) return null
  if (typeof value !== 'string') throw new Error(`${field}: Text erforderlich.`)
  if (field === 'name' && !value.trim()) throw new Error('Name ist erforderlich.')
  return value.trim()
}
function measures(input: Record<string, unknown>, result: Record<string, unknown>) {
  if (input.weight !== undefined) result.weight_grams = input.weight === null ? null : decimalToInteger(input.weight, 3, 'Gewicht')
  if (input.dimensions === null) Object.assign(result, { width_mm: null, height_mm: null, depth_mm: null })
  else if (input.dimensions !== undefined) {
    const dimensions = record(input.dimensions)
    keys(dimensions, ['length', 'width', 'height', 'unit'])
    if (dimensions.unit !== undefined && dimensions.unit !== 'cm') throw new Error('Maße müssen in cm eingegeben werden.')
    for (const [view, wire] of [['length', 'depth_mm'], ['width', 'width_mm'], ['height', 'height_mm']]) {
      if (dimensions[view] !== undefined) result[wire] = dimensions[view] === null ? null : decimalToInteger(dimensions[view], 1, view)
    }
  }
}
function customFields(value: unknown): unknown {
  if (value !== null && !object(value)) throw new Error('Zusatzfelder müssen ein Objekt sein.')
  // Round-trip now to reject non-serializable inputs before creating an operation.
  return value === null ? null : JSON.parse(JSON.stringify(value))
}
export function equipmentInput(value: unknown, create: boolean): Record<string, unknown> {
  const input = record(value), result: Record<string, unknown> = {}
  keys(input, [...equipmentKeys, ...(create ? ['quantity_total'] : [])])
  if (create) {
    result.name = text(input.name, 'name', false)
    // Verbrauchsmaterial darf vor der ersten Lieferung angelegt werden.
    result.quantity_total = integer(input.quantity_total, 'Gesamtmenge', input.kind === 'consumable' ? 0 : 1)
  }
  if (input.kind !== undefined) {
    if (input.kind !== 'device' && input.kind !== 'consumable') throw new Error('Art: Bitte Gerät oder Verbrauchsmaterial wählen.')
    result.kind = input.kind
  }
  if (input.unit !== undefined) {
    const unit = typeof input.unit === 'string' ? input.unit.trim() : ''
    if (!unit || [...unit].length > 20) throw new Error('Einheit: Bitte 1 bis 20 Zeichen eingeben, z. B. Stück oder Meter.')
    result.unit = unit
  }
  if (input.minimum_stock !== undefined) result.minimum_stock = integer(input.minimum_stock, 'Mindestbestand')
  if (input.shop_visible !== undefined) {
    if (typeof input.shop_visible !== 'boolean') throw new Error('Webshop: Bitte ja oder nein wählen.')
    result.shop_visible = input.shop_visible
  }
  for (const field of texts) if (input[field] !== undefined) result[field] = text(input[field], field, field !== 'name' && field !== 'barcode')
  for (const field of prices) {
    if (input[field] !== undefined || create) result[field] = decimalToInteger(input[field] === undefined ? 0 : input[field], 2, field)
  }
  for (const field of ['category_id', 'equipment_type_id']) if (input[field] !== undefined) {
    if (input[field] !== null && !uuid(input[field])) throw new Error(`${field}: Ungültige ID.`)
    result[field] = input[field]
  }
  if (input.purchase_date !== undefined) {
    if (input.purchase_date !== null && (typeof input.purchase_date !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(input.purchase_date) || !Number.isFinite(Date.parse(input.purchase_date)) || new Date(input.purchase_date).toISOString().slice(0, 10) !== input.purchase_date)) throw new Error('Ungültiges Kaufdatum.')
    result.purchase_date = input.purchase_date
  }
  // Beim Anlegen gibt es nichts zu leeren; null ist nur für Änderungen vorgesehen.
  if (input.custom_fields !== undefined && !(create && input.custom_fields === null)) result.custom_fields = customFields(input.custom_fields)
  measures(input, result)
  if (!Object.keys(result).length) throw new Error('Keine Metadatenänderung angegeben.')
  return result
}
export function typeInput(value: unknown, create: boolean): Record<string, unknown> {
  const input = record(value), result: Record<string, unknown> = {}, specs: Record<string, unknown> = {}
  keys(input, typeKeys)
  if (create) result.name = text(input.name, 'name', false)
  for (const field of ['name', 'description']) if (input[field] !== undefined) result[field] = text(input[field], field, field !== 'name')
  if (input.category_id !== undefined) {
    if (input.category_id !== null && !uuid(input.category_id)) throw new Error('Ungültige Kategorie.')
    result.category_id = input.category_id
  }
  for (const field of prices.slice(0, 3)) if (input[field] !== undefined || create) result[`default_${field}`] = decimalToInteger(input[field] === undefined ? 0 : input[field], 2, field)
  for (const field of ['manufacturer', 'model', 'sku_prefix']) if (input[field] !== undefined) specs[field] = text(input[field], field)
  if (input.tags !== undefined) {
    if (input.tags !== null && (!Array.isArray(input.tags) || !input.tags.every(tag => typeof tag === 'string'))) throw new Error('Tags müssen eine Textliste sein.')
    specs.tags = input.tags
  }
  if (input.custom_fields !== undefined && !(create && input.custom_fields === null)) specs.custom_fields = customFields(input.custom_fields)
  measures(input, specs)
  if (Object.keys(specs).length) {
    if (create) result.specifications = specs
    else Object.assign(result, specs)
  }
  if (!Object.keys(result).length) throw new Error('Keine Typänderung angegeben.')
  return result
}
export function itemBatch(value: unknown): Record<string, unknown> {
  const input = record(value); keys(input, ['count', 'name_prefix', 'start_number'])
  const count = integer(input.count, 'Anzahl', 1)
  if (count > 500) throw new Error('Höchstens 500 Geräte pro Vorgang.')
  return { count, ...(input.name_prefix !== undefined ? { name_prefix: text(input.name_prefix, 'name_prefix', false) } : {}),
    ...(input.start_number !== undefined ? { start_number: integer(input.start_number, 'Startnummer', 1) } : {}) }
}
