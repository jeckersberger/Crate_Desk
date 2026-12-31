import axios from 'axios'
import { useAuthStore } from '../stores/authStore'
import { api } from './api'
import { ROLES, type Role } from './roles'

export type UserRole = Role

export interface Account {
  id: string
  email: string
  username: string
  first_name: string
  last_name: string
  phone: string
  /** Sprache der Oberfläche; leer, solange nichts gewählt wurde. */
  language: string
  role: UserRole
  created_at: string
}

export interface ManagedUser {
  id: string
  tenant_id: string
  email: string
  first_name: string
  last_name: string
  role: UserRole
  is_active: boolean
  last_login: string | null
  /** Personendaten endgültig entfernt. */
  anonymized_at: string | null
  created_at: string
  updated_at: string
}

export interface InviteUserInput { email: string; first_name: string; last_name: string; role: UserRole }
export interface InviteUserResult { user: ManagedUser; temp_password: string; must_change_pw: boolean }
export interface SignIn { token: string; refreshToken: string; user: { id: string; email: string; name: string; mustChangePassword?: boolean }; language: string }
/** Das Passwort stimmt, es fehlt noch der Code oder die Einrichtung des zweiten Schritts. */
export interface SecondStep { challenge: string; setupRequired: boolean }
export type LoginResult = { signIn: SignIn } | { secondStep: SecondStep }
export interface UserSession { id: string; ip_address: string; user_agent: string; last_activity: string; expires_at: string; created_at: string; current: boolean }
export interface ProfileInput { first_name: string; last_name: string; email: string; phone: string; current_password?: string }

type Row = Record<string, unknown>
const isRow = (value: unknown): value is Row => typeof value === 'object' && value !== null && !Array.isArray(value)
const filled = (value: unknown): value is string => typeof value === 'string' && value.trim() !== ''
const text = (value: unknown): string => typeof value === 'string' ? value : ''
const isUserRole = (value: unknown): value is UserRole => ROLES.some(role => role === value)

export function displayName(person: { first_name?: unknown; last_name?: unknown; email?: unknown }): string {
  return `${text(person.first_name)} ${text(person.last_name)}`.trim() || text(person.email).split('@')[0]
}

function parseAccount(raw: unknown): Account {
  if (!isRow(raw) || !filled(raw.id) || !filled(raw.email) || !isUserRole(raw.role) || !filled(raw.created_at)) throw new Error('Unvollständige Profilantwort.')
  return {
    id: raw.id, email: raw.email, role: raw.role, created_at: raw.created_at,
    username: text(raw.username), first_name: text(raw.first_name), last_name: text(raw.last_name), phone: text(raw.phone), language: text(raw.language),
  }
}

function parseManagedUser(raw: unknown): ManagedUser {
  if (!isRow(raw)) throw new Error('Ungültige Benutzerantwort.')
  if (!filled(raw.id) || !filled(raw.tenant_id) || !filled(raw.email) || !isUserRole(raw.role) || typeof raw.is_active !== 'boolean' ||
      !filled(raw.created_at) || !filled(raw.updated_at)) throw new Error('Unvollständige Benutzerantwort.')
  return {
    id: raw.id, tenant_id: raw.tenant_id, email: raw.email, role: raw.role, is_active: raw.is_active,
    first_name: text(raw.first_name), last_name: text(raw.last_name), last_login: filled(raw.last_login) ? raw.last_login : null,
    anonymized_at: filled(raw.anonymized_at) ? raw.anonymized_at : null,
    created_at: raw.created_at, updated_at: raw.updated_at,
  }
}

function parseSession(raw: unknown): UserSession {
  if (!isRow(raw) || !filled(raw.id) || !filled(raw.last_activity) || !filled(raw.expires_at) || !filled(raw.created_at) || typeof raw.current !== 'boolean') throw new Error('Unvollständige Sitzungsliste.')
  return {
    id: raw.id, last_activity: raw.last_activity, expires_at: raw.expires_at, created_at: raw.created_at, current: raw.current,
    ip_address: text(raw.ip_address), user_agent: text(raw.user_agent),
  }
}

export function parseSignIn(payload: unknown): SignIn {
  const tokens = isRow(payload) ? payload.tokens : undefined
  const user = isRow(payload) ? payload.user : undefined
  if (!isRow(tokens) || !filled(tokens.access_token) || !filled(tokens.refresh_token) || !isRow(user) || !filled(user.id) || typeof user.email !== 'string') {
    throw new Error('Unvollständige Anmeldeantwort. Bitte erneut anmelden.')
  }
  return { token: tokens.access_token, refreshToken: tokens.refresh_token, user: { id: user.id, email: user.email, name: displayName(user), ...(user.must_change_password === true && { mustChangePassword: true }) }, language: text(user.language) }
}

export const authApi = {
  login: async (email: string, password: string, tenantSlug: string): Promise<LoginResult> => {
    const tenant = tenantSlug.trim()
    if (!tenant) throw new Error('Firmenkennung ist erforderlich')
    // two_factor sagt dem Server, dass dieses Programm den zweiten Schritt anbietet.
    const payload: unknown = (await api.post('/api/v1/auth/login', { email, password, tenant_slug: tenant, two_factor: true })).data
    const next = isRow(payload) ? payload.two_factor : undefined
    if (isRow(next) && filled(next.challenge)) return { secondStep: { challenge: next.challenge, setupRequired: next.setup_required === true } }
    return { signIn: parseSignIn(payload) }
  },

  /** Ends the session on the server. The refresh token is the credential, so this also works with an expired access token. */
  logout: async (refreshToken: string): Promise<void> => {
    await axios.post('/api/v1/auth/logout', { refresh_token: refreshToken }, { baseURL: api.defaults.baseURL, timeout: 10_000 })
  },

  me: async (): Promise<Account> => parseAccount((await api.get('/api/v1/auth/me')).data),
  updateProfile: async (input: ProfileInput): Promise<Account> => parseAccount((await api.put('/api/v1/auth/profile', input)).data),
  setLanguage: async (language: string): Promise<Account> => parseAccount((await api.put('/api/v1/auth/profile', { language })).data),
  changePassword: async (oldPassword: string, newPassword: string): Promise<void> => {
    await api.put('/api/v1/auth/password', { old_password: oldPassword, new_password: newPassword })
  },

  sessions: async (): Promise<UserSession[]> => {
    const raw: unknown = (await api.get('/api/v1/auth/sessions')).data
    if (!Array.isArray(raw)) throw new Error('Ungültige Sitzungsliste.')
    return raw.map(parseSession)
  },
  revokeSession: async (id: string): Promise<void> => { await api.delete(`/api/v1/auth/sessions/${encodeURIComponent(id)}`) },
  revokeOtherSessions: async (): Promise<number> => {
    const raw: unknown = (await api.post('/api/v1/auth/sessions/revoke-others')).data
    if (!isRow(raw) || typeof raw.revoked !== 'number') throw new Error('Das Beenden der Sitzungen wurde nicht bestätigt.')
    return raw.revoked
  },

  generateQRToken: async (): Promise<{ qr_token: string; expires_at: string }> => {
    const raw: unknown = (await api.post('/api/v1/auth/qr-generate', {})).data
    if (!isRow(raw) || !filled(raw.token) || !filled(raw.expires_at)) throw new Error('Unvollständige QR-Anmeldeantwort.')
    return { qr_token: raw.token, expires_at: raw.expires_at }
  },
  getQRStatus: async (token: string): Promise<{ status: string; redeemed: boolean }> => {
    const raw: unknown = (await api.get(`/api/v1/auth/qr-status/${encodeURIComponent(token)}`)).data
    if (!isRow(raw) || typeof raw.status !== 'string') throw new Error('Unvollständiger QR-Status.')
    return { status: raw.status, redeemed: raw.redeemed === true }
  },
}

/** Signs out locally in every case and ends the server session where reachable. */
export function signOut(): void {
  const { refreshToken, logout } = useAuthStore.getState()
  logout()
  // An unreachable server cannot keep the user signed in; the session then ends by expiry.
  if (refreshToken) void authApi.logout(refreshToken).catch(() => undefined)
}

const userPath = (id: string) => `/api/v1/users/${encodeURIComponent(id)}`

export const userApi = {
  list: async (): Promise<ManagedUser[]> => {
    const users: ManagedUser[] = []
    for (let page = 1; page <= 100; page += 1) {
      const raw: unknown = (await api.get('/api/v1/users/', { params: { page, per_page: 100 } })).data
      if (!Array.isArray(raw)) throw new Error('Ungültige Benutzerliste.')
      users.push(...raw.map(parseManagedUser))
      if (raw.length < 100) return users
    }
    throw new Error('Die Benutzerliste überschreitet das unterstützte Seitenlimit.')
  },
  invite: async (input: InviteUserInput): Promise<InviteUserResult> => {
    const raw: unknown = (await api.post('/api/v1/users/invite', input)).data
    if (!isRow(raw)) throw new Error('Ungültige Einladungsantwort.')
    if (!filled(raw.temp_password) || typeof raw.must_change_pw !== 'boolean') throw new Error('Das Startpasswort fehlt in der Serverantwort.')
    return { user: parseManagedUser(raw.user), temp_password: raw.temp_password, must_change_pw: raw.must_change_pw }
  },
  updateRole: async (id: string, role: UserRole): Promise<void> => { await api.put(`${userPath(id)}/role`, { role }) },
  deactivate: async (id: string): Promise<void> => { await api.delete(userPath(id)) },
  activate: async (id: string): Promise<void> => { await api.put(`${userPath(id)}/activate`) },
}
