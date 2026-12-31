import { assertCountOriginalScope, countStorageKey } from './stockCounts'
import { captureAuthSession, assertAuthSession } from './authSession'
import { browserStorage } from './localBrowserStorage'
import { parseCountDetail, type CountDetail } from '../types/stockCounts'
import { record } from '../types/equipmentStock'
import { uuid, type StockLocation } from './locationStock'
export interface CountWorkingCopy { saved_at: string; detail: CountDetail; locations: StockLocation[] }
function parse(v: unknown, id: string): CountWorkingCopy {
  const scope = captureAuthSession()
  if (!record(v) || v.owner_key !== countStorageKey('working') || !scope.tenantId || typeof v.saved_at !== 'string' || !Number.isFinite(Date.parse(v.saved_at)) || !Array.isArray(v.locations)) throw new Error('Gespeicherte Arbeitskopie ist beschädigt.')
  const detail = parseCountDetail(v.detail, scope.tenantId)
  if (detail.check.id !== id) throw new Error('Arbeitskopie gehört zu einer anderen Inventur.')
  assertCountOriginalScope(detail)
  const locations = v.locations.map(l => { if (!record(l) || !uuid(l.id) || l.tenant_id !== scope.tenantId || typeof l.code !== 'string' || !l.code.trim() || typeof l.is_active !== 'boolean') throw new Error('Ungültige Lagerorte in der Arbeitskopie.'); return l as unknown as StockLocation })
  if (new Set(locations.map(l => l.id)).size !== locations.length) throw new Error('Doppelte Lagerorte in der Arbeitskopie.')
  return { saved_at: v.saved_at, detail, locations }
}
export const countWorkingCopy = {
  list(): { copies: CountWorkingCopy[]; invalid: number } { const prefix = countStorageKey('working:'), copies: CountWorkingCopy[] = [], storage = browserStorage(); let invalid = 0; for (let i = 0; i < storage.length; i++) { const key = storage.key(i); if (!key?.startsWith(prefix)) continue; try { const id = key.slice(prefix.length); if (!uuid(id)) throw new Error('invalid'); copies.push(parse(JSON.parse(storage.getItem(key) || 'null'), id)) } catch { invalid++ } } return { copies: copies.sort((a, b) => Date.parse(b.saved_at) - Date.parse(a.saved_at)), invalid } },
  read(id: string): CountWorkingCopy | null { if (!id) return null; const raw = browserStorage().getItem(countStorageKey(`working:${id}`)); return raw ? parse(JSON.parse(raw), id) : null },
  save(detail: CountDetail, locations: StockLocation[]) { const scope = captureAuthSession(); const value = parse({ owner_key: countStorageKey('working'), saved_at: new Date().toISOString(), detail, locations }, detail.check.id); assertAuthSession(scope); browserStorage().setItem(countStorageKey(`working:${detail.check.id}`), JSON.stringify({ ...value, owner_key: countStorageKey('working') })); return value },
}
