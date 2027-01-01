import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useProjectRefs } from '../../hooks/useProjectRefs'
import { crewApi } from '../../services/crew'
import { timeApi } from '../../services/timeTracking'
import { toast } from '../../utils/toasts'

/** Laufende Zeit einer Person. Sie liegt nur auf dem Server und wird deshalb regelmäßig neu geladen. */
export const useActiveTime = (memberId: string) => useQuery({
  queryKey: ['time', 'active', memberId], queryFn: () => timeApi.active(memberId), staleTime: 0, refetchInterval: 60_000,
})

/** Das Crew-Mitglied des angemeldeten Kontos; null, wenn keines verknüpft ist. */
export const useOwnMember = () => useQuery({ queryKey: ['crew', 'me'], queryFn: crewApi.me })

export const useMembers = (enabled = true) => useQuery({ queryKey: ['crew', 'members'], queryFn: crewApi.listMembers, enabled })

/** Führt eine Änderung aus und lädt danach alle Zeiten neu, auch nach einem Fehler. */
export function useTimeMutation<Input = void>(mutationFn: (input: Input) => Promise<unknown>, message: string, onDone?: () => void) {
  const client = useQueryClient()
  return useMutation<unknown, Error, Input>({
    mutationFn,
    onSuccess: () => { toast.success(message); onDone?.() },
    onSettled: () => client.invalidateQueries({ queryKey: ['time'] }),
  })
}

/** Aktuelle Uhrzeit, jede Sekunde neu, solange etwas läuft. */
export function useNow(running: boolean): number {
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => {
    if (!running) return
    setNow(Date.now())
    const timer = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(timer)
  }, [running])
  return now
}

/** Der Crew-Dienst kennt nur Projektkennungen; die Namen kommen aus dem Projektdienst. */
export function useProjectNames(ids: (string | null)[]) {
  const query = useProjectRefs(ids)
  return (id: string | null) => id ? query.data?.[id]?.name ?? (query.isFetching ? 'Projekt wird geladen…' : 'Projekt nicht verfügbar') : 'Ohne Projekt'
}
