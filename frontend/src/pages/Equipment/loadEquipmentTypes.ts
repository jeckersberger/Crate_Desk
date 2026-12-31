import { equipmentTypeApi } from '../../services/api'
import type { EquipmentType } from '../../types/equipment'

export async function loadEquipmentTypes(): Promise<EquipmentType[]> {
  const all: EquipmentType[] = []
  for (;;) {
    const page = await equipmentTypeApi.list({ limit: 100, offset: all.length }) as {
      data: EquipmentType[]; total: number; limit: number; offset: number
    }
    if (!page || !Array.isArray(page.data) || !Number.isSafeInteger(page.total) || page.total < all.length ||
        page.offset !== all.length || page.data.length > 100 || page.data.length === 0 && all.length < page.total) {
      throw new Error('Die Typenliste ist unvollständig. Bitte erneut laden.')
    }
    all.push(...page.data)
    if (all.length >= page.total) return all
  }
}
