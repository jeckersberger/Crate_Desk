import { keepPreviousData, useMutation, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { listActiveCrew, loadEquipment, maintenanceApi } from '../../services/maintenance'
import { wireError } from '../../services/moduleWire'
import type { EquipmentLock } from '../../types/maintenance'
import { toast } from '../../utils/toasts'

// Der Dienst erzeugt Aufgaben auch im Hintergrund; ältere Stände werden beim Öffnen neu geladen.
const staleTime = 30_000

export const useDashboard = () => useQuery({ queryKey: ['maintenance', 'dashboard'], queryFn: maintenanceApi.getDashboard, staleTime })
export const useOpenTasks = () => useQuery({ queryKey: ['maintenance', 'open-tasks'], queryFn: maintenanceApi.listOpenTasks, staleTime })
export const usePlans = () => useQuery({ queryKey: ['maintenance', 'plans'], queryFn: maintenanceApi.listPlans, staleTime })
export const useLimits = () => useQuery({ queryKey: ['maintenance', 'limits'], queryFn: maintenanceApi.getLimits })
export const useCrew = () => useQuery({ queryKey: ['maintenance', 'crew'], queryFn: listActiveCrew })

/** Löst Gerätekennungen in Namen und Stückzahl auf. */
export function useEquipment(ids: string[]) {
  const wanted = [...new Set(ids)].sort()
  const query = useQuery({
    queryKey: ['maintenance', 'equipment', wanted], queryFn: () => loadEquipment(wanted), enabled: wanted.length > 0,
    staleTime, placeholderData: keepPreviousData,
  })
  return {
    find: (id: string) => query.data?.[id],
    name: (id: string) => query.data?.[id]?.name ?? (query.isFetching ? 'Wird geladen…' : 'Name nicht verfügbar'),
  }
}

/** Verleihsperren ändern auch die Verfügbarkeit im Bestand. */
export const refreshMaintenance = (client: QueryClient) =>
  Promise.all([['maintenance'], ['badge-counts'], ['reports-maintenance-dashboard'], ['equipment'], ['equipment-stock'], ['equipment-list']].map(queryKey => client.invalidateQueries({ queryKey })))

/** Führt eine Änderung aus, meldet erst die bestätigte Antwort und lädt danach alle Wartungsdaten neu. */
export function useSave<Input, Result>(save: (input: Input) => Promise<Result>, message: string | ((result: Result) => string | undefined), onSaved?: (result: Result) => void) {
  const client = useQueryClient()
  return useMutation<Result, unknown, Input>({
    mutationFn: save,
    onSuccess: result => {
      const text = typeof message === 'string' ? message : message(result)
      if (text) toast.success(text)
      onSaved?.(result)
    },
    onError: error => { toast.error('Nicht gespeichert', wireError(error)) },
    // Auch nach einem Fehler neu laden: Vielleicht hat jemand anderes den Eintrag geändert.
    onSettled: () => refreshMaintenance(client),
  })
}

export const useReleaseHold = () => useSave((lock: EquipmentLock) => maintenanceApi.releaseHold(lock), 'Verleihsperre aufgehoben')
