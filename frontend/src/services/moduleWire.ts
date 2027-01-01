import axios from 'axios'
import { api } from './api'
import { assertAuthSession, captureAuthSession } from './authSession'
import { object, rawTimestamp, uuid } from './equipmentWire'
import { validCalendarDate } from './projectReads'

// Gemeinsame Prüfung und Seitenlogik für Partnerfirmen, Zumietungen und Abläufe.

const invalid = (what: string) => new Error(`${what}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)

/** Liest einzelne Felder einer Serverantwort und bricht bei fehlenden oder falschen Werten ab. */
export function wireReader(value: unknown, what: string) {
  if (!object(value)) throw invalid(what)
  const check = <T>(key: string, valid: (raw: unknown) => boolean) => { if (!valid(value[key])) throw invalid(what); return value[key] as T }
  return {
    text: (key: string) => check<string>(key, raw => typeof raw === 'string'),
    id: (key: string) => check<string>(key, uuid),
    number: (key: string) => check<number>(key, raw => Number.isSafeInteger(raw)),
    /** Menge mit höchstens drei Nachkommastellen, zum Beispiel 2.5 Stunden. */
    quantity: (key: string) => check<number>(key, raw => typeof raw === 'number' && Number.isSafeInteger(Math.round(raw * 1000)) && Math.abs(raw * 1000 - Math.round(raw * 1000)) < 1e-3),
    flag: (key: string) => check<boolean>(key, raw => typeof raw === 'boolean'),
    /** Kalendertag; leer nur bei Altdaten ohne Zeitraum. */
    day: (key: string) => check<string>(key, raw => raw === '' || validCalendarDate(raw)),
    time: (key: string) => { try { return rawTimestamp(value[key]) } catch { throw invalid(what) } },
    oneOf: <T extends string>(key: string, labels: Record<T, unknown>) => check<T>(key, raw => typeof raw === 'string' && Object.keys(labels).includes(raw)),
    optional: <T>(key: string, read: (key: string) => T): T | null => value[key] == null ? null : read(key),
    /** Fehlende Listen bedeuten im Dienst "keine Einträge". */
    list: <T>(key: string, parse: (raw: unknown) => T): T[] => {
      const raw = value[key] ?? []
      if (!Array.isArray(raw)) throw invalid(what)
      return raw.map(parse)
    },
  }
}

const unwrap = (value: unknown) => object(value) && 'data' in value ? value.data : value
const defaultTransforms = axios.defaults.transformResponse
// Behält die Seitenangaben, die der gemeinsame Client sonst zusammen mit dem Umschlag entfernt.
const keepPage = [
  ...(Array.isArray(defaultTransforms) ? defaultTransforms : defaultTransforms ? [defaultTransforms] : []),
  (value: unknown) => object(value) && !value.error ? { rows: value.data, meta: value.meta } : value,
]

/** Lädt alle Seiten; der Dienst liefert höchstens 100 Einträge je Anfrage und lässt total=0 weg. */
export async function wireList<T extends { id: string }>(url: string, what: string, parse: (raw: unknown) => T, filter: Record<string, string> = {}): Promise<T[]> {
  const session = captureAuthSession()
  const items = new Map<string, T>()
  for (let page = 1; ; page++) {
    const { data } = await api.get<unknown>(url, { params: { ...filter, page, per_page: 100 }, authSession: session, transformResponse: keepPage })
    assertAuthSession(session)
    if (!object(data) || !Array.isArray(data.rows) || !object(data.meta)) throw invalid(what)
    const total = data.meta.total ?? 0
    if (!Number.isSafeInteger(total)) throw invalid(what)
    data.rows.map(parse).forEach(item => items.set(item.id, item))
    if (items.size >= Number(total)) return [...items.values()]
    if (data.rows.length === 0) throw new Error(`${what}: Die Liste wurde während des Ladens geändert. Bitte neu laden.`)
  }
}

export interface WirePage<T> { rows: T[]; total: number }

/** Lädt genau eine Seite einer Liste mit ihrer Gesamtzahl. */
export async function wirePage<T>(url: string, what: string, parse: (raw: unknown) => T, params: Record<string, string | number | boolean | undefined>): Promise<WirePage<T>> {
  const session = captureAuthSession()
  const { data } = await api.get<unknown>(url, { params, authSession: session, transformResponse: keepPage })
  assertAuthSession(session)
  if (!object(data) || !Array.isArray(data.rows ?? []) || !object(data.meta)) throw invalid(what)
  const total = data.meta.total ?? 0
  if (!Number.isSafeInteger(total)) throw invalid(what)
  return { rows: ((data.rows ?? []) as unknown[]).map(parse), total: Number(total) }
}

export async function wireRequest<T>(method: 'get' | 'post' | 'put' | 'patch', url: string, parse: (raw: unknown) => T, data?: object): Promise<T> {
  return parse(unwrap((await api.request<unknown>({ method, url, data })).data))
}

export function wireError(error: unknown): string {
  if (!axios.isAxiosError(error)) return error instanceof Error ? error.message : 'Unbekannter Fehler'
  if (!error.response) return 'Der Server ist nicht erreichbar.'
  if (error.response.status === 403) return 'Dafür fehlt die Berechtigung.'
  const body: unknown = error.response.data
  const message = object(body) && object(body.error) ? body.error.message : undefined
  // 503 nennt den nicht erreichbaren Nachbardienst; andere Serverfehler haben nur technische Texte.
  if (typeof message === 'string' && (error.response.status < 500 || error.response.status === 503)) return message
  return 'Der Server hat die Anfrage nicht verarbeitet. Bitte später erneut versuchen.'
}

/** Fehlercode des Servers, leer ohne Antwort. */
export function errorCode(error: unknown): string {
  const body: unknown = axios.isAxiosError(error) ? error.response?.data : undefined
  return object(body) && object(body.error) && typeof body.error.code === 'string' ? body.error.code : ''
}

/** Der angezeigte Stand ist veraltet und muss neu geladen werden. */
export const isConflict = (error: unknown) => axios.isAxiosError(error) && error.response?.status === 409

const dateTime = new Intl.DateTimeFormat('de-DE', { dateStyle: 'medium', timeStyle: 'short' })
export const formatDateTime = (value: string) => dateTime.format(new Date(value))
