import axios from 'axios'
import { api } from './api'
import { useAuthStore } from '../stores/authStore'
import { calendarDate } from '../types/availabilityDates'
import { endBound, endDay, endInstant, startBound, startDay, startInstant } from '../utils/berlinTime'
import { RentalOperationQueue, isDefinitiveRejection, rentalUuidV5, type PendingRentalWrite } from './rentalOperations'

export type ReservationStatus = 'pending' | 'confirmed' | 'cancelled'
export interface Reservation {
  id: string
  project_id: string
  equipment_id: string
  quantity: number
  start_date: string
  end_date: string
  /** Genauer Zeitraum; das Ende zählt nicht mit. */
  starts_at?: string
  ends_at?: string
  status: ReservationStatus
  operation_id?: string
  rental_requirement_id?: string
  rental_revision: number
  allocation_id?: string
  reconciliation_required: boolean
}
type Owner = { tenantId: string; userId: string }
declare module 'axios' {
  interface AxiosRequestConfig { reservationOwner?: Owner }
}

function owner(): Owner {
  const { tenantId, user, token } = useAuthStore.getState()
  if (!tenantId || !user?.id || !token) throw new Error('Bitte erneut anmelden, bevor Sie Reservierungen ändern.')
  return { tenantId, userId: user.id }
}
function assertOwner(expected: Owner) {
  const actual = owner()
  if (actual.tenantId !== expected.tenantId || actual.userId !== expected.userId) {
    throw new Error('Das Konto wurde gewechselt. Die Reservierung bleibt im ursprünglichen Konto gespeichert.')
  }
}
// Runs again on automatic token refresh retries; a different login cannot inherit a write.
api.interceptors.request.use(config => {
  if (config.reservationOwner) assertOwner(config.reservationOwner)
  return config
}, error => { throw error }, { synchronous: true })

function queue(projectId: string, scope = owner()) {
  return new RentalOperationQueue(localStorage, `reservation-write:${scope.tenantId}:${scope.userId}:${projectId}`, () => crypto.randomUUID())
}
function record(value: unknown): value is Record<string, unknown> {
  return !!value && typeof value === 'object' && !Array.isArray(value)
}
function unwrap(value: unknown): unknown { return record(value) && 'data' in value ? value.data : value }
const uuid = (value: unknown): value is string => typeof value === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[1-5][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i.test(value)
const date = calendarDate
const moment = (value: unknown): value is string => typeof value === 'string' && value.includes('T') && Number.isFinite(Date.parse(value))
const sameMoment = (value: unknown, expected: unknown) => moment(value) && moment(expected) && Date.parse(value) === Date.parse(expected)
/** Tage und, wo eine Uhrzeit angegeben ist, der genaue Zeitpunkt. */
function periodFields(start: string, end: string) {
  if (!(date(start) || moment(start)) || !(date(end) || moment(end)) || Date.parse(endInstant(end)) <= Date.parse(startInstant(start))) throw new Error('Das Ende muss nach dem Beginn liegen.')
  return { start_date: startDay(start), end_date: endDay(end), ...(moment(start) ? { starts_at: start } : {}), ...(moment(end) ? { ends_at: end } : {}) }
}
/** Zeitraum einer Reservierung: Uhrzeiten nur, wo es welche gibt. */
export const reservationPeriod = (item: Reservation) => ({ start: item.starts_at ? startBound(item.starts_at) : item.start_date, end: item.ends_at ? endBound(item.ends_at) : item.end_date })
function parse(value: unknown, projectId: string): Reservation {
  if (record(value)) value = { ...value,
    start_date: typeof value.start_date === 'string' ? value.start_date.slice(0, 10) : value.start_date,
    end_date: typeof value.end_date === 'string' ? value.end_date.slice(0, 10) : value.end_date }
  if (!record(value) || !uuid(value.id) || value.project_id !== projectId || !uuid(value.equipment_id) ||
      !Number.isSafeInteger(value.quantity) || typeof value.quantity !== 'number' || value.quantity < 1 ||
      !date(value.start_date) || !date(value.end_date) || value.end_date < value.start_date ||
      (value.status !== 'pending' && value.status !== 'confirmed' && value.status !== 'cancelled') ||
      typeof value.reconciliation_required !== 'boolean') throw new Error('Ungültige Reservierungsdaten.')
  const revision = value.rental_revision ?? 0
  if (!Number.isSafeInteger(revision) || typeof revision !== 'number' || revision < 0 ||
      (!value.reconciliation_required && (!uuid(value.rental_requirement_id) || revision < 1))) {
    throw new Error('Ungültige Reservierungsrevision.')
  }
  return { id: value.id, project_id: projectId, equipment_id: value.equipment_id, quantity: value.quantity,
    start_date: value.start_date, end_date: value.end_date, status: value.status,
    ...(moment(value.starts_at) ? { starts_at: value.starts_at } : {}), ...(moment(value.ends_at) ? { ends_at: value.ends_at } : {}),
    operation_id: typeof value.operation_id === 'string' ? value.operation_id : undefined,
    rental_requirement_id: typeof value.rental_requirement_id === 'string' ? value.rental_requirement_id : undefined,
    rental_revision: revision, allocation_id: typeof value.allocation_id === 'string' ? value.allocation_id : undefined,
    reconciliation_required: value.reconciliation_required }
}

async function send(projectId: string, operation: PendingRentalWrite, scope: Owner): Promise<void> {
  assertOwner(scope)
  const saved = queue(projectId, scope)
  const { request, expected } = operation.body
  const periodMatches = record(request) && record(expected) && ['start_date', 'end_date', 'starts_at', 'ends_at'].every(field => request[field] === expected[field])
  if (!record(request) || !record(expected) || expected.project_id !== projectId || !uuid(expected.equipment_id) ||
      typeof expected.quantity !== 'number' || !Number.isSafeInteger(expected.quantity) || expected.quantity < 1 ||
      typeof expected.rental_revision !== 'number' || !Number.isSafeInteger(expected.rental_revision) || expected.rental_revision < 1 ||
      !date(expected.start_date) || !date(expected.end_date) || expected.end_date < expected.start_date ||
      !uuid(operation.operationId) ||
      !(operation.method === 'POST' && operation.url === '/api/v1/reservations' && request.project_id === projectId &&
          ['equipment_id', 'quantity'].every(field => request[field] === expected[field]) && periodMatches && expected.status === 'pending' ||
        operation.method === 'PATCH' && uuid(expected.id) && operation.url === `/api/v1/reservations/${expected.id}/period` && periodMatches ||
        operation.method === 'PATCH' && uuid(expected.id) && operation.url === `/api/v1/reservations/${expected.id}/status` &&
          request.status === expected.status && (request.status === 'confirmed' || request.status === 'cancelled'))) {
    throw new Error('Die gespeicherte Reservierung ist ungültig. Bitte den Support verständigen.')
  }
  saved.markUncertain(operation.operationId)
  try {
    const response = await api.request<unknown>({ method: operation.method, url: operation.url,
      data: request, headers: { 'Idempotency-Key': operation.operationId }, reservationOwner: scope })
    assertOwner(scope)
    const result = parse(unwrap(response.data), projectId)
    const expectedId = expected.id || await rentalUuidV5(scope.tenantId, 'reservation:' + operation.operationId)
    if (result.id !== expectedId || result.rental_requirement_id !== expectedId || result.equipment_id !== expected.equipment_id ||
        result.status !== expected.status || result.operation_id !== operation.operationId ||
        result.quantity !== expected.quantity || result.start_date !== expected.start_date || result.end_date !== expected.end_date ||
        expected.starts_at !== undefined && !sameMoment(result.starts_at, expected.starts_at) || expected.ends_at !== undefined && !sameMoment(result.ends_at, expected.ends_at) ||
        result.rental_revision !== expected.rental_revision || result.reconciliation_required ||
        (expected.rental_requirement_id && result.rental_requirement_id !== expected.rental_requirement_id) ||
        (result.status === 'confirmed' && !uuid(result.allocation_id))) {
      throw new Error('Unvollständige Reservierungsbestätigung. Bitte dieselbe Änderung erneut senden.')
    }
    saved.settle(operation.operationId)
  } catch (error) {
    if (!operation.uncertain && axios.isAxiosError(error) && isDefinitiveRejection(error.response?.status)) saved.settle(operation.operationId)
    throw error
  }
}

export const projectReservations = {
  async list(projectId: string): Promise<Reservation[]> {
    const result = unwrap((await api.get<unknown>('/api/v1/reservations', { params: { project_id: projectId } })).data)
    if (!Array.isArray(result)) throw new Error('Reservierungen konnten nicht geladen werden.')
    return result.map(item => parse(item, projectId))
  },
  pending: (projectId: string) => queue(projectId).pending(),
  async retry(projectId: string): Promise<void> {
    const scope = owner()
    const operation = queue(projectId, scope).pending()
    if (operation) await send(projectId, operation, scope)
  },
  /** Beginn und Ende sind Tage oder genaue Zeitpunkte. */
  async create(projectId: string, equipmentId: string, quantity: number, start: string, end: string): Promise<void> {
    if (!uuid(equipmentId) || !Number.isSafeInteger(quantity) || quantity < 1) throw new Error('Bitte Equipment und positive ganze Menge angeben.')
    const scope = owner()
    const request = { project_id: projectId, equipment_id: equipmentId, quantity, ...periodFields(start, end) }
    await send(projectId, queue(projectId, scope).prepare('POST', '/api/v1/reservations', {
      request, expected: { ...request, status: 'pending', rental_revision: 1 },
    }), scope)
  },
  /** Gibt einer Reservierung eigene Zeiten; bestätigte bleiben unverändert, wenn dann etwas fehlt. */
  async period(reservation: Reservation, start: string, end: string): Promise<void> {
    const scope = owner(), request = periodFields(start, end)
    const { starts_at: _from, ends_at: _until, ...unchanged } = reservation
    await send(reservation.project_id, queue(reservation.project_id, scope).prepare('PATCH', `/api/v1/reservations/${reservation.id}/period`, {
      request, expected: { ...unchanged, ...request, rental_revision: reservation.rental_revision + 1 },
    }), scope)
  },
  async status(reservation: Reservation, status: 'confirmed' | 'cancelled'): Promise<void> {
    const scope = owner()
    await send(reservation.project_id, queue(reservation.project_id, scope).prepare('PATCH', `/api/v1/reservations/${reservation.id}/status`, {
      request: { status }, expected: { ...reservation, status, rental_revision: reservation.rental_revision + 1 },
    }), scope)
  },
}
