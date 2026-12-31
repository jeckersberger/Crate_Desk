import type { Page, Request, Route } from '@playwright/test'

export const tenantId = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
export const userId = '4e0db0a2-7fe1-4369-b216-8080161ae10d'

export type Role = 'admin' | 'manager' | 'user' | 'viewer'
export interface Reply { data?: unknown; status?: number; error?: { code: string; message: string }; meta?: { page: number; per_page: number; total: number } }
export type Handler = (request: Request, url: URL, route: Route) => Reply | undefined | 'handled' | Promise<Reply | undefined | 'handled'>

/** Signs in with an unsigned fixture token; every API call is intercepted. */
export async function signIn(page: Page, role: Role = 'admin') {
  await page.addInitScript(({ tenantId, userId, role }) => {
    const payload = btoa(JSON.stringify({ tenant_id: tenantId, sub: userId, role }))
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${payload}.fixture`, refreshToken: 'fixture', tenantId, isAuthenticated: true,
      user: { id: userId, email: 'plattform@example.invalid', name: 'Test Person' },
    } }))
  }, { tenantId, userId, role })
}

/** Answers with the backend envelope; unknown reads return an empty list, unknown writes fail the call. */
export async function mockApi(page: Page, handler: Handler) {
  await page.route('**/api/v1/**', async route => {
    const request = route.request()
    const url = new URL(request.url())
    const reply = await handler(request, url, route)
    if (reply === 'handled') return
    if (reply) return route.fulfill({ status: reply.status ?? (reply.error ? 400 : 200), json: { data: reply.data ?? null, error: reply.error ?? null, ...(reply.meta ? { meta: reply.meta } : {}) } })
    if (url.pathname === '/api/v1/setup/status') return route.fulfill({ json: { data: { is_completed: true, has_setup_token: false }, error: null } })
    if (request.method() !== 'GET') return route.fulfill({ status: 404, json: { data: null, error: { code: 'NOT_FOUND', message: `Nicht vorhanden: ${request.method()} ${url.pathname}` } } })
    return route.fulfill({ json: { data: [], error: null } })
  })
}
