import { api } from './api'
import { object } from './equipmentWire'

const SETTINGS = '/api/v1/transport-orders/route-settings'

/** Was der Routendienst unter einer Adresse verstanden hat; ungenau, wenn er nur den Ort kennt. */
export interface RoutePlace { label: string; exact: boolean }
/** Eine Strecke in einer Richtung. */
export interface PlannedRoute { from: RoutePlace; to: RoutePlace; distance_km: number; minutes: number }

function parsePlace(value: unknown): RoutePlace {
  if (!object(value) || typeof value.label !== 'string') throw new Error('Ungültige Serverantwort: Adresse der Route.')
  return { label: value.label, exact: value.exact === true }
}
const amount = (value: unknown) => {
  if (typeof value !== 'number' || !Number.isFinite(value) || value < 0) throw new Error('Ungültige Serverantwort: Route.')
  return value
}
const parseSettings = (value: unknown) => ({ configured: object(value) && value.configured === true })

export const routeApi = {
  settings: async () => parseSettings((await api.get<unknown>(SETTINGS)).data),
  /** Der Dienst prüft den Schlüssel, bevor er ihn verschlüsselt speichert. */
  saveKey: async (key: string) => parseSettings((await api.put<unknown>(SETTINGS, { key: key.trim() })).data),
  removeKey: async () => parseSettings((await api.delete<unknown>(SETTINGS)).data),
  plan: async (from: string, to: string, truck: boolean): Promise<PlannedRoute> => {
    const raw = (await api.post<unknown>('/api/v1/transport-orders/route', { from, to, ...(truck ? { truck } : {}) })).data
    if (!object(raw)) throw new Error('Ungültige Serverantwort: Route.')
    return { from: parsePlace(raw.from), to: parsePlace(raw.to), distance_km: amount(raw.distance_km), minutes: amount(raw.minutes) }
  },
}

/** Öffnet die Strecke in der Karte des Browsers; erst der Klick gibt die Adressen weiter. */
export const mapLink = (from: string, to: string) =>
  `https://www.google.com/maps/dir/?${new URLSearchParams({ api: '1', origin: from, destination: to, travelmode: 'driving' })}`

export interface TripPrice { distance_km: number | null; round_trip: boolean; km_rate_cents: number | null }

/** Abgerechnete Kilometer und Betrag in Cent, gerechnet in Zehntelkilometern wie im Dienst. */
export function tripCharge({ distance_km, round_trip, km_rate_cents }: TripPrice): { km: number; cents: number } | null {
  if (!distance_km || !km_rate_cents) return null
  const tenths = Math.round(distance_km * 10) * (round_trip ? 2 : 1)
  return { km: tenths / 10, cents: Math.floor((tenths * km_rate_cents + 5) / 10) }
}
