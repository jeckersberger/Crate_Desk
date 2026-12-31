import type { Page, Request, Route } from '@playwright/test'

export const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
export const actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
export const equipment = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
export const project = '79a11691-c9bb-412f-8b7e-ad300ce68f42'
export const customer = '33333333-3333-4333-8333-333333333333'
export const now = '2026-12-01T12:00:00Z'
export type Row = Record<string, unknown>
export interface Write { method: string; path: string; query: string; key?: string; body: Row | null }

export interface Reply {
  /** Antwort im gemeinsamen Umschlag des Backends. */
  ok: (data: unknown, status?: number) => Promise<void>
  fail: (status: number, message: string) => Promise<void>
  /** Listenseite; wie im Dienst fehlt total bei leeren Listen. */
  page: (rows: Row[], total?: number) => Promise<void>
  route: Route
}
export type Handler = (request: { method: string; path: string; query: URLSearchParams; body: Row | null }, reply: Reply) => Promise<void> | undefined

const bodyOf = (request: Request): Row | null => {
  try { return request.postDataJSON() as Row | null } catch { return null }
}

/** Meldet eine Testperson an und beantwortet die API. Der Handler gibt undefined zurück, wenn er nicht zuständig ist. */
export async function serve(page: Page, handler: Handler, role = 'manager'): Promise<Write[]> {
  const writes: Write[] = []
  await page.addInitScript(({ tenant, actor, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${btoa(JSON.stringify({ role, sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant,
      isAuthenticated: true, user: { id: actor, email: 'fixture@example.invalid', name: 'Testlager' },
    } }))
  }, { tenant, actor, role })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), url = new URL(request.url()), method = request.method(), body = method === 'GET' ? null : bodyOf(request)
    if (method !== 'GET') writes.push({ method, path: url.pathname, query: url.search, key: request.headers()['idempotency-key'], body })
    const reply: Reply = {
      route,
      ok: (data, status = 200) => route.fulfill({ status, json: { data, error: null } }),
      fail: (status, message) => route.fulfill({ status, json: { data: null, error: { code: 'ERROR', message } } }),
      page: (rows, total = rows.length) => route.fulfill({ json: { data: rows, error: null, meta: { page: Number(url.searchParams.get('page') || 1), per_page: Number(url.searchParams.get('per_page') || 20), ...(total ? { total } : {}) } } }),
    }
    const handled = handler({ method, path: url.pathname, query: url.searchParams, body }, reply)
    if (handled) return handled
    if (url.pathname === '/api/v1/setup/status') return reply.ok({ is_completed: true, has_setup_token: false })
    if (url.pathname === '/api/v1/config/modules.enabled') return reply.ok(['warehouse', 'projects', 'maintenance'])
    if (method !== 'GET') return reply.fail(500, `Nicht vorgesehener Aufruf: ${method} ${url.pathname}`)
    return reply.ok([])
  })
  return writes
}

export const equipmentRow = (over: Row = {}): Row => ({
  id: equipment, tenant_id: tenant, name: 'LED Scheinwerfer', sku: 'TEST-LED', barcode: 'LED-01', status: 'available', condition: 'operational',
  category_id: '', tags: [], created_at: now, updated_at: now, ...over,
})
export const projectRow = (over: Row = {}): Row => ({
  id: project, tenant_id: tenant, name: 'Stadtfest', status: 'confirmed', description: '', notes: '', customer_id: null, contact_name: '', contact_email: '', contact_phone: '',
  venue_name: 'Marktplatz', venue_address: '', start_date: '2027-05-01T00:00:00Z', end_date: '2027-05-03T00:00:00Z', setup_date: null, teardown_date: null,
  color: '#00d4ff', budget: 123456, currency: 'EUR', created_at: now, updated_at: now, ...over,
})
