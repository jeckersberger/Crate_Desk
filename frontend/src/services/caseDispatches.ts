import axios from 'axios'
import { api } from './api'
import { count, record, unwrapStock } from '../types/equipmentStock'
import { uuid, locationCatalog, type StockLocation } from './locationStock'
import { flightcases } from './flightcases'
import type { ProjectAllocation } from './projectRental'
import { warehouseBookings } from './warehouseBookings'
import { caseDate, parseCaseSnapshot, verifyCaseSnapshot, type CaseSnapshot } from '../types/flightcases'
import { parseCaseDispatch, parseCasePolicy, parseDispatchReceipt, verifyCaseDispatch, type CasePolicy } from '../types/caseDispatch'
import { assertDispatchOwner, dispatchLocalSlots, readDispatchLocal, saveDispatchLocal, type DispatchOwner } from './caseDispatchStorage'
export const dispatchRoot = '/api/v1/flightcase-dispatches'
export interface DispatchCase { snapshot: CaseSnapshot; policy: CasePolicy; saved_at: string }
const outage = (e: unknown) => axios.isAxiosError(e) && (!e.response || e.response.status >= 500)
function allocations(raw: unknown, projectId: string): ProjectAllocation[] {
  if (!Array.isArray(raw) || raw.some(a => !record(a) || !uuid(a.id) || !uuid(a.equipment_id) || a.project_id !== projectId || ![a.quantity, a.checked_out, a.returned, a.returned_damaged, a.outstanding].every(count) || Number(a.checked_out) > Number(a.quantity) || a.checked_out !== Number(a.returned) + Number(a.returned_damaged) + Number(a.outstanding) || typeof a.status !== 'string') || new Set(raw.map(a => a.id)).size !== raw.length) throw new Error('Projektallokationen sind unvollständig.')
  return raw as ProjectAllocation[]
}
function locations(raw: unknown, tenant: string): StockLocation[] {
  if (!Array.isArray(raw) || raw.some(l => !record(l) || !uuid(l.id) || l.tenant_id !== tenant || typeof l.code !== 'string' || !l.code.trim() || typeof l.is_active !== 'boolean') || new Set(raw.map(l => l.id)).size !== raw.length) throw new Error('Lagerortkatalog ist ungültig.')
  return raw as StockLocation[]
}
async function cachedRows<T>(s: DispatchOwner, slot: string, fetch: () => Promise<unknown>, parse: (v: unknown) => T) {
  assertDispatchOwner(s)
  try { const rows = parse(await fetch()); assertDispatchOwner(s); const value = { rows, saved_at: new Date().toISOString() }; saveDispatchLocal(s, slot, value); return { ...value, offline: false } }
  catch (e) { if (!outage(e)) throw e; const copy = readDispatchLocal(s, slot, raw => { if (!record(raw) || !caseDate(raw.saved_at)) throw new Error('Gespeicherte Auswahl ist ungültig.'); return { rows: parse(raw.rows), saved_at: raw.saved_at } }); if (!copy) throw e; return { ...copy, offline: true } }
}
const idPath = (id: string) => { if (!uuid(id)) throw new Error('Ungültige Case-Ausgabe.'); return `${dispatchRoot}/${id}` }
async function page(s: DispatchOwner, path: string, currentPage: number, params: Record<string, string> = {}) {
  assertDispatchOwner(s); if (!count(currentPage) || !currentPage) throw new Error('Ungültige Seite.')
  const v: unknown = (await api.get(path, { params: { ...params, page: currentPage, per_page: 20 }, authSession: s, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (raw: unknown) => record(raw) && !raw.error ? { data: raw.data, meta: raw.meta } : raw] })).data
  assertDispatchOwner(s)
  if (!record(v) || !Array.isArray(v.data) || !record(v.meta) || v.meta.page !== currentPage || v.meta.per_page !== 20 || !(count(v.meta.total) || v.meta.total === undefined && !v.data.length)) throw new Error('Case-Ausgabeliste ist unvollständig.')
  const total = Number(v.meta.total || 0); if (v.data.length !== Math.min(20, Math.max(0, total - (currentPage - 1) * 20))) throw new Error('Case-Ausgabeseite ist unvollständig.')
  return { items: v.data as unknown[], total }
}
export function readDispatchCase(s: DispatchOwner, id: string) {
  return readDispatchLocal(s, `case:${id}`, raw => {
    if (!record(raw) || !caseDate(raw.saved_at)) throw new Error('Lokale Case-Vorlage ist ungültig.')
    const snapshot = parseCaseSnapshot(raw.snapshot, s.tenantId!), policy = parseCasePolicy(raw.policy, s.tenantId!, id)
    if (snapshot.case.id !== id) throw new Error('Lokale Case-Vorlage gehört zu einem anderen Case.')
    return { snapshot, policy, saved_at: raw.saved_at }
  })
}
export const caseDispatches = {
  async case(s: DispatchOwner, id: string): Promise<DispatchCase> {
    if (!uuid(id)) throw new Error('Ungültiges Flightcase.'); assertDispatchOwner(s)
    const [snapshot, raw] = await Promise.all([flightcases.snapshot(s, id), api.get(`/api/v1/flightcases/${id}/policy`, { authSession: s }).then(r => unwrapStock(r.data))])
    const policy = parseCasePolicy(raw, s.tenantId!, id); assertDispatchOwner(s)
    const data = { snapshot, policy, saved_at: new Date().toISOString() }; saveDispatchLocal(s, `case:${id}`, data); return data
  },
  async list(s: DispatchOwner, currentPage: number, caseId?: string, projectId?: string) {
    if (caseId && !uuid(caseId) || projectId && !uuid(projectId)) throw new Error('Ungültiger Ausgabefilter.')
    const result = await page(s, dispatchRoot, currentPage, { ...(caseId ? { case_id: caseId } : {}), ...(projectId ? { project_id: projectId } : {}) })
    const items = result.items.map(v => parseCaseDispatch(v, s.tenantId!)); await Promise.all(items.map(verifyCaseDispatch)); assertDispatchOwner(s)
    if (items.some(i => caseId && i.case_id !== caseId || projectId && i.project_id !== projectId) || new Set(items.map(i => i.id)).size !== items.length) throw new Error('Ausgabeseite gehört nicht zur Auswahl.')
    return { items, total: result.total }
  },
  async detail(s: DispatchOwner, id: string) {
    assertDispatchOwner(s); const d = parseCaseDispatch(unwrapStock((await api.get(idPath(id), { authSession: s })).data), s.tenantId!, id); await verifyCaseDispatch(d); assertDispatchOwner(s)
    saveDispatchLocal(s, `copy:${id}`, { dispatch: d, saved_at: new Date().toISOString() }); return d
  },
  async local(s: DispatchOwner, id: string) {
    const saved = readDispatchLocal(s, `copy:${id}`, v => { if (!record(v) || !caseDate(v.saved_at)) throw new Error('Lokale Case-Ausgabe ist ungültig.'); return { dispatch: parseCaseDispatch(v.dispatch, s.tenantId!, id), saved_at: v.saved_at } })
    if (saved) await verifyCaseDispatch(saved.dispatch); assertDispatchOwner(s); return saved
  },
  async copies(s: DispatchOwner) {
    const results = await Promise.allSettled(dispatchLocalSlots(s, 'copy:').map(slot => this.local(s, slot.slice(5))))
    assertDispatchOwner(s); return results.flatMap(r => r.status === 'fulfilled' && r.value ? [r.value] : [])
  },
  async history(s: DispatchOwner, id: string, currentPage: number) {
    const p = await page(s, `${idPath(id)}/history`, currentPage), items = await Promise.all(p.items.map(v => parseDispatchReceipt(v, s.tenantId!))); assertDispatchOwner(s)
    if (items.some(r => r.dispatch?.id !== id) || new Set(items.map(i => i.operation_id)).size !== items.length) throw new Error('Beleg gehört nicht zu dieser Case-Ausgabe.')
    return { items, total: p.total }
  },
  async allocations(s: DispatchOwner, projectId: string) { if (!uuid(projectId)) throw new Error('Ungültiges Projekt.'); return cachedRows(s, `allocations:${projectId}`, async () => unwrapStock((await api.get(`/api/v1/projects/${projectId}/equipment`, { authSession: s })).data), raw => allocations(raw, projectId)) },
  async locations(s: DispatchOwner) { return cachedRows(s, 'locations', locationCatalog, raw => locations(raw, s.tenantId!)) },
  async stocks(s: DispatchOwner, ids: string[]) { const rows = await Promise.all([...new Set(ids)].map(id => warehouseBookings.snapshot(s, id))); assertDispatchOwner(s); return rows },
  verifyCase: async (data: DispatchCase) => verifyCaseSnapshot(data.snapshot),
}
