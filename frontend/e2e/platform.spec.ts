import { expect, test } from '@playwright/test'
import { mockApi, signIn, tenantId, userId } from './platform.fixture'

const account = { id: userId, email: 'plattform@example.invalid', username: 'test', first_name: 'Test', last_name: 'Person', phone: '', role: 'admin', created_at: '2026-01-01T08:00:00Z' }
const session = (id: string, current: boolean) => ({ id, ip_address: '192.0.2.1', user_agent: 'Mozilla/5.0 (Windows NT 10.0) Chrome/120.0', last_activity: '2026-05-01T08:00:00Z', expires_at: '2026-06-01T08:00:00Z', created_at: '2026-04-01T08:00:00Z', current })

test('setup sends the backend contract and stores the remaining details in its own session', async ({ page }) => {
  const calls: Array<{ call: string; body: unknown; authorization?: string }> = []
  let completed = false
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/setup/status') return { data: { is_completed: completed } }
    if (request.method() === 'GET') return undefined
    calls.push({ call: `${request.method()} ${url.pathname}`, body: request.postDataJSON(), authorization: request.headers()['authorization'] })
    if (url.pathname === '/api/v1/setup/complete') {
      completed = true
      return { status: 201, data: { tenant: { id: tenantId }, user: account, tokens: { access_token: 'setup-access', refresh_token: 'setup-refresh' } } }
    }
    if (url.pathname === '/api/v1/config/industry_profile') return { status: 500, error: { code: 'INTERNAL', message: 'x' } }
    return { data: {} }
  })
  await page.goto('/setup')
  const next = page.getByRole('button', { name: 'Weiter' })
  await next.click()
  await expect(page.getByText('Setup-Token ist erforderlich')).toBeVisible()
  await page.getByLabel('Setup-Token').fill('fixture-token')
  await next.click()
  await page.getByRole('button', { name: 'Technik', exact: true }).click()
  await page.getByRole('button', { name: 'Filmtechnik' }).or(page.getByRole('button', { name: /Film/ })).first().click()
  await next.click()
  await page.getByLabel('Firmenname').fill('Müller & Söhne GmbH')
  await expect(page.getByLabel('Firmenkürzel')).toHaveValue('mueller-soehne-gmbh')
  await page.getByLabel('Ort').fill('Köln')
  await next.click()
  await page.getByLabel('Vorname').fill('Erika')
  await page.getByLabel('Nachname').fill('Muster')
  await page.getByLabel('E-Mail-Adresse').fill('erika@example.invalid')
  await page.getByLabel('Passwort', { exact: false }).first().fill('Fixture-Passwort-1')
  await page.getByLabel('Passwort bestätigen').fill('Fixture-Passwort-1')
  await next.click()
  // Die Branche hat Personal und Werkstatt schon ausgewählt.
  await page.getByRole('button', { name: 'Werkstatt' }).click()
  await next.click()
  await page.getByRole('button', { name: 'Einrichtung abschließen' }).click()
  await expect(page.getByText('Nicht gespeichert wurden: Branche')).toBeVisible()
  expect(calls[0]).toMatchObject({ call: 'POST /api/v1/setup/complete', body: {
    token: 'fixture-token', company: { name: 'Müller & Söhne GmbH', slug: 'mueller-soehne-gmbh' }, industry: 'film_tech',
    admin: { first_name: 'Erika', last_name: 'Muster', email: 'erika@example.invalid', password: 'Fixture-Passwort-1' },
  } })
  const tenantCall = calls.find(entry => entry.call === 'PUT /api/v1/tenants/current')
  expect(tenantCall).toMatchObject({ authorization: 'Bearer setup-access', body: { address_city: 'Köln', address_country: 'DE' } })
  expect(calls.find(entry => entry.call.endsWith('modules.enabled'))?.body).toEqual({ value: ['warehouse', 'projects', 'finance', 'team'] })
  expect(calls.at(-1)).toMatchObject({ call: 'POST /api/v1/auth/logout', body: { refresh_token: 'setup-refresh' } })
  await page.getByRole('button', { name: 'Zur Anmeldung' }).click()
  await expect(page).toHaveURL('/login')
  await expect(page.getByLabel('Firmenkennung')).toHaveValue('mueller-soehne-gmbh')
})

test('a new sign-in address needs the current password', async ({ page }) => {
  const saved: unknown[] = []
  const account = { id: '4e0db0a2-7fe1-4369-b216-8080161ae10d', email: 'plattform@example.invalid', first_name: 'Test', last_name: 'Person', role: 'user', created_at: '2026-01-01T08:00:00Z' }
  await signIn(page, 'user')
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/auth/me') return { data: account }
    if (url.pathname !== '/api/v1/auth/profile') return undefined
    saved.push(request.postDataJSON())
    return { data: { ...account, ...request.postDataJSON() } }
  })
  await page.goto('/profile')
  await page.getByLabel('Telefon').fill('0911 1')
  await page.getByRole('button', { name: 'Speichern', exact: true }).click()
  await expect(page.getByText('Profil gespeichert.')).toBeVisible()
  expect(saved[0]).not.toHaveProperty('current_password')
  await page.getByLabel('E-Mail').first().fill('neu@example.invalid')
  await page.locator('#profile-current-password').fill('fixture-password')
  await page.getByRole('button', { name: 'Speichern', exact: true }).click()
  await expect(page.locator('#profile-current-password')).toBeHidden()
  expect(saved[1]).toMatchObject({ email: 'neu@example.invalid', current_password: 'fixture-password' })
})

test('profile ends the other sessions and keeps the current one', async ({ page }) => {
  let sessions = [session('s1', true), session('s2', false), session('s3', false)]
  const posts: string[] = []
  await signIn(page)
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/auth/me') return { data: account }
    if (url.pathname === '/api/v1/auth/sessions') return { data: sessions }
    if (url.pathname === '/api/v1/auth/sessions/revoke-others') {
      posts.push(request.method())
      sessions = sessions.filter(entry => entry.current)
      return { data: { revoked: 2 } }
    }
  })
  await page.goto('/profile')
  await expect(page.getByRole('button', { name: 'Beenden', exact: true })).toHaveCount(2)
  await page.getByRole('button', { name: 'Alle anderen Sitzungen beenden' }).click()
  await expect(page.getByText('2 andere Sitzungen wurden beendet.')).toBeVisible()
  await expect(page.getByText('Aktuelle Sitzung')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Beenden', exact: true })).toHaveCount(0)
  expect(posts).toEqual(['POST'])
})

test('the last administrator cannot be demoted and the page says why', async ({ page }) => {
  const other = { id: '5e0db0a2-7fe1-4369-b216-8080161ae10e', tenant_id: tenantId, email: 'zweite@example.invalid', first_name: 'Zweite', last_name: 'Person', role: 'admin', is_active: true, last_login: null, created_at: '2026-01-01T08:00:00Z', updated_at: '2026-01-01T08:00:00Z' }
  const bodies: unknown[] = []
  await signIn(page)
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/users/') return { data: [other] }
    if (url.pathname === `/api/v1/users/${other.id}/role`) {
      bodies.push(request.postDataJSON())
      return { status: 409, error: { code: 'LAST_ADMIN', message: 'Der letzte Administrator kann nicht herabgestuft werden' } }
    }
  })
  await page.goto('/settings/users')
  await page.getByLabel('Rolle von Zweite Person').selectOption('viewer')
  await expect(page.getByRole('alert')).toContainText('Der letzte Administrator')
  await expect(page.getByLabel('Rolle von Zweite Person')).toHaveValue('admin')
  expect(bodies).toEqual([{ role: 'viewer' }])
})

test('viewers see the fixed roles read-only and no create menu', async ({ page }) => {
  await signIn(page, 'viewer')
  await mockApi(page, () => undefined)
  await page.goto('/settings/roles')
  await expect(page.getByRole('table').first()).toBeVisible()
  await expect(page.locator('.sp-page input, .sp-page select')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Neu', exact: true })).toHaveCount(0)
})

test('breadcrumbs are German, hide record ids and never link to missing pages', async ({ page }) => {
  await signIn(page)
  await mockApi(page, () => undefined)
  const trail = page.getByRole('navigation', { name: 'Brotkrumenpfad' })
  const id = '7a1c55a0-9f3e-4d3c-8f55-0a4c7f1b2d33'
  await page.goto(`/insurance/claims/${id}`)
  await expect(trail).toHaveText('StartseiteVersicherungenSchadensfälleDetails')
  await expect(trail.getByRole('button')).toHaveText(['Startseite', 'Versicherungen'])
  await page.goto(`/transport/tours/${id}`)
  await expect(trail).toHaveText('StartseiteTransportTourenDetails')
  await page.goto('/insurance/new-claim')
  await expect(trail).toHaveText('StartseiteVersicherungenNeuer Schadensfall')
  await page.goto('/federation')
  await expect(trail).toHaveText('StartseitePartner & Zumietung')
  await page.goto('/gibt-es-nicht')
  await expect(trail).toHaveText('StartseiteSeite nicht gefunden')
})

test('all notifications open on their own page and are marked as read on the server', async ({ page }) => {
  const id = '6e0db0a2-7fe1-4369-b216-8080161ae10f'
  let read = false
  const calls: string[] = []
  await signIn(page, 'viewer')
  await mockApi(page, (request, url) => {
    if (request.method() !== 'GET') { calls.push(`${request.method()} ${url.pathname}`); read = true; return { data: null } }
    if (url.pathname === '/api/v1/notifications/unread-count') return { data: { count: read ? 0 : 1 } }
    if (url.pathname === '/api/v1/notifications') return { data: [{ id, type: 'workflow_step', title: 'Rücknahme', message: 'Schritt 2 von 3', reference_type: 'workflow_instance', is_read: read, created_at: '2026-05-01T08:00:00Z' }], meta: { page: 1, per_page: 25, total: 1 } }
    return undefined
  })
  await page.goto('/')
  // Stored messages wait in the bell menu and never cover the page.
  await expect(page.getByRole('button', { name: 'Benachrichtigungen' })).toHaveText('1')
  await expect(page.getByText('Schritt 2 von 3')).toHaveCount(0)
  await page.getByRole('button', { name: 'Benachrichtigungen' }).click()
  await expect(page.getByText('Schritt 2 von 3')).toHaveCount(1)
  await page.getByRole('link', { name: 'Alle Benachrichtigungen' }).click()
  await expect(page).toHaveURL('/notifications')
  await expect(page.getByRole('navigation', { name: 'Brotkrumenpfad' })).toHaveText('StartseiteBenachrichtigungen')
  await expect(page.getByRole('link', { name: 'Öffnen' })).toHaveAttribute('href', '/workflows')
  await page.getByRole('button', { name: 'Als gelesen markieren', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Als gelesen markieren', exact: true })).toHaveCount(0)
  expect(calls).toEqual([`PATCH /api/v1/notifications/${id}/read`])
})

test('the navigation shows e-mail with its unread count', async ({ page }) => {
  await signIn(page)
  await mockApi(page, (_, url) => url.pathname === '/api/v1/mail/unread-count' ? { data: { total: 4, general: 1, invoices: 0, personal: 3 } } : undefined)
  await page.goto('/')
  await expect(page.locator('.sidebar a[href="/mail/inbox"]')).toHaveText('E-Mail4')
})

test('the quick search asks the services and reports the area that failed', async ({ page }) => {
  const id = '7a1c55a0-9f3e-4d3c-8f55-0a4c7f1b2d33'
  const searches: string[] = []
  await signIn(page)
  await mockApi(page, (_, url) => {
    if (!url.searchParams.has('search') && !url.searchParams.has('q')) return undefined
    searches.push(url.pathname)
    if (url.pathname === '/api/v1/equipment') return { data: [{ id, name: 'Scheinwerfer Süd', sku: 'SW-1' }], meta: { page: 1, per_page: 6, total: 1 } }
    if (url.pathname === '/api/v1/projects') return { status: 500, error: { code: 'INTERNAL', message: 'x' } }
    return { data: [], meta: { page: 1, per_page: 6, total: 0 } }
  })
  await page.goto('/')
  await page.getByRole('button', { name: /^Suchen/ }).click()
  await page.keyboard.type('Scheinwerfer')
  await expect(page.getByText('Scheinwerfer Süd')).toBeVisible()
  await expect(page.getByText('Projekte: Suche nicht möglich')).toBeVisible({ timeout: 10_000 })
  expect(new Set(searches)).toEqual(new Set(['/api/v1/equipment', '/api/v1/projects', '/api/v1/customers', '/api/v1/invoices']))
  await page.getByText('Scheinwerfer Süd').click()
  await expect(page).toHaveURL(`/equipment/${id}`)
})

test('a ringing scanner counts as answered only after the device confirmed', async ({ page }) => {
  const id = '9a1c55a0-9f3e-4d3c-8f55-0a4c7f1b2d35'
  let ringing = false
  await signIn(page)
  await mockApi(page, (request, url) => {
    if (url.pathname === `/api/v1/scanner/devices/${id}/ring` && request.method() === 'POST') { ringing = true; return { data: null } }
    if (url.pathname === '/api/v1/scanner/devices') return { data: [{ id, device_id: 'UROVO-1', device_name: 'Lager', device_type: '', ring_requested: ringing, last_seen: new Date().toISOString(), created_at: '2026-01-01T08:00:00Z' }] }
    return undefined
  })
  await page.goto('/settings/scanner-devices')
  await page.getByRole('button', { name: 'Klingeln' }).click()
  await expect(page.getByText('Klingeln angefordert, wartet auf das Gerät…')).toBeVisible()
  ringing = false
  await expect(page.getByText('Gerät hat das Klingeln bestätigt')).toBeVisible({ timeout: 10_000 })
})

test('the font comes from CrateDesk and no page contacts another server', async ({ page, baseURL }) => {
  const foreign: string[] = []
  page.on('request', request => { const url = new URL(request.url()); if (/^(https?|wss?):$/.test(url.protocol) && url.host !== new URL(baseURL!).host) foreign.push(request.url()) })
  await signIn(page)
  await mockApi(page, () => undefined)
  for (const path of ['/', '/projects', '/contacts', '/settings/company', '/login', '/datenschutz']) {
    await page.goto(path)
    await page.waitForLoadState('load')
    await page.evaluate(() => document.fonts.ready)
  }
  expect(await page.evaluate(async () => (await document.fonts.load('600 16px "Inter Variable"')).length)).toBeGreaterThan(0)
  expect(foreign).toEqual([])
})
