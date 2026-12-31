import axios, { type AxiosInstance } from 'axios'
import { useAuthStore } from '../stores/authStore'

export interface AuthSession {
  sessionId: string
  tenantId: string | null
  userId: string | null
}

declare module 'axios' {
  interface AxiosRequestConfig {
    authSession?: AuthSession
    sessionToken?: string | null
    sessionRetry?: boolean
  }
}

export function captureAuthSession(): AuthSession {
  const state = useAuthStore.getState()
  return { sessionId: state.sessionId, tenantId: state.tenantId, userId: state.user?.id || null }
}

export function assertAuthSession(expected: AuthSession): void {
  const actual = captureAuthSession()
  if (actual.sessionId !== expected.sessionId || actual.tenantId !== expected.tenantId || actual.userId !== expected.userId) {
    throw new Error('Die Sitzung wurde gewechselt. Bitte die Aktion im ursprünglichen Konto erneut prüfen.')
  }
}

export function installSessionAuthentication(api: AxiosInstance): void {
  const refreshes = new Map<string, Promise<void>>()

  // All request interceptors must stay synchronous so capture occurs in the
  // caller's session, before a login/logout in the next microtask can run.
  api.interceptors.request.use(config => {
    config.authSession ??= captureAuthSession()
    assertAuthSession(config.authSession)
    const state = useAuthStore.getState()
    config.sessionToken = state.token
    config.headers.delete('Authorization')
    config.headers.delete('X-Tenant-ID')
    config.headers.delete('X-User-ID')
    if (state.token) config.headers.set('Authorization', `Bearer ${state.token}`)
    if (state.tenantId) config.headers.set('X-Tenant-ID', state.tenantId)
    if (state.token) {
      try {
        const payload = JSON.parse(atob(state.token.split('.')[1]))
        if (typeof payload.sub === 'string') config.headers.set('X-User-ID', payload.sub)
      } catch { /* Preserve support for opaque development tokens. */ }
    }
    return config
  }, error => { throw error }, { synchronous: true })

  async function refresh(session: AuthSession): Promise<void> {
    assertAuthSession(session)
    const existing = refreshes.get(session.sessionId)
    if (existing) return existing
    const state = useAuthStore.getState()
    const token = state.token
    const refreshToken = state.refreshToken
    const pending = (async () => {
      let ended = !refreshToken
      try {
        if (!refreshToken) throw new Error('Keine gültige Sitzung zum Erneuern vorhanden.')
        // A separate transport prevents refresh recursion and cannot borrow a
        // newer account's bearer or refresh token from the shared interceptors.
        const response = await axios.post('/api/v1/auth/refresh', { refresh_token: refreshToken }, {
          baseURL: api.defaults.baseURL, timeout: 10_000,
          headers: token ? { Authorization: `Bearer ${token}` } : {},
        }).catch((error: unknown) => {
          // Only a clear refusal ends the session. A busy or unreachable server
          // must not sign anybody out in the middle of their work.
          ended = axios.isAxiosError(error) && [400, 401, 403].includes(error.response?.status ?? 0)
          throw error
        })
        assertAuthSession(session)
        const payload = response.data?.data || response.data
        const nextToken = payload?.access_token || payload?.token
        const nextRefresh = payload?.refresh_token || refreshToken
        if (typeof nextToken !== 'string' || !nextToken || typeof nextRefresh !== 'string') throw new Error('Ungültige Sitzungserneuerung.')
        // Synchronous compare-and-set updates both tokens together. A newer
        // rotation or login cannot be replaced by this older refresh result.
        useAuthStore.getState().rotateTokens(session.sessionId, token, refreshToken, nextToken, nextRefresh)
      } catch (error) {
        if (ended && useAuthStore.getState().logoutSession(session.sessionId, token, refreshToken)) window.location.href = '/login'
        throw error
      }
    })()
    refreshes.set(session.sessionId, pending)
    try { await pending } finally {
      if (refreshes.get(session.sessionId) === pending) refreshes.delete(session.sessionId)
    }
  }

  api.interceptors.response.use(response => {
    if (response.config.authSession) assertAuthSession(response.config.authSession)
    return response
  }, async (error: unknown) => {
    if (!axios.isAxiosError(error) || !error.config) throw error
    const original = error.config
    const session = original.authSession
    if (!session) throw error
    assertAuthSession(session)
    if (error.response?.status !== 401 || original.sessionRetry ||
        original.url?.includes('/auth/refresh') || original.url?.includes('/auth/login')) throw error
    original.sessionRetry = true
    // A late 401 may refer to the previous token after another request already
    // rotated it. Retry once with the current token without refreshing twice.
    if (original.sessionToken === useAuthStore.getState().token) await refresh(session)
    assertAuthSession(session)
    return api.request(original)
  })
}
