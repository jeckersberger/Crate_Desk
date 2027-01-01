import axios from 'axios'
import { api, projectApi } from './api'
import { assertAuthSession, captureAuthSession } from './authSession'
import { uuid } from './equipmentWire'
import { wireList, wireReader, wireRequest } from './moduleWire'
import { isDefinitiveRejection, RentalOperationQueue, type PendingRentalWrite } from './rentalOperations'
import type { CopyProjectInput, ProjectChecklist, ProjectChecklistItem, ProjectCreation, ProjectFromQuoteInput, ProjectRef, CustomerRef } from '../types/projectCreation'
import type { ProjectStatus } from '../types/project'

const base = '/api/v1/projects'
/** Der Dienst entfernt damit die Kundenzuordnung; ein fehlendes Feld lässt sie unverändert. */
export const NO_CUSTOMER = '00000000-0000-0000-0000-000000000000'
// So viele Kennungen passen sicher in eine Adresse.
const maxIdsPerRead = 50

const parseCustomer = (value: unknown): CustomerRef => {
  const row = wireReader(value, 'Kunden')
  return { id: row.id('id'), name: row.text('company_name') || 'Ohne Firmenname', email: row.optional('email', row.text) ?? '', phone: row.optional('phone', row.text) ?? '' }
}
const parseProjectRef = (value: unknown): ProjectRef => {
  const row = wireReader(value, 'Projekte')
  const day = (key: string) => (row.optional(key, row.text) ?? '').slice(0, 10)
  return { id: row.id('id'), name: row.text('name'), start_date: day('start_date'), end_date: day('end_date'), start_at: row.optional('start_at', row.time), end_at: row.optional('end_at', row.time) }
}

/** Bringt eine Anfrage über „Angebot gesendet“ zu „Bestätigt“; der Dienst lässt keinen Schritt aus. */
export async function confirmProject(id: string, status: ProjectStatus): Promise<void> {
  if (status === 'inquiry') await projectApi.updateStatus(id, 'offer_sent')
  await projectApi.updateStatus(id, 'confirmed')
}

/** Löst Kennungen in Einträge auf. Gelöschte Einträge fehlen im Ergebnis. */
async function lookup<T extends { id: string }>(url: string, what: string, ids: string[], parse: (raw: unknown) => T): Promise<Record<string, T>> {
  const wanted = [...new Set(ids.filter(uuid))]
  if (wanted.length === 0) return {}
  if (wanted.length === 1) {
    try {
      return { [wanted[0]]: await wireRequest('get', `${url}/${wanted[0]}`, parse) }
    } catch (error) {
      if (axios.isAxiosError(error) && error.response?.status === 404) return {}
      throw error
    }
  }
  const parts = Array.from({ length: Math.ceil(wanted.length / maxIdsPerRead) }, (_, part) => wanted.slice(part * maxIdsPerRead, (part + 1) * maxIdsPerRead))
  const rows = (await Promise.all(parts.map(part => wireList(url, what, parse, { ids: part.join(',') })))).flat()
  return Object.fromEntries(rows.filter(row => wanted.includes(row.id)).map(row => [row.id, row]))
}
export const loadCustomers = (ids: string[]) => lookup('/api/v1/customers', 'Kunden', ids, parseCustomer)
export const loadProjectRefs = (ids: string[]) => lookup(base, 'Projekte', ids, parseProjectRef)

/** Eine Seite passender Kunden für Auswahlfelder. */
export async function searchCustomers(search: string, signal?: AbortSignal): Promise<{ items: CustomerRef[]; total: number }> {
  const session = captureAuthSession()
  const { data } = await api.get<unknown>('/api/v1/customers', { params: { page: 1, per_page: 50, ...(search ? { search } : {}) }, authSession: session, signal })
  assertAuthSession(session)
  const page = Array.isArray(data) ? { data } : (data ?? {}) as { data?: unknown; meta?: { total?: unknown } }
  const rows = page.data ?? []
  if (!Array.isArray(rows)) throw new Error('Kunden: Die Antwort des Servers ist unvollständig. Bitte neu laden.')
  const total = 'meta' in page && typeof page.meta?.total === 'number' ? page.meta.total : rows.length
  return { items: rows.map(parseCustomer), total }
}

const what = 'Neues Projekt'
const reasons = { not_available: '', not_found: '', rejected: '' }
export function parseCreation(value: unknown): ProjectCreation {
  const row = wireReader(value, what)
  return {
    project: parseProjectRef((value as { project?: unknown }).project), created: row.flag('created'),
    reservations: row.list('reservations', raw => { const item = wireReader(raw, what); return { reservation_id: item.id('reservation_id'), equipment_id: item.id('equipment_id'), quantity: item.number('quantity') } }),
    shortages: row.list('shortages', raw => {
      const item = wireReader(raw, what)
      return {
        reservation_id: item.optional('reservation_id', item.id), equipment_id: item.id('equipment_id'), equipment_name: item.text('equipment_name'),
        quantity: item.number('quantity'), start_date: item.day('start_date'), end_date: item.day('end_date'), starts_at: item.optional('starts_at', item.time), ends_at: item.optional('ends_at', item.time),
        available: item.optional('available', item.number), missing: item.optional('missing', item.number),
        reason: item.oneOf('reason', reasons), message: item.text('message'),
      }
    }),
    packlists: row.list('packlists', raw => { const item = wireReader(raw, what); return { id: item.id('id'), name: item.text('name'), items: item.number('items'), skipped: item.number('skipped') } }),
    unmatched_positions: row.list('unmatched_positions', raw => { const item = wireReader(raw, what); return { description: item.text('description'), quantity: item.quantity('quantity'), unit: item.text('unit') } }),
  }
}

function copyQueue(projectId: string): RentalOperationQueue {
  const session = captureAuthSession()
  if (!session.tenantId || !session.userId) throw new Error('Bitte erneut anmelden.')
  return new RentalOperationQueue(localStorage, `project-copy:${session.tenantId}:${session.userId}:${projectId}`, () => crypto.randomUUID())
}
async function sendCopy(projectId: string, operation: PendingRentalWrite): Promise<ProjectCreation> {
  const queue = copyQueue(projectId), session = captureAuthSession()
  if (operation.url !== `${base}/${projectId}/copy`) throw new Error('Die gespeicherte Kopie gehört nicht zu diesem Projekt.')
  queue.markUncertain(operation.operationId)
  try {
    // Große Projekte werden Stück für Stück geprüft; der Dienst antwortet spätestens nach zwei Minuten.
    const response = await api.post<unknown>(operation.url, { ...operation.body, operation_id: operation.operationId }, { authSession: session, timeout: 130_000 })
    assertAuthSession(session)
    const data = response.data
    const result = parseCreation(data && typeof data === 'object' && 'data' in data ? data.data : data)
    if (result.project.id === projectId) throw new Error('Die Kopie wurde nicht bestätigt. Bitte erneut senden.')
    queue.settle(operation.operationId)
    return result
  } catch (error) {
    if (!operation.uncertain && axios.isAxiosError(error) && isDefinitiveRejection(error.response?.status)) queue.settle(operation.operationId)
    throw error
  }
}

export const projectCopies = {
  /** Eine gesendete, aber nicht bestätigte Kopie dieses Projekts. */
  pending: (projectId: string) => copyQueue(projectId).pending(),
  async create(projectId: string, input: CopyProjectInput) {
    return sendCopy(projectId, copyQueue(projectId).prepare('POST', `${base}/${projectId}/copy`, { ...input }))
  },
  /** Sendet genau denselben Auftrag erneut; der Dienst legt dadurch kein zweites Projekt an. */
  async retry(projectId: string) {
    const operation = copyQueue(projectId).pending()
    if (!operation) throw new Error('Es gibt keine offene Kopie.')
    return sendCopy(projectId, operation)
  },
  /** Gibt einen unbestätigten Auftrag auf; ein bereits angelegtes Projekt bleibt bestehen. */
  discard(projectId: string) {
    const queue = copyQueue(projectId), operation = queue.pending()
    if (operation) queue.settle(operation.operationId)
  },
}

/** Je Angebot entsteht genau ein Projekt; erneutes Senden liefert dasselbe Projekt und setzt offene Reservierungen fort. */
export async function createProjectFromQuote(input: ProjectFromQuoteInput): Promise<ProjectCreation> {
  const session = captureAuthSession()
  const { data } = await api.post<unknown>(`${base}/from-quote`, input, { authSession: session, timeout: 130_000 })
  assertAuthSession(session)
  return parseCreation(data && typeof data === 'object' && 'data' in data ? data.data : data)
}

const parseChecklist = (projectId: string) => (value: unknown): ProjectChecklist => {
  const row = wireReader(value, 'Checkliste')
  if (row.id('project_id') !== projectId) throw new Error('Checkliste: Die Antwort gehört zu einem anderen Projekt.')
  return {
    revision: row.number('revision'),
    items: row.list('items', raw => { const item = wireReader(raw, 'Checkliste'); return { text: item.text('text'), done: item.flag('done') } }),
  }
}
export const projectChecklists = {
  load: (projectId: string) => wireRequest('get', `${base}/${projectId}/checklist`, parseChecklist(projectId)),
  save: (projectId: string, revision: number, items: ProjectChecklistItem[]) =>
    wireRequest('put', `${base}/${projectId}/checklist`, parseChecklist(projectId), { expected_revision: revision, items }),
}
