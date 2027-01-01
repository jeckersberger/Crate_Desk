import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useProjectRefs } from '../../hooks/useProjectRefs'
import { usePermissions } from '../../services/roles'
import { canManageTransport, transportApi, transportError } from '../../services/transport'
import { useAuthStore } from '../../stores/authStore'
import type { Tour } from '../../types/transport'
import { toast } from '../../utils/toasts'

export const useCanManageTransport = () => canManageTransport(useAuthStore(state => state.token))

/** Fahrer bedienen nur ihre eigene Tour; verbindlich prüft das der Dienst. */
export function useCanRunTour(tour: Tour | undefined): boolean {
  const { manage, role } = usePermissions()
  const userId = useAuthStore(state => state.user?.id)
  return manage || (role === 'user' && !!userId && tour?.driver_user_id === userId)
}

export const useVehicles = () => useQuery({ queryKey: ['transport', 'vehicles'], queryFn: ({ signal }) => transportApi.listVehicles(signal) })
export const useDrivers = () => useQuery({ queryKey: ['transport', 'drivers'], queryFn: ({ signal }) => transportApi.listDrivers(signal) })

/** Löst die Verweise der Touren in Namen auf. */
export function useTourNames(tours: Tour[]) {
  const vehicles = useVehicles(), drivers = useDrivers(), projects = useProjectRefs(tours.map(tour => tour.project_id))
  const name = (id: string | null, query: { data?: { id: string; name: string }[]; isLoading: boolean }) => {
    if (!id) return '–'
    return query.data?.find(entry => entry.id === id)?.name ?? (query.isLoading ? 'Wird geladen…' : 'Name nicht verfügbar')
  }
  return {
    isLoading: vehicles.isLoading || drivers.isLoading || projects.isLoading,
    vehicle: (tour: Tour) => name(tour.vehicle_id, vehicles),
    driver: (tour: Tour) => name(tour.driver_id, drivers),
    project: (tour: Tour) => name(tour.project_id, { data: Object.values(projects.data ?? {}), isLoading: projects.isFetching }),
  }
}

/** Führt eine Änderung aus, meldet erst die bestätigte Antwort und lädt danach alle Transportdaten neu. */
export function useTransportMutation<Input = void, Result = unknown>(
  mutationFn: (input: Input) => Promise<Result>,
  message: string | ((result: Result) => string),
  onSuccess?: (result: Result) => void,
) {
  const client = useQueryClient()
  return useMutation<Result, unknown, Input>({
    mutationFn,
    onSuccess: async result => {
      const text = typeof message === 'string' ? message : message(result)
      if (text) toast.success(text)
      onSuccess?.(result)
      await client.invalidateQueries({ queryKey: ['transport'] })
    },
    onError: error => {
      toast.error('Nicht gespeichert', transportError(error))
      // Bei einem Konflikt oder einer verlorenen Antwort ist der angezeigte Stand womöglich veraltet.
      void client.invalidateQueries({ queryKey: ['transport'] })
    },
  })
}
