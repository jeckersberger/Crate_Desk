// Keep an uncertain write immutable until the server acknowledges it. Storage
// and transport are injected so retry behavior can be checked without a browser.
export interface PendingRentalWrite {
  operationId: string
  method: 'POST' | 'PATCH' | 'DELETE'
  url: string
  body: Record<string, unknown>
  uncertain?: boolean
}

export interface RentalWriteStore {
  getItem(key: string): string | null
  setItem(key: string, value: string): void
  removeItem(key: string): void
}

export class RentalOperationQueue {
  constructor(
    private readonly storage: RentalWriteStore,
    private readonly key: string,
    private readonly createId: () => string,
  ) {}

  pending(): PendingRentalWrite | null {
    const raw = this.storage.getItem(this.key)
    if (raw === null) return null
    const data: unknown = JSON.parse(raw)
    if (!data || typeof data !== 'object' || !('operationId' in data) ||
        typeof data.operationId !== 'string' || !('url' in data) || typeof data.url !== 'string' ||
        !('method' in data) || (data.method !== 'POST' && data.method !== 'PATCH' && data.method !== 'DELETE') ||
        !('body' in data) || !data.body || typeof data.body !== 'object' || Array.isArray(data.body)) {
      throw new Error('Die gespeicherte Buchung ist ungültig. Bitte den Support verständigen.')
    }
    return { operationId: data.operationId, method: data.method, url: data.url, body: data.body as Record<string, unknown>,
      uncertain: !('uncertain' in data) || data.uncertain !== false }
  }

  prepare(method: PendingRentalWrite['method'], url: string, body: Record<string, unknown>): PendingRentalWrite {
    const pending = this.pending()
    if (pending) {
      throw new Error('Eine Buchung ist noch unbestätigt. Bitte zuerst diese Buchung erneut senden.')
    }
    const next = { operationId: this.createId(), method, url, body, uncertain: false }
    this.storage.setItem(this.key, JSON.stringify(next))
    return next
  }

  settle(operationId: string): void {
    if (this.pending()?.operationId === operationId) this.storage.removeItem(this.key)
  }

  markUncertain(operationId: string): void {
    const pending = this.pending()
    if (pending?.operationId === operationId) this.storage.setItem(this.key, JSON.stringify({ ...pending, uncertain: true }))
  }
}

export function isDefinitiveRejection(status: number | undefined): boolean {
  return status !== undefined && status >= 400 && status < 500 && status !== 408 && status !== 429
}

// Scanner uses UUIDv5(request key, item index), then UUIDv5(OID, tenant:key).
// Match the returned event to this operation, including after a lost response.
export async function rentalUuidV5(namespace: string, name: string): Promise<string> {
    if (!/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(namespace)) throw new Error('Ungültige Buchungskennung.')
    const compact = namespace.replace(/-/g, '')
    const source = new Uint8Array(16 + new TextEncoder().encode(name).length)
    for (let index = 0; index < 16; index++) source[index] = parseInt(compact.slice(index * 2, index * 2 + 2), 16)
    source.set(new TextEncoder().encode(name), 16)
    const hash = new Uint8Array(await crypto.subtle.digest('SHA-1', source)).slice(0, 16)
    hash[6] = (hash[6] & 0x0f) | 0x50
    hash[8] = (hash[8] & 0x3f) | 0x80
    const hex = Array.from(hash, byte => byte.toString(16).padStart(2, '0')).join('')
    return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-')
}

export async function scannerOperationId(tenantId: string, operationId: string): Promise<string> {
  const itemId = await rentalUuidV5(operationId, 'item:0')
  return rentalUuidV5('6ba7b812-9dad-11d1-80b4-00c04fd430c8', tenantId.toLowerCase() + ':' + itemId)
}
