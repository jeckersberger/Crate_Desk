import { expect, test } from '@playwright/test'

test('user management uses the auth service contract', async ({ page }) => {
  const tenantId = '11111111-1111-4111-8111-111111111111'
  const adminId = '22222222-2222-4222-8222-222222222222'
  const activeId = '33333333-3333-4333-8333-333333333333'
  const inactiveId = '44444444-4444-4444-8444-444444444444'
  const timestamp = '2026-10-04T10:00:00Z'
  const writes: Array<{ method: string; path: string; body: unknown }> = []
  const users = [
    { id: adminId, tenant_id: tenantId, email: 'admin@example.invalid', first_name: 'Test', last_name: 'Admin', role: 'admin', is_active: true, last_login: timestamp, created_at: timestamp, updated_at: timestamp },
    { id: activeId, tenant_id: tenantId, email: 'lager@example.invalid', first_name: 'Lara', last_name: 'Lager', role: 'user', is_active: true, last_login: timestamp, created_at: timestamp, updated_at: timestamp },
    { id: inactiveId, tenant_id: tenantId, email: 'ruhe@example.invalid', first_name: 'Rainer', last_name: 'Ruhe', role: 'viewer', is_active: false, created_at: timestamp, updated_at: timestamp },
  ]

  await page.addInitScript(({ tenantId, adminId }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${btoa(JSON.stringify({ tenant_id: tenantId, sub: adminId, role: 'admin' }))}.fixture`,
      refreshToken: 'fixture', tenantId, isAuthenticated: true,
      user: { id: adminId, name: 'Test Admin', email: 'admin@example.invalid' },
    } }))
  }, { tenantId, adminId })

  await page.route('**/api/v1/**', async route => {
    const request = route.request()
    const url = new URL(request.url())
    if (url.pathname === '/api/v1/setup/status') return route.fulfill({ json: { data: { is_completed: true }, error: null } })
    if (url.pathname === '/api/v1/config/modules.enabled') return route.fulfill({ json: { data: ['warehouse', 'projects'], error: null } })
    if (url.pathname === '/api/v1/users/' && request.method() === 'GET') {
      return route.fulfill({ json: { data: users, meta: { page: 1, per_page: 100, total: users.length }, error: null } })
    }
    if (url.pathname === '/api/v1/users/invite' && request.method() === 'POST') {
      const body = request.postDataJSON()
      writes.push({ method: request.method(), path: url.pathname, body })
      return route.fulfill({ status: 201, json: { data: {
        user: { id: '55555555-5555-4555-8555-555555555555', tenant_id: tenantId, ...body, is_active: true, created_at: timestamp, updated_at: timestamp },
        temp_password: 'Start42Passwort', must_change_pw: true,
      }, error: null } })
    }
    if (url.pathname === `/api/v1/users/${activeId}` && request.method() === 'DELETE') {
      writes.push({ method: request.method(), path: url.pathname, body: null })
      return route.fulfill({ status: 204, body: '' })
    }
    if (url.pathname === `/api/v1/users/${inactiveId}/activate` && request.method() === 'PUT') {
      writes.push({ method: request.method(), path: url.pathname, body: null })
      return route.fulfill({ status: 204, body: '' })
    }
    return route.fulfill({ json: { data: [], error: null } })
  })

  await page.goto('/settings/users')
  await expect(page.getByText('Lara Lager')).toBeVisible()
  await expect(page.getByText('Rainer Ruhe')).toBeVisible()
  await expect(page.getByText('Eigenes Konto')).toBeVisible()

  await page.getByRole('button', { name: 'Benutzer anlegen' }).click()
  await page.getByLabel('Vorname *').fill('Mona')
  await page.getByLabel('Nachname *').fill('Montage')
  await page.getByLabel('E-Mail-Adresse *').fill('mona@example.invalid')
  await page.getByLabel('Rolle', { exact: true }).selectOption('manager')
  await page.getByRole('button', { name: 'Konto anlegen' }).click()

  await expect(page.getByLabel('Startpasswort')).toHaveValue('Start42Passwort')
  await expect(page.getByText('Es wurde keine E-Mail versendet.')).toBeVisible()
  expect(writes[0]).toEqual({
    method: 'POST', path: '/api/v1/users/invite',
    body: { email: 'mona@example.invalid', first_name: 'Mona', last_name: 'Montage', role: 'manager' },
  })
  await page.getByRole('button', { name: 'Fertig' }).click()
  await expect(page.getByText('Start42Passwort')).toHaveCount(0)

  await page.getByRole('button', { name: 'Sperren', exact: true }).click()
  await page.getByRole('button', { name: 'Zugang sperren', exact: true }).click()
  await page.getByRole('button', { name: 'Entsperren', exact: true }).click()

  expect(writes).toContainEqual({ method: 'DELETE', path: `/api/v1/users/${activeId}`, body: null })
  await expect.poll(() => writes).toContainEqual({ method: 'PUT', path: `/api/v1/users/${inactiveId}/activate`, body: null })
  expect(writes.some(write => write.path.includes('/invitations'))).toBe(false)
})
