import { assertDispatchOwner, readDispatchLocal, saveDispatchLocal, type DispatchOwner } from './caseDispatchStorage'
import { caseDispatches } from './caseDispatches'
import { record } from '../types/equipmentStock'
import { caseDate } from '../types/flightcases'
import { locationCatalog, parseLocatedStock, uuid, type LocatedStock, type StockLocation } from './locationStock'
import type { CaseDispatch } from '../types/caseDispatch'
export interface DispatchResources { saved_at: string; stocks: LocatedStock[]; locations: StockLocation[] }
export function parseDispatchResources(s: DispatchOwner, d: CaseDispatch, v: unknown): DispatchResources {
  if (!record(v) || !caseDate(v.saved_at) || !Array.isArray(v.stocks) || !Array.isArray(v.locations)) throw new Error('Gespeicherte Lagerbestände der Case-Ausgabe sind unvollständig.')
  const stocks = v.stocks.map(raw => { if (!record(raw) || !uuid(raw.equipment_id)) throw new Error('Ungültiger Bestand.'); return parseLocatedStock(raw, raw.equipment_id) })
  if (stocks.length !== d.lines.length || new Set(stocks.map(i => i.equipment_id)).size !== stocks.length || d.lines.some(l => !stocks.some(stock => stock.equipment_id === l.equipment_id))) throw new Error('Bestände gehören nicht zur aktuellen Case-Zuordnung.')
  const locations = v.locations.map(raw => { if (!record(raw) || !uuid(raw.id) || raw.tenant_id !== s.tenantId || typeof raw.code !== 'string' || !raw.code.trim() || typeof raw.is_active !== 'boolean') throw new Error('Ungültiger Lagerort.'); return raw as unknown as StockLocation })
  if (new Set(locations.map(l => l.id)).size !== locations.length) throw new Error('Doppelte Lagerorte.')
  return { saved_at: v.saved_at, stocks, locations }
}
export const savedDispatchResources = (s: DispatchOwner, d: CaseDispatch) => readDispatchLocal(s, `resources:${d.id}`, v => parseDispatchResources(s, d, v))
export async function loadDispatchResources(s: DispatchOwner, d: CaseDispatch) {
  const [stocks, locations] = await Promise.all([caseDispatches.stocks(s, d.lines.map(l => l.equipment_id)), locationCatalog()]); assertDispatchOwner(s)
  const data = parseDispatchResources(s, d, { saved_at: new Date().toISOString(), stocks, locations }); saveDispatchLocal(s, `resources:${d.id}`, data); return data
}
