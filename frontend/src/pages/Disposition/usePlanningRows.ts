import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { categoryApi, equipmentApi, projectApi } from '../../services/api'
import { equipmentAvailability } from '../../services/equipmentAvailability'
import { loadProjectRefs } from '../../services/projects'
import { useAuthStore } from '../../stores/authStore'
import type { Category, Equipment } from '../../types/equipment'
import { useCustomers } from '../Projects/useCustomers'
import { dateKey, type PlanningProject } from './disposition-utils'

export const planningPageSize = 50

export type PlanningRow =
  | { type: 'category'; catId: string; name: string; color?: string; count: number }
  | { type: 'equipment'; eq: Equipment }

/** Eine Seite Equipment mit verbindlichen Belegungen und Projektnamen für die Zeitansichten. */
export function usePlanningRows(startDate: Date, endDate: Date) {
  const session = useAuthStore(state => state.sessionId)
  const [term, setTerm] = useState('')
  const [search, setSearch] = useState('')
  const [page, setPage] = useState(1)
  useEffect(() => {
    const timer = setTimeout(() => { setSearch(term.trim()); setPage(1) }, 300)
    return () => clearTimeout(timer)
  }, [term])
  const from = dateKey(startDate), to = dateKey(endDate)

  const equipmentQuery = useQuery({
    queryKey: ['equipment-list', session, 'planning', page, search],
    queryFn: () => equipmentApi.list({ limit: planningPageSize, offset: (page - 1) * planningPageSize, search }),
    staleTime: 60_000,
  })
  const categoryQuery = useQuery({ queryKey: ['categories', session], queryFn: () => categoryApi.list() as Promise<Category[]>, staleTime: 600_000 })
  const equipment = useMemo(() => equipmentQuery.data?.data ?? [], [equipmentQuery.data])
  const ids = equipment.map(item => item.id)
  const availabilityQuery = useQuery({
    queryKey: ['planning-availability', session, from, to, ids],
    queryFn: () => equipmentAvailability.loadBatch(ids, from, to),
    enabled: ids.length > 0, retry: false, staleTime: 60_000,
  })
  const availability = useMemo(() => ids.length > 0 ? availabilityQuery.data ?? [] : [], [availabilityQuery.data, ids.length])

  // Namen sind Beiwerk: Fehlen sie, zeigt die Ansicht die Projektnummer.
  const calendarQuery = useQuery({ queryKey: ['planning-projects', session, from, to], queryFn: ({ signal }) => projectApi.getCalendar(from, to, signal), staleTime: 60_000 })
  const customers = useCustomers(calendarQuery.data ?? [])
  const booked = [...new Set(availability.flatMap(item => item.bookings.map(booking => booking.project_id)))].sort()
  const missing = calendarQuery.isLoading ? [] : booked.filter(id => !calendarQuery.data?.some(project => project.id === id))
  const missingQuery = useQuery({ queryKey: ['planning-project-names', session, missing], queryFn: () => loadProjectRefs(missing), enabled: missing.length > 0, staleTime: 60_000 })
  const projects = useMemo(() => {
    const names = new Map<string, PlanningProject>()
    for (const ref of Object.values(missingQuery.data ?? {})) names.set(ref.id, { name: ref.name, client: '' })
    for (const event of calendarQuery.data ?? []) names.set(event.id, { name: event.title, client: (event.customer_id && customers[event.customer_id]?.name) || event.customer || '' })
    return names
  }, [calendarQuery.data, customers, missingQuery.data])

  const rows = useMemo(() => {
    const categories = new Map((categoryQuery.data ?? []).map(category => [category.id, category]))
    const groups = new Map<string, Equipment[]>()
    for (const eq of equipment) groups.set(eq.category_id || '', [...(groups.get(eq.category_id || '') ?? []), eq])
    return [...groups].map(([catId, items]) => ({ catId, items, category: categories.get(catId), name: categories.get(catId)?.name || 'Sonstige' }))
      .sort((a, b) => a.name.localeCompare(b.name, 'de'))
      .flatMap(({ catId, items, category, name }): PlanningRow[] => [
        { type: 'category', catId, name, color: category?.color || undefined, count: items.length },
        ...items.map(eq => ({ type: 'equipment' as const, eq })),
      ])
  }, [equipment, categoryQuery.data])

  return {
    term, setTerm, searching: search !== '', page, setPage, total: equipmentQuery.data?.total ?? 0,
    rows, availability, projects,
    isLoading: equipmentQuery.isLoading || ids.length > 0 && availabilityQuery.isFetching,
    error: equipmentQuery.error ?? availabilityQuery.error,
    retry: () => void (equipmentQuery.error ? equipmentQuery.refetch() : availabilityQuery.refetch()),
  }
}
