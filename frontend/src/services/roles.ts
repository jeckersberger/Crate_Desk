import { useAuthStore } from '../stores/authStore'

export const ROLES = ['admin', 'manager', 'user', 'viewer'] as const
export type Role = typeof ROLES[number]

export const ROLE_LABELS: Record<Role, string> = {
  admin: 'Administrator', manager: 'Manager', user: 'Mitarbeiter', viewer: 'Nur Ansicht',
}

/**
 * Role claim of the signed-in user. It only decides which controls are shown;
 * every service checks the signed token again.
 */
export function roleFromToken(token: string | null): Role | null {
  try {
    const payload = (token || '').split('.')[1].replace(/-/g, '+').replace(/_/g, '/')
    const claims: unknown = JSON.parse(atob(payload))
    const role = claims && typeof claims === 'object' && 'role' in claims ? claims.role : null
    return ROLES.find(known => known === role) ?? null
  } catch {
    return null
  }
}

export interface Permissions { role: Role | null; admin: boolean; manage: boolean; write: boolean }

export function permissionsFor(role: Role | null): Permissions {
  const admin = role === 'admin'
  const manage = admin || role === 'manager'
  return { role, admin, manage, write: manage || role === 'user' }
}

export function usePermissions(): Permissions {
  return permissionsFor(roleFromToken(useAuthStore(state => state.token)))
}
