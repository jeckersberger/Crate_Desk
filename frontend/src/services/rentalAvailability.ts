import { equipmentApi, equipmentBundleApi } from './api'
import { equipmentAvailability } from './equipmentAvailability'
import type { RentalRequest } from './rentalPrices'

const pageSize = 100

/** Alle Geräte eines Typs; die Liste liefert höchstens 100 je Seite. */
async function idsOfType(typeId: string): Promise<string[]> {
  const ids = new Set<string>()
  for (let offset = 0; ; offset += pageSize) {
    const page = await equipmentApi.list({ type_id: typeId, limit: pageSize, offset })
    page.data.forEach(item => ids.add(item.id))
    if (page.data.length === 0 || offset + pageSize >= page.total) return [...ids]
  }
}

/** Freie Sets: Der knappste Pflichtartikel bestimmt die Anzahl. */
async function freeBundles(id: string, from: string, to: string): Promise<number> {
  const needed = new Map<string, number>()
  for (const item of (await equipmentBundleApi.getById(id)).items ?? []) {
    if (!item.is_optional) needed.set(item.equipment_type_id, (needed.get(item.equipment_type_id) ?? 0) + item.quantity)
  }
  if (needed.size === 0) return 0
  const free = await Promise.all([...needed].map(async ([typeId, quantity]) => {
    const ids = await idsOfType(typeId)
    const rows = ids.length ? await equipmentAvailability.loadBatch(ids, from, to) : []
    return Math.floor(rows.reduce((sum, row) => sum + row.available, 0) / quantity)
  }))
  return Math.min(...free)
}

/** Wie viele Stück oder Sets im ganzen Zeitraum frei sind. */
export async function freeRentals({ kind, id, start, end }: Pick<RentalRequest, 'kind' | 'id' | 'start' | 'end'>): Promise<number> {
  return kind === 'bundle' ? freeBundles(id, start, end) : (await equipmentAvailability.load(id, start, end)).available
}
