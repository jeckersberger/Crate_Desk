import { expect, test } from '@playwright/test'

test('admin dashboard shows only authoritative operational data', async ({ page }) => {
  const tenantId = '11111111-1111-4111-8111-111111111111'
  const adminId = '22222222-2222-4222-8222-222222222222'
  const timestamp = '2026-10-04T10:00:00Z'
  const requests: string[] = []

  await page.addInitScript(({ tenantId, adminId }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${btoa(JSON.stringify({ tenant_id: tenantId, sub: adminId, role: 'admin' }))}.fixture`,
      refreshToken: 'fixture', tenantId, isAuthenticated: true,
      user: { id: adminId, name: 'Test Admin', email: 'admin@example.invalid' },
    } }))
  }, { tenantId, adminId })

  await page.route('**/api/v1/**', async route => {
    const url = new URL(route.request().url())
    requests.push(url.pathname)
    if (url.pathname === '/api/v1/setup/status') return route.fulfill({ json: { data: { is_completed: true }, error: null } })
    if (url.pathname === '/api/v1/config/modules.enabled') return route.fulfill({ json: { data: ['warehouse', 'projects'], error: null } })
    if (url.pathname === '/api/v1/equipment') return route.fulfill({ json: {
      data: [{ id: '33333333-3333-4333-8333-333333333333', tenant_id: tenantId, name: 'Lautsprecher', sku: 'EQ-1', status: 'available', condition: 'operational', updated_at: timestamp }],
      meta: { page: 1, per_page: 1, total: 27 }, error: null,
    } })
    if (url.pathname === '/api/v1/projects') return route.fulfill({ json: {
      data: [{ id: '44444444-4444-4444-8444-444444444444', tenant_id: tenantId, name: 'Projekt', status: 'confirmed', start_date: '2026-10-04', end_date: '2026-10-05', created_at: timestamp, updated_at: timestamp }],
      meta: { page: 1, per_page: 1, total: 6 }, error: null,
    } })
    if (url.pathname === '/api/v1/users/') return route.fulfill({ json: {
      data: [
        { id: adminId, tenant_id: tenantId, email: 'admin@example.invalid', first_name: 'Test', last_name: 'Admin', role: 'admin', is_active: true, last_login: timestamp, created_at: timestamp, updated_at: timestamp },
        { id: '55555555-5555-4555-8555-555555555555', tenant_id: tenantId, email: 'ruhe@example.invalid', first_name: 'Rainer', last_name: 'Ruhe', role: 'viewer', is_active: false, created_at: timestamp, updated_at: timestamp },
      ], meta: { page: 1, per_page: 100, total: 2 }, error: null,
    } })
    if (url.pathname === '/api/v1/system/backups') return route.fulfill({ json: { data: [
      { filename: 'cratedesk-20261004.sql.gz', size_human: '12 MB', created_at: timestamp, status: 'complete', type: 'full' },
    ], error: null } })
    return route.fulfill({ json: { data: [], error: null } })
  })

  await page.goto('/admin')
  await expect(page.getByRole('heading', { name: 'Betrieb & Verwaltung' })).toBeVisible()
  await expect(page.getByText('27', { exact: true })).toBeVisible()
  await expect(page.getByText('6', { exact: true })).toBeVisible()
  await expect(page.getByText('1', { exact: true }).first()).toBeVisible()
  await expect(page.getByText('Rainer Ruhe')).toBeVisible()
  await expect(page.getByText('cratedesk-20261004.sql.gz')).toHaveCount(0)
  await expect(page.getByText('287 GB / 500 GB')).toHaveCount(0)
  await expect(page.getByText('Anna Schmidt')).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Benutzer verwalten' })).toHaveAttribute('href', '/settings/users')
  expect(requests.some(path => path.startsWith('/api/health/'))).toBe(false)
  expect(requests.includes('/api/v1/admin/settings')).toBe(false)
})
