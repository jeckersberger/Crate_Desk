import axios from 'axios'
import { api } from './api'
import { record, count, unwrapStock } from '../types/equipmentStock'
import { uuid } from './locationStock'
import { browserStorage } from './localBrowserStorage'
import { assertFlightcaseOwner, flightcaseOwner, readFlightcaseLocal, saveFlightcaseLocal, flightcaseKey, type FlightcaseOwner } from './flightcaseStorage'
import { parseCaseHeader, parseCaseSnapshot, parseCaseReport, verifyCaseSnapshot, verifyCaseReport, caseDate, type CaseSnapshot } from '../types/flightcases'
export const caseRoot = '/api/v1/flightcases'
export interface SavedCase { saved_at: string; snapshot: CaseSnapshot }
export function savedCase(scope: FlightcaseOwner, id: string) { return readFlightcaseLocal(scope, `snapshot:${id}`, v => { if (!record(v) || !caseDate(v.saved_at)) throw new Error('Ungültige lokale Arbeitskopie.'); const snapshot = parseCaseSnapshot(v.snapshot, scope.tenantId!); if (snapshot.case.id !== id) throw new Error('Falsche Arbeitskopie.'); return { saved_at: v.saved_at, snapshot } }) }
async function page(scope: FlightcaseOwner, path: string, page: number, params: Record<string, unknown> = {}) {
  assertFlightcaseOwner(scope)
  const raw: unknown = (await api.get(path, { authSession: scope, params: { page, per_page: 20, ...params }, transformResponse: [...(Array.isArray(axios.defaults.transformResponse) ? axios.defaults.transformResponse : []), (v: unknown) => record(v) && !v.error ? { data: v.data, meta: v.meta } : v] })).data
  assertFlightcaseOwner(scope)
  if (!record(raw) || !Array.isArray(raw.data) || !record(raw.meta) || raw.meta.page !== page || raw.meta.per_page !== 20 || !(count(raw.meta.total) || raw.meta.total === undefined && !raw.data.length)) throw new Error('Flightcase-Liste konnte nicht vollständig geladen werden.')
  const total = Number(raw.meta.total || 0)
  if (raw.data.length !== Math.min(20, Math.max(0, total - (page - 1) * 20))) throw new Error('Unvollständige Flightcase-Seite.')
  return { items: raw.data, total }
}
export const flightcases = {
  async list(scope: FlightcaseOwner, search: string, currentPage: number, active: string) { const result = await page(scope, `${caseRoot}/catalog`, currentPage, { search, active }); const items = result.items.map(v => parseCaseHeader(v, scope.tenantId!)); if (new Set(items.map(v => v.id)).size !== items.length) throw new Error('Doppelte Flightcase-Kennung.'); return { ...result, items } },
  async snapshot(scope: FlightcaseOwner, id: string) { if (!uuid(id)) throw new Error('Ungültige Flightcase-Kennung.'); assertFlightcaseOwner(scope); const snapshot = parseCaseSnapshot(unwrapStock((await api.get(`${caseRoot}/${id}/snapshot`, { authSession: scope })).data), scope.tenantId!); await verifyCaseSnapshot(snapshot); assertFlightcaseOwner(scope); if (snapshot.case.id !== id) throw new Error('Falsches Flightcase.'); saveFlightcaseLocal(scope, `snapshot:${id}`, { saved_at: new Date().toISOString(), snapshot }); return snapshot },
  async resolve(scope: FlightcaseOwner, barcode: string) { assertFlightcaseOwner(scope); const snapshot = parseCaseSnapshot(unwrapStock((await api.get(`${caseRoot}/resolve`, { params: { barcode: barcode.trim() }, authSession: scope })).data), scope.tenantId!); await verifyCaseSnapshot(snapshot); assertFlightcaseOwner(scope); if (snapshot.case.barcode !== barcode.trim()) throw new Error('Antwort passt nicht zum gescannten Flightcase-Barcode.'); saveFlightcaseLocal(scope, `snapshot:${snapshot.case.id}`, { saved_at: new Date().toISOString(), snapshot }); return snapshot },
  async history(scope: FlightcaseOwner, id: string, currentPage: number) { if (!uuid(id)) throw new Error('Ungültige Flightcase-Kennung.'); const result = await page(scope, `${caseRoot}/${id}/checks`, currentPage); const items = result.items.map(v => parseCaseReport(v, scope.tenantId!)); if (items.some(v => v.case_id !== id) || new Set(items.map(v => v.id)).size !== items.length) throw new Error('Falscher oder doppelter Prüfbericht.'); await Promise.all(items.map(verifyCaseReport)); assertFlightcaseOwner(scope); return { ...result, items } },
  local(scope = flightcaseOwner()) { const prefix = flightcaseKey(scope, 'snapshot:'), rows: SavedCase[] = [], storage = browserStorage(); for (let i = 0; i < storage.length; i++) { const key = storage.key(i); if (key?.startsWith(prefix)) { try { const saved = savedCase(scope, key.slice(prefix.length)); if (saved) rows.push(saved) } catch { /* One damaged copy must not hide other valid copies. */ } } } return rows },
}
