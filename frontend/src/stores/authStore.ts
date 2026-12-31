import { create } from 'zustand'
import { createJSONStorage, persist } from 'zustand/middleware'
import { browserStorage } from '../services/localBrowserStorage'

interface User {
  id?: string
  email: string
  name: string
  /** Signed in with a start password that has to be replaced first. */
  mustChangePassword?: boolean
}

interface AuthStore {
  // Runtime generation distinguishes logout/login even into the same account.
  sessionId: string
  token: string | null
  refreshToken: string | null
  user: User | null
  tenantId: string | null
  isAuthenticated: boolean
  login: (token: string, refreshToken: string, user: User) => void
  logout: () => void
  setUser: (user: User) => void
  setToken: (token: string) => void
  setRefreshToken: (refreshToken: string) => void
  setTenantId: (tenantId: string) => void
  rotateTokens: (sessionId: string, token: string | null, refreshToken: string | null, nextToken: string, nextRefreshToken: string) => boolean
  logoutSession: (sessionId: string, token: string | null, refreshToken: string | null) => boolean
}

type InitialAuthState = Pick<AuthStore, 'token' | 'refreshToken' | 'user' | 'tenantId' | 'isAuthenticated'> | null

function decodeJWT(token: string): Record<string, unknown> {
  try {
    return JSON.parse(atob(token.split('.')[1]))
  } catch {
    return {}
  }
}

function readLocalBootstrapAuth(): InitialAuthState {
  try {
    if (import.meta.env.VITE_ALLOW_LOCAL_AUTH_BOOTSTRAP !== 'true') return null

    const isLocalHost = window.location.hostname === 'localhost' || window.location.hostname === '127.0.0.1'
    if (!isLocalHost || !window.location.hash.startsWith('#cratedesk-auth=')) return null

    const encoded = window.location.hash.slice('#cratedesk-auth='.length)
    const payload = JSON.parse(atob(decodeURIComponent(encoded)))
    if (!payload || typeof payload !== 'object') return null
    if (typeof payload.token !== 'string' || typeof payload.refreshToken !== 'string') return null
    if (!payload.user || typeof payload.user !== 'object' || typeof payload.user.email !== 'string') return null

    const tokenPayload = decodeJWT(payload.token)
    window.history.replaceState(null, document.title, `${window.location.pathname}${window.location.search}`)

    return {
      token: payload.token,
      refreshToken: payload.refreshToken,
      user: {
        id: typeof payload.user.id === 'string' ? payload.user.id : undefined,
        email: payload.user.email,
        name: typeof payload.user.name === 'string' ? payload.user.name : payload.user.email,
      },
      tenantId: (tokenPayload.tenant_id as string) || null,
      isAuthenticated: true,
    }
  } catch {
    return null
  }
}

export const useAuthStore = create<AuthStore>()(
  persist(
    (set, get) => ({
      ...(() => {
        const bootstrapped = readLocalBootstrapAuth()
        if (bootstrapped) return bootstrapped
        return {
          token: null,
          refreshToken: null,
          user: null,
          tenantId: null,
          isAuthenticated: false,
        }
      })(),
      sessionId: crypto.randomUUID(),

      login: (token: string, refreshToken: string, user: User) => {
        const payload = decodeJWT(token)
        const tenantId = (payload.tenant_id as string) || null
        set({
          sessionId: crypto.randomUUID(),
          token,
          refreshToken,
          user,
          tenantId,
          isAuthenticated: true,
        })
      },

      logout: () =>
        set({
          sessionId: crypto.randomUUID(),
          token: null,
          refreshToken: null,
          user: null,
          tenantId: null,
          isAuthenticated: false,
        }),

      setUser: (user: User) =>
        set(state => ({ user, sessionId: state.user?.id === user.id ? state.sessionId : crypto.randomUUID() })),

      setToken: (token: string) =>
        set({ token }),

      setRefreshToken: (refreshToken: string) =>
        set({ refreshToken }),

      setTenantId: (tenantId: string) =>
        set(state => ({ tenantId, sessionId: state.tenantId === tenantId ? state.sessionId : crypto.randomUUID() })),

      rotateTokens: (sessionId, token, refreshToken, nextToken, nextRefreshToken) => {
        const current = get()
        if (current.sessionId !== sessionId || current.token !== token || current.refreshToken !== refreshToken) return false
        set({ token: nextToken, refreshToken: nextRefreshToken })
        return true
      },
      logoutSession: (sessionId, token, refreshToken) => {
        const current = get()
        if (current.sessionId !== sessionId || current.token !== token || current.refreshToken !== refreshToken) return false
        current.logout()
        return true
      },
    }),
    {
      name: 'auth-storage',
      storage: createJSONStorage(browserStorage),
      partialize: (state) => ({
        token: state.token,
        refreshToken: state.refreshToken,
        user: state.user,
        tenantId: state.tenantId,
        isAuthenticated: state.isAuthenticated,
      }),
    }
  )
)
