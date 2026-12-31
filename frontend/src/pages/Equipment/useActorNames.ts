import { useUserNames } from '../../hooks/useUserNames'
import { displayName } from '../../services/auth'
import { usePermissions } from '../../services/roles'
import { useAuthStore } from '../../stores/authStore'

/** Namen zu Benutzerkennungen, auch für Rollen, die die Benutzerliste nicht lesen dürfen. */
export function useActorNames(): (id: string | null) => string {
  const { users } = useUserNames(usePermissions().manage)
  const own = useAuthStore(state => state.user)
  return id => {
    if (!id) return 'Unbekannt'
    const user = users.find(item => item.id === id)
    return user ? displayName(user) : own?.id === id && own.name ? own.name : `Benutzer ${id.slice(0, 8)}`
  }
}
