import Papa from 'papaparse'
import type { ArticleKind, Category, EquipmentInput } from '../../types/equipment'
import { equipmentInput } from '../../services/equipmentInputs'

export interface ImportRow { line: number; input: EquipmentInput }
export interface ParsedImport { headers: string[]; rows: ImportRow[]; errors: string[]; sample: string[][] }
const aliases: Record<string, string> = {
  name: 'name', bezeichnung: 'name', artikel: 'name',
  quantity_total: 'quantity_total', menge: 'quantity_total', anzahl: 'quantity_total',
  sku: 'sku', artikelnummer: 'sku', barcode: 'barcode', ean: 'barcode',
  category: 'category', kategorie: 'category', category_id: 'category_id',
  equipment_type_id: 'equipment_type_id', typ_id: 'equipment_type_id',
  serial_number: 'serial_number', seriennummer: 'serial_number',
  description: 'description', beschreibung: 'description',
  manufacturer: 'manufacturer', hersteller: 'manufacturer', model: 'model', modell: 'model',
  notes: 'notes', notizen: 'notes', purchase_date: 'purchase_date', kaufdatum: 'purchase_date',
  rental_price_day_eur: 'rental_price_day', rental_price_day: 'rental_price_day', tagespreis: 'rental_price_day',
  rental_price_week_eur: 'rental_price_week', rental_price_week: 'rental_price_week', wochenpreis: 'rental_price_week',
  replacement_value_eur: 'replacement_value', replacement_value: 'replacement_value', ersatzwert: 'replacement_value',
  purchase_price_eur: 'purchase_price', purchase_price: 'purchase_price', einkaufspreis: 'purchase_price',
  weight_kg: 'weight', weight: 'weight', gewicht: 'weight',
  length_cm: 'length', depth_cm: 'length', width_cm: 'width', height_cm: 'height',
  custom_fields: 'custom_fields', zusatzfelder: 'custom_fields',
  kind: 'kind', art: 'kind', artikelart: 'kind', unit: 'unit', einheit: 'unit',
  minimum_stock: 'minimum_stock', mindestbestand: 'minimum_stock',
}
const kinds: Record<string, ArticleKind> = {
  device: 'device', gerät: 'device', geraet: 'device', consumable: 'consumable', verbrauch: 'consumable', verbrauchsmaterial: 'consumable',
}
const money = ['rental_price_day', 'rental_price_week', 'replacement_value', 'purchase_price'] as const
const plain = ['sku', 'barcode', 'serial_number', 'description', 'manufacturer', 'model', 'notes', 'purchase_date'] as const
const unsupported: Record<string, string> = {
  status: 'Status wird über Bestandsvorgänge gesetzt', condition: 'Zustand wird in der Geräteansicht verwaltet',
  zustand: 'Zustand wird in der Geräteansicht verwaltet', location: 'Lagerort braucht eine eigene Lagerbewegung',
  location_id: 'Lagerort braucht eine eigene Lagerbewegung', lagerort: 'Lagerort braucht eine eigene Lagerbewegung',
  image: 'Bilder brauchen einen eigenen Upload', image_url: 'Bilder brauchen einen eigenen Upload',
  tags: 'Tags-Spalten sind in diesem CSV-Format nicht unterstützt; Zusatzdaten können über custom_fields importiert werden', rfid_tag: 'RFID wird nach der Anlage zugeordnet',
}
function normalized(value: string) { return value.trim().toLocaleLowerCase('de-DE').replace(/^\uFEFF/, '') }
function categoryId(value: string, categories: Category[]): string {
  const matches = categories.filter(item => normalized(item.name) === normalized(value))
  if (matches.length !== 1) throw new Error(matches.length ? `Kategorie „${value}“ ist mehrdeutig.` : `Kategorie „${value}“ ist unbekannt.`)
  return matches[0].id
}
function kindOf(value: string): ArticleKind {
  const kind = kinds[normalized(value)]
  if (!kind) throw new Error(`Art „${value}“ ist unbekannt. Erlaubt sind „Gerät“ und „Verbrauchsmaterial“.`)
  return kind
}
function asDecimal(value: string) { return value.trim().replace(',', '.') }

export function parseEquipmentImport(text: string, categories: Category[]): ParsedImport {
  const parsed = Papa.parse<string[]>(text, { skipEmptyLines: 'greedy' })
  const records = parsed.data
  const errors = parsed.errors.map(error => `CSV-Zeile ${(error.row ?? 0) + 1}: ${error.message}`)
  if (records.length < 2) return { headers: records[0] || [], rows: [], sample: [], errors: [...errors, 'Eine Kopfzeile und mindestens eine Datenzeile sind erforderlich.'] }
  const headers = records[0].map(value => value.trim().replace(/^\uFEFF/, ''))
  const mapped = headers.map(value => aliases[normalized(value)] || '')
  const seen = new Set<string>()
  mapped.forEach((field, index) => {
    if (!field) errors.push(`Spalte „${headers[index]}“ wird nicht unterstützt${unsupported[normalized(headers[index])] ? `: ${unsupported[normalized(headers[index])]}` : '.'}`)
    else if (seen.has(field)) errors.push(`Spalte „${headers[index]}“ ordnet ein Feld doppelt zu.`)
    else seen.add(field)
  })
  if (!seen.has('name')) errors.push('Spalte „name“ ist erforderlich.')
  const duplicateBarcodes = new Set<string>()
  const rows: ImportRow[] = []
  for (let rowIndex = 1; rowIndex < records.length; rowIndex++) {
    const values = records[rowIndex]
    const line = rowIndex + 1
    if (values.length !== headers.length) { errors.push(`Zeile ${line}: ${values.length} statt ${headers.length} Spalten.`); continue }
    const fields: Record<string, string> = {}
    mapped.forEach((field, index) => { if (field) fields[field] = values[index]?.trim() || '' })
    if (!fields.name) { errors.push(`Zeile ${line}: Name fehlt.`); continue }
    try {
      if (fields.category_id && fields.category) throw new Error('Kategorie und category_id sind gleichzeitig gesetzt. Bitte nur eine Spalte befüllen.')
      const kind = fields.kind ? kindOf(fields.kind) : undefined
      const quantity = fields.quantity_total ? Number(fields.quantity_total) : kind === 'consumable' ? 0 : 1
      const input: EquipmentInput = {
        name: fields.name, quantity_total: quantity,
        category_id: fields.category_id || (fields.category ? categoryId(fields.category, categories) : null),
        equipment_type_id: fields.equipment_type_id || null,
      }
      if (kind) input.kind = kind
      if (fields.unit) input.unit = fields.unit
      if (fields.minimum_stock) input.minimum_stock = Number(fields.minimum_stock)
      for (const key of plain) if (fields[key]) Object.assign(input, { [key]: fields[key] })
      if (input.purchase_date && /^\d{4}-\d{2}-\d{2}T/.test(input.purchase_date)) input.purchase_date = input.purchase_date.slice(0, 10)
      for (const key of money) Object.assign(input, { [key]: fields[key] ? asDecimal(fields[key]) : '0' })
      if (fields.weight) input.weight = asDecimal(fields.weight)
      if (fields.length || fields.width || fields.height) input.dimensions = {
        ...(fields.length ? { length: asDecimal(fields.length) } : {}),
        ...(fields.width ? { width: asDecimal(fields.width) } : {}),
        ...(fields.height ? { height: asDecimal(fields.height) } : {}), unit: 'cm',
      }
      if (fields.custom_fields) {
        const custom: unknown = JSON.parse(fields.custom_fields)
        if (!custom || typeof custom !== 'object' || Array.isArray(custom)) throw new Error('Zusatzfelder müssen ein JSON-Objekt sein.')
        input.custom_fields = custom as Record<string, unknown>
      }
      equipmentInput(input, true)
      if (input.barcode) {
        if (duplicateBarcodes.has(input.barcode)) throw new Error(`Barcode „${input.barcode}“ kommt mehrfach vor.`)
        duplicateBarcodes.add(input.barcode)
      }
      rows.push({ line, input })
    } catch (failure) { errors.push(`Zeile ${line}: ${failure instanceof Error ? failure.message : 'Ungültiger Wert.'}`) }
  }
  return { headers, rows, errors, sample: records.slice(1, 6) }
}

export const IMPORT_HEADERS = 'name,quantity_total,sku,barcode,category,serial_number,description,manufacturer,model,rental_price_day_eur,rental_price_week_eur,replacement_value_eur,purchase_price_eur,weight_kg,length_cm,width_cm,height_cm,purchase_date,notes,custom_fields,kind,unit,minimum_stock'
