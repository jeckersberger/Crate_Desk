import { assertCountSelection, captureCountSelection, type CountSelectionOwner } from './countEquipment'
import { browserStorage, durableBrowserStorage } from './localBrowserStorage'
import { record } from '../types/equipmentStock'
import { caseCanonical } from '../types/flightcases'
import { withTabLock } from '../utils/tabLock'
export type DispatchOwner = CountSelectionOwner
export const dispatchOwner = captureCountSelection
export const assertDispatchOwner = assertCountSelection
export const dispatchKey = (s: DispatchOwner, slot = '') => `case-dispatch:${s.server}:${s.tenantId}:${s.userId}:${slot}`
const storageFor = (slot: string) => /^(pending$|accepted:|latest$|resolution$|handover:)/.test(slot) ? durableBrowserStorage() : browserStorage()
export function readDispatchLocal<T>(s: DispatchOwner, slot: string, parse: (v: unknown) => T): T | null {
  assertDispatchOwner(s); const raw = storageFor(slot).getItem(dispatchKey(s, slot)); if (raw === null) return null
  const v: unknown = JSON.parse(raw)
  if (!record(v) || v.owner !== dispatchKey(s)) throw new Error('Gespeicherte Case-Ausgabe gehört nicht zu diesem Konto oder Server.')
  return parse(v.data)
}
export function saveDispatchLocal(s: DispatchOwner, slot: string, data: unknown) {
  assertDispatchOwner(s); storageFor(slot).setItem(dispatchKey(s, slot), JSON.stringify({ owner: dispatchKey(s), data }))
}
export function removeDispatchLocal(s: DispatchOwner, slot: string) { assertDispatchOwner(s); storageFor(slot).removeItem(dispatchKey(s, slot)) }
export async function withDispatchLock<T>(s: DispatchOwner, work: () => Promise<T>): Promise<T> {
  assertDispatchOwner(s)
  if (!navigator.locks) throw new Error('Sichere Case-Ausgaben benötigen einen Browser mit Web-Locks-Unterstützung.')
  return withTabLock(dispatchKey(s, 'write-lock'), async () => { assertDispatchOwner(s); return work() })
}
export function dispatchLocalSlots(s: DispatchOwner, prefix: string): string[] {
  assertDispatchOwner(s); const owner = dispatchKey(s), result: string[] = [], storage = browserStorage()
  for (let i = 0; i < storage.length; i++) { const key = storage.key(i); if (key?.startsWith(owner + prefix)) result.push(key.slice(owner.length)) }
  return result
}
export function saveDispatchDraft<T>(s: DispatchOwner, slot: string, expected: T | null, next: T, parse: (v: unknown) => T) {
  return withDispatchLock(s, async () => {
    const current = readDispatchLocal(s, slot, parse)
    if (caseCanonical(current) !== caseCanonical(expected)) throw new Error('Dieser Entwurf wurde in einem anderen Fenster geändert. Neu öffnen und die gespeicherten Eingaben prüfen.')
    parse(next); saveDispatchLocal(s, slot, next); return next
  })
}
