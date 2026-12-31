import { moneyInput, quantityInput } from '../../services/finance'
import { transportApi } from '../../services/transport'
import type { Tour, TourType } from '../../types/transport'
import { berlinClock } from '../../utils/berlinTime'
import type { DraftLine } from './documentDraft'
import { tripText } from './documentLanguage'

export interface BilledTrip { type: TourType; departure_at: string | null; distance_km: number; round_trip: boolean; billed_km: number; km_rate_cents: number }

/** Eine Tour ist nur abrechenbar, wenn Strecke und Preis feststehen und sie nicht storniert ist; das entscheidet der Dienst. */
export const isBilled = (tour: Tour): tour is Tour & BilledTrip => tour.charge_cents !== null && tour.billed_km !== null && tour.distance_km !== null && tour.km_rate_cents !== null

/** Fahrt als Position eines Belegs: gefahrene Kilometer mal Preis je km. */
export const tripLine = (blank: DraftLine, trip: BilledTrip, language: string): DraftLine => ({
  ...blank, section: 'transport', unit: 'km', quantity: quantityInput(trip.billed_km), price: moneyInput(trip.km_rate_cents),
  description: tripText(language, { type: trip.type, date: trip.departure_at ? berlinClock(trip.departure_at).date : '', roundTrip: trip.round_trip, km: trip.distance_km }),
})

/** Alle Touren eines Projekts, früheste zuerst. */
export async function projectTours(projectId: string): Promise<Tour[]> {
  const tours = new Map<string, Tour>()
  for (let page = 1; ; page++) {
    const result = await transportApi.listTours({ project_id: projectId }, page, 100)
    result.items.forEach(tour => tours.set(tour.id, tour))
    if (page * 100 >= result.total || !result.items.length) break
  }
  return [...tours.values()].sort((a, b) => (a.departure_at ?? '').localeCompare(b.departure_at ?? ''))
}
