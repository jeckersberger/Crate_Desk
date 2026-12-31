import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { moneyInput, parseMoney } from '../../services/finance'
import { routeApi, tripCharge } from '../../services/route'
import type { TourPricing, Vehicle } from '../../types/transport'
import { useCanManageTransport } from './useTransport'

const kmInput = (km: number) => km.toLocaleString('de-DE', { maximumFractionDigits: 1, useGrouping: false })

export const blankPricing: TourPricing = { distance_km: null, round_trip: true, route_minutes: null, km_rate_cents: null, billable: true }

interface TripEnds { from: string; to: string; vehicle?: Vehicle; initial?: TourPricing }

/**
 * Strecke und Preis einer Fahrt. Solange niemand Kilometer oder Preis selbst einträgt,
 * kommen sie aus dem Routendienst und vom Fahrzeug.
 */
export function useTripPrice({ from, to, vehicle, initial = blankPricing }: TripEnds) {
  // null: Vorschlag verwenden
  const [typed, setTyped] = useState({
    km: initial.distance_km === null ? null : kmInput(initial.distance_km),
    rate: initial.km_rate_cents === null ? null : moneyInput(initial.km_rate_cents),
  })
  const [minutes, setMinutes] = useState(initial.route_minutes)
  const [roundTrip, setRoundTrip] = useState(initial.round_trip)
  const [billable, setBillable] = useState(initial.billable)
  const canPlan = useCanManageTransport()
  const settings = useQuery({ queryKey: ['transport', 'route-settings'], queryFn: routeApi.settings, enabled: canPlan, staleTime: 60_000, retry: false })

  // Erst nach einer Pause fragen, damit nicht jede Taste eine Anfrage auslöst.
  const truck = vehicle?.type === 'truck'
  const wanted = JSON.stringify([from.trim(), to.trim(), truck])
  const [asked, setAsked] = useState('')
  useEffect(() => { const timer = setTimeout(() => setAsked(wanted), 900); return () => clearTimeout(timer) }, [wanted])
  const complete = from.trim().length >= 3 && to.trim().length >= 3
  const planning = settings.data?.configured === true && typed.km === null && complete
  const route = useQuery({
    queryKey: ['route-plan', wanted], queryFn: () => routeApi.plan(from.trim(), to.trim(), truck),
    enabled: planning && asked === wanted, staleTime: Infinity, retry: false, refetchOnWindowFocus: false,
  })
  const planned = planning ? route.data : undefined

  const km = typed.km ?? (planned ? kmInput(planned.distance_km) : '')
  const rate = typed.rate ?? (vehicle?.km_rate_cents != null ? moneyInput(vehicle.km_rate_cents) : '')
  const distance = km.trim() ? Number(km.trim().replace(',', '.')) : null
  const cents = rate.trim() ? parseMoney(rate) : null
  const kmProblem = distance !== null && (!/^\d{1,5}([.,]\d)?$/.test(km.trim()) || distance > 20_000) ? 'Bitte Kilometer bis 20.000 mit höchstens einer Nachkommastelle eingeben.' : ''
  const rateProblem = rate.trim() && (cents === null || cents < 0 || cents > 100_000) ? 'Bitte einen Preis bis 1.000 € eingeben, zum Beispiel 0,85.' : ''
  const pricing: TourPricing = {
    distance_km: kmProblem ? null : distance, round_trip: roundTrip, km_rate_cents: rateProblem ? null : cents, billable,
    route_minutes: distance === null ? null : planned?.minutes ?? minutes,
  }
  return {
    configured: settings.data?.configured === true, complete, planned, km, rate, roundTrip, billable, kmProblem, rateProblem, pricing,
    planningNow: planning && (asked !== wanted || route.isFetching), planError: planning && !route.isFetching ? route.error : null,
    charge: tripCharge(pricing),
    setKm: (value: string) => { setTyped(current => ({ ...current, km: value })); setMinutes(null) },
    /** Strecke wieder vom Routendienst holen, etwa nach einer neuen Adresse. */
    replan: () => { setTyped(current => ({ ...current, km: null })); setMinutes(null); if (route.error) void route.refetch() },
    /** Eine berechnete Strecke gilt nur für ihre Adressen; selbst eingetragene Kilometer bleiben. */
    addressChanged: () => { if (minutes !== null) { setTyped(current => ({ ...current, km: null })); setMinutes(null) } },
    setRate: (value: string) => setTyped(current => ({ ...current, rate: value })),
    /** Der Preis folgt dem Fahrzeug, solange er nicht von Hand geändert wurde. */
    vehicleChanged: () => setTyped(current => ({ ...current, rate: vehicle?.km_rate_cents != null && current.rate === moneyInput(vehicle.km_rate_cents) ? null : current.rate || null })),
    setRoundTrip, setBillable,
  }
}
export type TripPriceForm = ReturnType<typeof useTripPrice>
