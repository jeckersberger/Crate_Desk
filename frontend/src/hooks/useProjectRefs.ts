import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { loadProjectRefs } from '../services/projects'
import { useAuthStore } from '../stores/authStore'

/** Lädt genau die genannten Projekte; gelöschte fehlen im Ergebnis. */
export function useProjectRefs(ids: (string | null | undefined)[]) {
  const session = useAuthStore(state => state.sessionId)
  const wanted = [...new Set(ids)].filter((id): id is string => !!id).sort()
  return useQuery({
    queryKey: ['project-refs', session, wanted], queryFn: () => loadProjectRefs(wanted), enabled: wanted.length > 0, placeholderData: keepPreviousData,
  })
}
