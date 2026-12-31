import { PROJECT_STATUS_OPTIONS, type ProjectStatus } from '../types/project'
import { fetchPage } from './finance'

// Anzahlen für Übersicht und Navigation. Es wird je Zahl nur ein Datensatz geladen;
// die Gesamtzahl liefert der Dienst in den Seitenangaben.

async function count(url: string, filter: object = {}): Promise<number> {
  return (await fetchPage(url, { ...filter, page: 1, per_page: 1 }, 'Anzahl', raw => raw)).total
}

export const countEquipment = (status?: string) => count('/api/v1/equipment', status ? { status } : {})
export const countProjects = (status?: ProjectStatus) => count('/api/v1/projects', status ? { status } : {})
/** Bestätigt, in Vorbereitung oder aktiv; dieselbe Abgrenzung wie in den Auswertungen. */
export async function countRunningProjects(): Promise<number> {
  const counts = await Promise.all((['confirmed', 'in_preparation', 'active'] as const).map(countProjects))
  return counts.reduce((sum, value) => sum + value, 0)
}

const EQUIPMENT_STATUSES = ['available', 'reserved', 'checked_out', 'in_transit', 'in_maintenance', 'damaged'] as const
export type EquipmentStatus = typeof EQUIPMENT_STATUSES[number]

/** Ausgemusterte Geräte zählen nicht zum Bestand. */
export async function equipmentByStatus(): Promise<{ status: EquipmentStatus; count: number }[]> {
  return Promise.all(EQUIPMENT_STATUSES.map(async status => ({ status, count: await countEquipment(status) })))
}

export async function projectsByStatus(): Promise<{ status: ProjectStatus; label: string; count: number }[]> {
  return Promise.all(PROJECT_STATUS_OPTIONS.map(async ({ value, label }) => ({ status: value, label, count: await countProjects(value) })))
}
