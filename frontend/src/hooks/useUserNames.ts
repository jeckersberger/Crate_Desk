import { useQuery } from '@tanstack/react-query'
import { displayName, userApi } from '../services/auth'

/** Namen der Benutzer für Protokollansichten; nur Administratoren und Manager dürfen die Liste lesen. */
export function useUserNames(enabled = true) {
  const query = useQuery({ queryKey: ['users'], queryFn: userApi.list, enabled, staleTime: 5 * 60_000 })
  const names = new Map((query.data ?? []).map(user => [user.id, displayName(user)]))
  return {
    users: query.data ?? [],
    nameOf: (id: string | null) => id ? names.get(id) ?? (query.isPending ? '…' : 'Unbekannter Benutzer') : 'System',
  }
}
