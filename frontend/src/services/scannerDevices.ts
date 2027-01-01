import { api } from './api'
import { listOf } from './finance'
import { wireReader, wireRequest } from './moduleWire'

export interface ScannerDevice {
  id: string; deviceId: string; name: string; type: string; ringing: boolean; lastSeen: string | null
  /** Leer bei sehr alten App-Versionen; diese kennen auch das angestoßene Update nicht. */
  appVersion: string; appVersionCode: number; updatePending: boolean
}
export interface PublishedApp { version: string; versionCode: number; file: string }

const BASE = '/api/v1/scanner/devices'

function parseDevice(raw: unknown): ScannerDevice {
  const read = wireReader(raw, 'Scanner-Geräte')
  const deviceId = read.text('device_id')
  return {
    id: read.id('id'), deviceId, name: read.text('device_name').trim() || deviceId, type: read.text('device_type').trim() || 'Scanner',
    ringing: read.flag('ring_requested'), lastSeen: read.optional('last_seen', read.time),
    appVersion: read.optional('app_version', read.text) ?? '', appVersionCode: read.optional('app_version_code', read.number) ?? 0,
    updatePending: read.optional('update_pending', read.flag) ?? false,
  }
}

export const scannerDevices = {
  list: () => wireRequest('get', BASE, listOf(parseDevice, 'Scanner-Geräte')),
  /** Merkt das Klingeln vor; das Gerät holt es bei der nächsten Abfrage ab und bestätigt es. */
  ring: async (id: string): Promise<void> => { await api.post(`${BASE}/${id}/ring`) },
  /** Merkt das Update für alle veralteten Geräte oder nur für eines vor und liefert die Anzahl. */
  requestUpdate: (versionCode: number, id?: string) =>
    wireRequest('post', `${BASE}/update`, raw => wireReader(raw, 'Scanner-Update').number('devices'), { version_code: versionCode, ...(id ? { id } : {}) }),
}

/** App-Version, die auf diesem Server bereitliegt (scripts/publish-scanner.sh); null, wenn es keine gibt. */
export async function publishedApp(): Promise<PublishedApp | null> {
  const answer = await fetch('/scanner-app/latest.json', { cache: 'no-store', credentials: 'omit' })
  if (answer.status === 404 || (answer.ok && !answer.headers.get('content-type')?.includes('json'))) return null
  if (!answer.ok) throw new Error('Die bereitgestellte App-Version konnte nicht gelesen werden.')
  const read = wireReader(await answer.json(), 'Scanner-App')
  const file = read.text('file')
  if (!/^[\w-][\w.-]*\.apk$/.test(file)) throw new Error('Die bereitgestellte App-Version konnte nicht gelesen werden.')
  return { version: read.text('version'), versionCode: read.number('version_code'), file }
}
