// Browser gleichen den gemeinsamen Speicher zwischen Fenstern leicht verzögert ab.
const STORAGE_SETTLE_MS = 200
const BUSY = Symbol('busy')

/**
 * Führt work aus, während kein anderes Fenster dieselbe Sperre hält. Musste das Fenster warten,
 * bekommt es erst nach einer kurzen Pause die Reihe, damit es den Stand des Vorgängers liest.
 */
export async function withTabLock<T>(name: string, work: () => Promise<T>): Promise<T> {
  const first: T | typeof BUSY = await navigator.locks.request(name, { ifAvailable: true }, async lock => lock ? work() : BUSY)
  if (first !== BUSY) return first as T
  return navigator.locks.request(name, async () => {
    await new Promise(resolve => setTimeout(resolve, STORAGE_SETTLE_MS))
    return work()
  }) as Promise<T>
}
