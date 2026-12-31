import { equipmentApi } from '../../services/api'
import { kindLabels } from '../../services/stockList'
import type { Equipment } from '../../types/equipment'
import { downloadCSV, formatDateForExport, generateCSV } from '../../utils/csvExport'

export interface EquipmentListFilter { search?: string; category_id?: string; status?: string; type_id?: string; held?: boolean }

const headers = [
  'name', 'quantity_total', 'sku', 'barcode', 'category_id', 'equipment_type_id',
  'serial_number', 'description', 'manufacturer', 'model', 'rental_price_day_eur',
  'rental_price_week_eur', 'replacement_value_eur', 'purchase_price_eur', 'weight_kg',
  'length_cm', 'width_cm', 'height_cm', 'purchase_date', 'notes', 'custom_fields', 'kind', 'unit', 'minimum_stock',
].map(key => ({ key, label: key }))

async function loadAll(filter: EquipmentListFilter): Promise<Equipment[]> {
  const all: Equipment[] = []
  for (;;) {
    const result = await equipmentApi.list({ ...filter, limit: 100, offset: all.length })
    if (!Number.isSafeInteger(result.total) || result.total < all.length || result.offset !== all.length ||
        result.data.length > 100 || result.data.length === 0 && all.length < result.total) throw new Error('Exportliste ist unvollständig.')
    all.push(...result.data)
    if (all.length >= result.total) return all
  }
}

/** Exportiert alle Treffer des Filters, nicht nur die angezeigte Seite. */
export async function exportEquipment(filter: EquipmentListFilter): Promise<number> {
  const rows = (await loadAll(filter)).map(eq => ({
    name: eq.name, quantity_total: eq.quantity_total ?? 1, sku: eq.sku || '', barcode: eq.barcode || '',
    category_id: eq.category_id || '', equipment_type_id: eq.equipment_type_id || '', serial_number: eq.serial_number || '',
    description: eq.description || '', manufacturer: eq.manufacturer || '', model: eq.model || '',
    rental_price_day_eur: eq.rental_price_day ?? 0, rental_price_week_eur: eq.rental_price_week ?? 0,
    replacement_value_eur: eq.replacement_value ?? 0, purchase_price_eur: eq.purchase_price ?? 0,
    weight_kg: eq.weight ?? '', length_cm: eq.dimensions?.length ?? '', width_cm: eq.dimensions?.width ?? '',
    height_cm: eq.dimensions?.height ?? '', purchase_date: eq.purchase_date?.slice(0, 10) || '',
    notes: eq.notes || '', custom_fields: eq.custom_fields && Object.keys(eq.custom_fields).length ? JSON.stringify(eq.custom_fields) : '',
    kind: kindLabels[eq.kind ?? 'device'], unit: eq.unit || 'Stück', minimum_stock: eq.minimum_stock ?? 0,
  }))
  downloadCSV(generateCSV(headers, rows), `equipment_export_${formatDateForExport()}.csv`)
  return rows.length
}
