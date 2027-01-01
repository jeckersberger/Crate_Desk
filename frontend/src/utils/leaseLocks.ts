/**
 * Ersatz für navigator.locks, das Browser nur über HTTPS anbieten. Innerhalb eines Fensters gilt die Reihenfolge der
 * Anfragen, zwischen Fenstern ein befristeter Eintrag im gemeinsamen Speicher. Das ist schwächer als das Original:
 * Greifen zwei Fenster in derselben Millisekunde zu, können beide drankommen. Doppelte Buchungen verhindert auch dann
 * der Server über die Vorgangsnummer.
 */
const LEASE_MS = 10_000
const RENEW_MS = 2_000
const SETTLE_MS = 60
const RETRY_MS = 100
const PREFIX = 'cratedesk_lock:'

interface Lease { owner: string; until: number }
interface HeldLock { name: string; mode: 'exclusive' }
type Work<T> = (lock: HeldLock | null) => Promise<T> | T
type Options = { ifAvailable?: boolean }

const wait = (ms: number) => new Promise(resolve => setTimeout(resolve, ms))

export function createLeaseLocks(storage: () => Storage) {
  const owner = crypto.randomUUID()
  /** Je Name die Fortsetzungen der wartenden Anfragen; vorhanden, solange dieses Fenster die Sperre nutzt. */
  const queues = new Map<string, (() => void)[]>()

  function read(name: string): Lease | null {
    try {
      const lease = JSON.parse(storage().getItem(PREFIX + name) ?? 'null') as Partial<Lease> | null
      return lease && typeof lease.owner === 'string' && typeof lease.until === 'number' ? { owner: lease.owner, until: lease.until } : null
    } catch { return null }
  }
  // Ohne Speicher gilt die Sperre nur in diesem Fenster; dort gibt es auch keine gemeinsamen Entwürfe.
  function write(name: string, until: number) { try { storage().setItem(PREFIX + name, JSON.stringify({ owner, until })); return true } catch { return false } }
  /** Der abgelaufene Eintrag bleibt stehen: Wer zuletzt dran war, braucht beim nächsten Mal nicht zu warten. */
  function release(name: string) { if (read(name)?.owner === owner) write(name, 0) }

  async function lease(name: string): Promise<boolean> {
    const last = read(name)
    if (last && last.owner !== owner && last.until > Date.now()) return false
    if (!write(name, Date.now() + LEASE_MS) || last?.owner === owner) return true
    await wait(SETTLE_MS)
    return read(name)?.owner === owner
  }

  async function request<T>(name: string, first: Options | Work<T>, second?: Work<T>): Promise<T> {
    const options = typeof first === 'function' ? {} : first, work = typeof first === 'function' ? first : second!
    const waiting = queues.get(name)
    if (waiting && options.ifAvailable) return work(null)
    if (waiting) await new Promise<void>(next => waiting.push(next))
    else queues.set(name, [])
    let renewal: ReturnType<typeof setInterval> | undefined
    try {
      while (!await lease(name)) {
        if (options.ifAvailable) return await work(null)
        await wait(RETRY_MS)
      }
      renewal = setInterval(() => write(name, Date.now() + LEASE_MS), RENEW_MS)
      return await work({ name, mode: 'exclusive' })
    } finally {
      clearInterval(renewal)
      release(name)
      const next = queues.get(name)?.shift()
      if (next) next()
      else queues.delete(name)
    }
  }

  return { request, releaseAll: () => queues.forEach((_, name) => release(name)) }
}
