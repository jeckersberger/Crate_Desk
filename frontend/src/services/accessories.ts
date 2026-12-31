import { wireReader, wireRequest } from './moduleWire'
import { api } from './api'

export interface Accessory { equipment_id: string; name: string; sku: string; unit: string; is_active: boolean; quantity: number; required: boolean }
export const accessoryLabels = { required: 'Gehört immer dazu', suggested: 'Vorschlag' }
export const accessoryKey = ['equipment-accessories'] as const

function parseAccessories(value: unknown): Accessory[] {
  if (!Array.isArray(value)) throw new Error('Das Zubehör konnte nicht gelesen werden. Bitte neu laden.')
  return value.map(row => {
    const r = wireReader(row, 'Zubehör')
    return { equipment_id: r.id('equipment_id'), name: r.text('name'), sku: r.text('sku'), unit: r.text('unit'), is_active: r.flag('is_active'), quantity: r.number('quantity'), required: r.flag('required') }
  })
}
const path = (equipment: string) => `/api/v1/equipment/${equipment}/accessories`

export const accessoryApi = {
  list: (equipment: string) => wireRequest('get', path(equipment), parseAccessories),
  /** Alles, was mit einem Stück mitgeht, auch Zubehör von Zubehör. */
  offer: (equipment: string) => wireRequest('get', `${path(equipment)}/offer`, parseAccessories),
  save: (equipment: string, accessory: string, quantity: number, required: boolean) => wireRequest('put', `${path(equipment)}/${accessory}`, parseAccessories, { quantity, required }),
  remove: async (equipment: string, accessory: string) => { await api.delete(`${path(equipment)}/${accessory}`) },
}
