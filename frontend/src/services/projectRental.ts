import axios from 'axios'
import { api } from './api'
import { useAuthStore } from '../stores/authStore'
import { assertAuthSession, captureAuthSession, type AuthSession } from './authSession'
import { RentalOperationQueue, isDefinitiveRejection, scannerOperationId, type PendingRentalWrite } from './rentalOperations'
import { damagedReturn, type DamagedReturn } from './damagedReturns'
import { deviceName } from './scanResolve'
import type { Project } from '../types/project'
import { berlinInstant, endInstant } from '../utils/berlinTime'

export interface ProjectAllocation {
  id: string
  project_id: string
  equipment_id: string
  requirement_id?: string
  source_kind?: string
  quantity: number
  checked_out: number
  returned: number
  returned_damaged: number
  outstanding: number
  /** Verbrauchtes Material; in returned enthalten, weil es nicht mehr aussteht. */
  consumed?: number
  allocated_from?: string
  allocated_until?: string
  status: string
  notes?: string
}

export interface EquipmentChoice {
  id: string
  name: string
  sku?: string
  equipment_type_id?: string
  barcode?: string
  quantity_total?: number
  quantity_available?: number
}

/** Was zurückgenommen werden kann: Ausstehendes und Reste von Verbrauchsmaterial. */
export const returnable = (item: Pick<ProjectAllocation, 'outstanding' | 'consumed'>) => item.outstanding + (item.consumed ?? 0)

function unwrap(value: unknown): unknown {
  if (value && typeof value === 'object' && 'data' in value) return value.data
  return value
}

export function rentalError(error: unknown): string {
  if (axios.isAxiosError(error)) {
    const envelope: unknown = error.response?.data
    if (envelope && typeof envelope === 'object' && 'error' in envelope) {
      const detail = envelope.error
      if (detail && typeof detail === 'object' && 'message' in detail && typeof detail.message === 'string') return detail.message
    }
  }
  return error instanceof Error ? error.message : 'Die Buchung konnte nicht bestätigt werden.'
}

type Owner = AuthSession & { tenantId: string; userId: string }
function owner(): Owner {
  const session = captureAuthSession()
  if (!session.tenantId || !session.userId || !useAuthStore.getState().token) throw new Error('Bitte erneut anmelden, bevor Sie Material buchen.')
  return { ...session, tenantId: session.tenantId, userId: session.userId }
}
function queue(projectId: string, scope = owner()): RentalOperationQueue {
  return new RentalOperationQueue(localStorage, `rental-write:${scope.tenantId}:${scope.userId}:${projectId}`, () => crypto.randomUUID())
}

async function send(projectId: string, operation: PendingRentalWrite, scope: Owner): Promise<DamagedReturn | null> {
  assertAuthSession(scope)
  const saved = queue(projectId, scope)
  // The project controls stored paths; do not replay a record into another API.
  const base = `/api/v1/projects/${projectId}/equipment`
  if (!(operation.url === base || operation.url.startsWith(base + '/') ||
      operation.url === '/api/v1/scanner/checkout' || operation.url === '/api/v1/scanner/checkin')) {
    throw new Error('Die gespeicherte Buchung gehört nicht zu diesem Projekt.')
  }
  // Persist uncertainty before sending: a closed tab may never execute catch.
  saved.markUncertain(operation.operationId)
  try {
    const result = await api.request<unknown>({
      method: operation.method, url: operation.url,
      data: operation.body, headers: { 'Idempotency-Key': operation.operationId }, authSession: scope,
    })
    assertAuthSession(scope)
    const data = unwrap(result.data)
    if (operation.url.startsWith('/api/v1/scanner/')) {
      const items = operation.body.items
      const expected: unknown = Array.isArray(items) ? items[0] : null
      const actual: unknown = Array.isArray(data) && data.length === 1 ? data[0] : null
      const action = operation.url.endsWith('/checkin') ? 'checkin' : 'checkout'
      const expectedId = await scannerOperationId(scope.tenantId, operation.operationId)
      if (!expected || typeof expected !== 'object' || !('equipment_id' in expected) || !('quantity' in expected) ||
          !actual || typeof actual !== 'object' || !('id' in actual) || actual.id !== expectedId ||
          !('project_id' in actual) || actual.project_id !== projectId || !('equipment_id' in actual) || actual.equipment_id !== expected.equipment_id ||
          !('quantity' in actual) || actual.quantity !== expected.quantity || !('action' in actual) || actual.action !== action ||
          (('location_id' in expected || 'source_unassigned' in expected) && (
            !('stock_revision' in actual) || typeof actual.stock_revision !== 'number' || !Number.isSafeInteger(actual.stock_revision) || actual.stock_revision < 1 ||
            (action === 'checkout' ? !('from_location_id' in actual) || actual.from_location_id !== ('location_id' in expected ? expected.location_id : null) :
              !('to_location_id' in actual) || actual.to_location_id !== ('location_id' in expected ? expected.location_id : null)))) ||
          ('allocation_id' in expected && (!('allocation_id' in actual) || actual.allocation_id !== expected.allocation_id)) ||
          (action === 'checkin' && (!('disposition' in expected) || !('disposition' in actual) || actual.disposition !== expected.disposition))) {
        throw new Error('Unvollständige Buchungsbestätigung. Bitte erneut senden.')
      }
    } else if (operation.method === 'POST') {
      if (!data || typeof data !== 'object' || !('equipment_id' in data) ||
          data.equipment_id !== operation.body.equipment_id || !('id' in data) || typeof data.id !== 'string' || !data.id ||
          !('project_id' in data) || data.project_id !== projectId || !('quantity' in data) || data.quantity !== operation.body.quantity) {
        throw new Error('Ungültige Buchungsbestätigung. Bitte erneut senden.')
      }
    }
    assertAuthSession(scope)
    saved.settle(operation.operationId)
    return damagedReturn(operation)
  } catch (error) {
    if (!operation.uncertain && axios.isAxiosError(error) && isDefinitiveRejection(error.response?.status)) saved.settle(operation.operationId)
    throw error
  }
}

export const equipmentChoiceLimit = 100

export const projectRental = {
  async equipmentName(equipmentId: string): Promise<string> {
    const result = unwrap((await api.get<unknown>(`/api/v1/equipment/${equipmentId}`)).data)
    if (!result || typeof result !== 'object' || !('id' in result) || result.id !== equipmentId ||
        !('name' in result) || typeof result.name !== 'string') throw new Error('Equipment konnte nicht geladen werden.')
    return deviceName(result)
  },
  async list(projectId: string): Promise<ProjectAllocation[]> {
    const result = unwrap((await api.get<unknown>(`/api/v1/projects/${projectId}/equipment`)).data)
    if (!Array.isArray(result)) throw new Error('Materialzuweisungen konnten nicht gelesen werden.')
    return result.map((item: unknown) => {
      if (!item || typeof item !== 'object' || !('id' in item) || typeof item.id !== 'string' ||
          !('project_id' in item) || item.project_id !== projectId ||
          !('equipment_id' in item) || typeof item.equipment_id !== 'string' ||
          !('quantity' in item) || typeof item.quantity !== 'number' ||
          !('checked_out' in item) || typeof item.checked_out !== 'number' ||
          !('returned' in item) || typeof item.returned !== 'number' ||
          !('returned_damaged' in item) || typeof item.returned_damaged !== 'number' ||
          !('outstanding' in item) || typeof item.outstanding !== 'number' ||
          'consumed' in item && typeof item.consumed !== 'number' ||
          !('status' in item) || typeof item.status !== 'string') throw new Error('Ungültige Materialzuweisung.')
      return item as ProjectAllocation
    })
  },
  /** Höchstens equipmentChoiceLimit Treffer; volle Listen weist EquipmentChoiceHint aus. */
  async choices(search: string): Promise<EquipmentChoice[]> {
    const result = unwrap((await api.get<unknown>('/api/v1/equipment', { params: { per_page: equipmentChoiceLimit, search, search_sku: true } })).data)
    const items = Array.isArray(result) ? result : result && typeof result === 'object' && 'items' in result ? result.items : null
    if (!Array.isArray(items)) throw new Error('Equipment konnte nicht geladen werden.')
    return items.flatMap((item: unknown) => {
      if (!item || typeof item !== 'object' || !('id' in item) || typeof item.id !== 'string' ||
          !('name' in item) || typeof item.name !== 'string') return []
      return [{ id: item.id, name: item.name,
        equipment_type_id: 'equipment_type_id' in item && typeof item.equipment_type_id === 'string' ? item.equipment_type_id : undefined,
        sku: 'sku' in item && typeof item.sku === 'string' ? item.sku : undefined,
        quantity_available: 'quantity_available' in item && typeof item.quantity_available === 'number' ? item.quantity_available : undefined }]
    })
  },
  pending: (projectId: string) => queue(projectId).pending(),
  async retry(projectId: string): Promise<DamagedReturn | null> {
    const scope = owner()
    const pending = queue(projectId, scope).pending()
    return pending && send(projectId, pending, scope)
  },
  async allocate(project: Project, equipmentId: string, quantity: number): Promise<void> {
    const scope = owner()
    // Freeze both boundaries before sending so project edits cannot alter a retry.
    let from = project.occupied_from, until = project.occupied_until
    // Without exact times the project covers whole days, including the final teardown day.
    const dates = [project.start_date, project.setup_date].filter((date): date is string => !!date).map(date => date.slice(0, 10)).sort()
    const ends = [project.end_date, project.teardown_date].filter((date): date is string => !!date).map(date => date.slice(0, 10)).sort()
    if (!dates.length || !ends.length) throw new Error('Bitte zuerst die Projekttermine festlegen.')
    from ??= berlinInstant(dates[0])
    until ??= endInstant(ends[ends.length - 1])
    if (!(Date.parse(until) > Date.parse(from))) throw new Error('Ungültiger Projektzeitraum.')
    await send(project.id, queue(project.id, scope).prepare('POST', `/api/v1/projects/${project.id}/equipment`, {
      equipment_id: equipmentId, quantity, allocated_from: from, allocated_until: until,
    }), scope)
  },
  async release(projectId: string, assignmentId: string): Promise<void> {
    const scope = owner()
    await send(projectId, queue(projectId, scope).prepare('DELETE', `/api/v1/projects/${projectId}/equipment/${assignmentId}`, {}), scope)
  },
  async move(projectId: string, equipmentId: string, action: 'checkout' | 'checkin', quantity: number, disposition: 'serviceable' | 'damaged', notes: string, allocationId?: string, locationId?: string | null): Promise<DamagedReturn | null> {
    const scope = owner()
    const item = { ...(locationId !== undefined ? locationId === null && action === 'checkout' ? { source_unassigned: true } : { location_id: locationId } : {}), equipment_id: equipmentId, quantity, ...(allocationId ? { allocation_id: allocationId } : {}),
      ...(action === 'checkin' ? { disposition, condition_notes: notes } : {}) }
    return send(projectId, queue(projectId, scope).prepare('POST', `/api/v1/scanner/${action}`, {
      project_id: projectId, device_id: 'web', items: [item],
    }), scope)
  },
}
