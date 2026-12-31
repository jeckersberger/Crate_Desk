import { captureCountSelection, assertCountSelection, type CountSelectionOwner } from './countEquipment'
import { browserStorage, durableBrowserStorage } from './localBrowserStorage'
import { record } from '../types/equipmentStock'
import { withTabLock } from '../utils/tabLock'
export type FlightcaseOwner = CountSelectionOwner
export const flightcaseOwner = captureCountSelection
export const assertFlightcaseOwner = assertCountSelection
export const flightcaseKey = (scope: FlightcaseOwner, suffix = '') => `flightcase:${scope.server}:${scope.tenantId}:${scope.userId}:${suffix}`
const storageFor = (suffix: string) => /^(pending|accepted|resolution)$/.test(suffix) ? durableBrowserStorage() : browserStorage()
export function readFlightcaseLocal<T>(scope: FlightcaseOwner, suffix: string, parse: (value: unknown) => T): T | null {
  assertFlightcaseOwner(scope)
  const raw = storageFor(suffix).getItem(flightcaseKey(scope, suffix)); if (!raw) return null
  const saved: unknown = JSON.parse(raw)
  if (!record(saved) || saved.owner !== flightcaseKey(scope)) throw new Error('Gespeicherte Flightcase-Daten gehören nicht zu diesem Konto oder Server.')
  return parse(saved.data)
}
export function saveFlightcaseLocal(scope: FlightcaseOwner, suffix: string, data: unknown) {
  assertFlightcaseOwner(scope)
  storageFor(suffix).setItem(flightcaseKey(scope, suffix), JSON.stringify({ owner: flightcaseKey(scope), data }))
}
export function removeFlightcaseLocal(scope: FlightcaseOwner, suffix: string) { assertFlightcaseOwner(scope); storageFor(suffix).removeItem(flightcaseKey(scope, suffix)) }
export async function withFlightcaseLock<T>(scope: FlightcaseOwner, work: () => Promise<T>): Promise<T> {
  assertFlightcaseOwner(scope)
  if (!navigator.locks) throw new Error('Dieser Browser unterstützt keine sichere Flightcase-Warteschlange. Bitte einen aktuellen Browser verwenden.')
  return withTabLock(flightcaseKey(scope, 'write-lock'), async () => { assertFlightcaseOwner(scope); return work() })
}
