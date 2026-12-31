import { test, expect, type Page } from '@playwright/test'

const tenantId = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const user = { id: '4e0db0a2-7fe1-4369-b216-8080161ae10d', email: 'operator@example.invalid', name: 'Operator' }
const account = { id: user.id, email: user.email, first_name: 'Operator', last_name: '', role: 'admin', created_at: '2026-01-01T08:00:00Z' }
const accessToken = `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenantId, sub: user.id })).toString('base64')}.fixture`
const company = {
  name: 'Muster Verleih', slug: 'muster-verleih', street: 'Musterweg 1', zip: '12345', city: 'Musterstadt', country: 'DE', phone: '030 123456', email: 'info@example.test',
  vat_id: 'DE123456789', trade_register: '', managing_director: 'Kim Muster', hosting: '', imprint_extra: 'Zuständige Kammer: Musterkammer', privacy_extra: '',
}
async function fixture(page: Page, saved?: string, malformed = false, startPassword = false) {
  const requests: Record<string, unknown>[] = []
  await page.addInitScript(saved => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    if (saved !== undefined && !localStorage.getItem('tenant-fixture-initialized')) {
      localStorage.setItem('cd_tenant', saved)
      localStorage.setItem('tenant-fixture-initialized', 'true')
    }
  }, saved)
  await page.route('**/api/v1/**', route => {
    const path = new URL(route.request().url()).pathname
    const reply = (data: unknown) => route.fulfill({ json: { data, error: null } })
    if (path === '/api/v1/auth/branding/company') return reply(company)
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['projects', 'warehouse'])
    if (path === '/api/v1/auth/password') { requests.push(route.request().postDataJSON()); return route.fulfill({ status: 204 }) }
    if (path === '/api/v1/auth/login') {
      requests.push(route.request().postDataJSON())
      return reply({ tokens: { access_token: accessToken, ...(malformed ? {} : { refresh_token: 'fixture-refresh' }) }, user: { ...account, must_change_password: startPassword } })
    }
    if (path === '/api/v1/auth/me') return reply(account)
    return reply([])
  })
  await page.goto('/login')
  return requests
}
async function credentials(page: Page) {
  await page.getByLabel('Benutzername oder E-Mail').fill(user.email)
  await page.getByLabel('Passwort', { exact: true }).fill('fixture-password')
}
test('visible saved company is editable, sent explicitly and retained for next login', async ({ page }) => {
  const requests = await fixture(page, 'previous-company')
  await expect(page.getByLabel('Firmenkennung')).toHaveValue('previous-company')
  await page.getByLabel('Firmenkennung').fill('  new-company  ')
  await credentials(page)
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page).toHaveURL('/')
  expect(requests).toEqual([{ tenant_slug: 'new-company', email: user.email, password: 'fixture-password', two_factor: true }])
  const state = await page.evaluate(() => JSON.parse(localStorage.getItem('auth-storage')!).state)
  expect(state).toMatchObject({ token: accessToken, refreshToken: 'fixture-refresh', tenantId, user, isAuthenticated: true })
  expect(await page.evaluate(() => localStorage.getItem('cd_tenant'))).toBe('new-company')
  await page.evaluate(async () => {
    const load = (path: string) => import(path)
    const { useAuthStore } = await load('/src/stores/authStore.ts')
    useAuthStore.getState().logout()
  })
  await page.goto('/login')
  await expect(page.getByLabel('Firmenkennung')).toHaveValue('new-company')
})
test('company of the installation is prefilled and blank company cannot issue a login request', async ({ page }) => {
  const requests = await fixture(page)
  await expect(page.getByLabel('Firmenkennung')).toHaveValue('muster-verleih')
  await page.getByLabel('Firmenkennung').fill('   ')
  await credentials(page)
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page.getByText('Firmenkennung ist erforderlich', { exact: true })).toBeVisible()
  expect(requests).toHaveLength(0)
  const message = await page.evaluate(async () => {
    const load = (path: string) => import(path)
    const { authApi } = await load('/src/services/auth.ts')
    try { await authApi.login('operator@example.invalid', 'fixture-password', ' '); return 'accepted' }
    catch (error) { return error instanceof Error ? error.message : 'unexpected' }
  })
  expect(message).toBe('Firmenkennung ist erforderlich')
  expect(requests).toHaveLength(0)
})
test('incomplete token response does not create an authenticated session or overwrite saved company', async ({ page }) => {
  await fixture(page, 'previous-company', true)
  await page.getByLabel('Firmenkennung').fill('new-company')
  await credentials(page)
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('Unvollständige Anmeldeantwort')
  expect(await page.evaluate(() => localStorage.getItem('cd_tenant'))).toBe('previous-company')
  expect(await page.evaluate(() => JSON.parse(localStorage.getItem('auth-storage') || '{"state":{}}').state.isAuthenticated)).not.toBe(true)
})
test('a start password has to be replaced before anything else opens', async ({ page }) => {
  const requests = await fixture(page, 'firma', false, true)
  await credentials(page)
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Eigenes Passwort festlegen' })).toBeVisible()
  await page.goto('/projects')
  await expect(page.getByRole('heading', { name: 'Eigenes Passwort festlegen' })).toBeVisible()
  await page.getByLabel('Startpasswort').fill('fixture-password')
  await page.getByLabel('Neues Passwort', { exact: true }).fill('fixture-password')
  await page.getByLabel('Neues Passwort bestätigen').fill('fixture-password')
  await page.getByRole('button', { name: 'Passwort speichern' }).click()
  await expect(page.getByText('Bitte ein anderes Passwort als das Startpasswort wählen.')).toBeVisible()
  expect(requests).toHaveLength(1)
  await page.getByLabel('Neues Passwort', { exact: true }).fill('mein-eigenes-wort')
  await page.getByLabel('Neues Passwort bestätigen').fill('mein-eigenes-wort')
  await page.getByRole('button', { name: 'Passwort speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Eigenes Passwort festlegen' })).toBeHidden()
  expect(requests[1]).toEqual({ old_password: 'fixture-password', new_password: 'mein-eigenes-wort' })
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Eigenes Passwort festlegen' })).toBeHidden()
})

test('imprint and privacy notice show the company of the installation', async ({ page }) => {
  await fixture(page)
  await page.getByRole('link', { name: 'Impressum' }).click()
  await expect(page.getByText('Muster Verleih')).toBeVisible()
  await expect(page.getByText('Kim Muster')).toBeVisible()
  await expect(page.getByText('DE123456789')).toBeVisible()
  await expect(page.getByText('Zuständige Kammer: Musterkammer')).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Handelsregister' })).toHaveCount(0)
  await page.getByRole('link', { name: 'Datenschutzerklärung' }).click()
  await expect(page.getByRole('heading', { name: '1. Verantwortlich' })).toBeVisible()
  await expect(page.getByText('Musterweg 1')).toBeVisible()
  await expect(page.getByText('Wir betreiben diese Anwendung selbst.')).toBeVisible()
})
