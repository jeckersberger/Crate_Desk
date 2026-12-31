import { test, expect, type Page } from '@playwright/test'
const token = 'a'.repeat(64)
async function recovery(page: Page, mode = '') {
  const requests: { path: string; body: unknown; headers: Record<string, string> }[] = []
  await page.addInitScript(() => { localStorage.setItem('cratedesk_onboarding_done', 'true'); localStorage.setItem('cd_tenant', 'saved-company') })
  await page.route('**/api/v1/**', route => {
    const r = route.request(), path = new URL(r.url()).pathname
    if (path.endsWith('/setup/status')) return route.fulfill({ json: { data: { is_completed: true }, error: null } })
    if (path.endsWith('/branding/company')) return route.fulfill(mode === '401' ? { status: 401, json: { error: { code: 'UNAUTHORIZED' } } } : { json: { data: null, error: null } })
    requests.push({ path, body: r.postData() ? r.postDataJSON() : null, headers: r.headers() })
    if (mode === 'network') return route.abort('failed')
    if (mode === 'invalid') return route.fulfill({ status: 400, json: { data: null, error: { code: 'RESET_TOKEN_INVALID', message: 'Invalid token' } } })
    if (mode === '401') return route.fulfill({ status: 401, json: { error: { code: 'UNAUTHORIZED' } } })
    return route.fulfill({ json: { data: { message: 'Request accepted' }, error: null } })
  })
  return requests
}
test('forgot sends explicit trimmed company and email with neutral accepted confirmation', async ({ page }) => {
  const calls = await recovery(page); await page.goto('/forgot-password'); await expect(page.getByLabel('Firmenkennung')).toHaveValue('saved-company'); await page.getByLabel('Firmenkennung').fill(' other-company '); await page.getByLabel('E-Mail-Adresse').fill('operator@example.invalid'); await page.getByRole('button', { name: 'Reset-Link anfordern' }).click(); await expect(page.getByRole('status')).toContainText('Falls ein aktives Konto'); expect(calls[0].body).toEqual({ email: 'operator@example.invalid', tenant_slug: 'other-company' }); expect(calls[0].headers.authorization).toBeUndefined(); await expect(page.getByText('Server-Logs', { exact: false })).toHaveCount(0)
})
for (const mode of ['network', '401']) test(`forgot ${mode} has retryable error and never refreshes auth`, async ({ page }) => {
  const calls = await recovery(page, mode); await page.goto('/forgot-password'); await page.getByLabel('E-Mail-Adresse').fill('operator@example.invalid'); await page.getByRole('button', { name: 'Reset-Link anfordern' }).click(); await expect(page.getByRole('alert')).toContainText('nicht bestätigt'); await expect(page.getByRole('status')).toHaveCount(0); expect(calls).toHaveLength(1); await expect(page).toHaveURL(/forgot-password$/)
})
test('missing company does not submit and preserves the entered email', async ({ page }) => { const calls = await recovery(page); await page.goto('/forgot-password'); await page.getByLabel('Firmenkennung').fill(''); await page.getByLabel('E-Mail-Adresse').fill('operator@example.invalid'); await page.getByRole('button', { name: 'Reset-Link anfordern' }).click(); await expect(page.getByRole('alert')).toContainText('Firmenkennung'); expect(calls).toHaveLength(0) })
for (const legacy of [false, true]) test(`reset ${legacy ? 'legacy path' : 'fragment'} clears URL and submits token only in public POST`, async ({ page }) => {
  const calls = await recovery(page); await page.goto(legacy ? `/reset-password/${token}` : `/reset-password#token=${token}`); await expect(page).toHaveURL(/\/reset-password$/)
  await page.getByLabel('Neues Passwort', { exact: true }).fill('fixture-password-new'); await page.getByLabel('Passwort bestätigen').fill('fixture-password-new'); await page.getByRole('button', { name: 'Passwort zurücksetzen' }).click(); await expect(page.getByRole('status')).toContainText('Ihr Passwort wurde geändert'); expect(calls).toHaveLength(1); expect(calls[0].body).toEqual({ token, new_password: 'fixture-password-new' }); expect(calls[0].headers.authorization).toBeUndefined(); expect(calls[0].headers['x-tenant-id']).toBeUndefined(); expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain(token)
})
test('invalid or consumed token stays an explicit error with new-link action', async ({ page }) => { const calls = await recovery(page, 'invalid'); await page.goto(`/reset-password#token=${token}`); await page.getByLabel('Neues Passwort', { exact: true }).fill('fixture-password-new'); await page.getByLabel('Passwort bestätigen').fill('fixture-password-new'); await page.getByRole('button', { name: 'Passwort zurücksetzen' }).click(); await expect(page.getByRole('alert')).toContainText('bereits verwendet'); await expect(page.getByRole('link', { name: 'Neuen Reset-Link anfordern' })).toBeVisible(); expect(calls).toHaveLength(1) })
test('password mismatch and UTF-8 maximum block wire; reload does not retain secret token', async ({ page }) => {
  const calls = await recovery(page); await page.goto(`/reset-password#token=${token}`); await page.getByLabel('Neues Passwort', { exact: true }).fill('fixture-password'); await page.getByLabel('Passwort bestätigen').fill('different-password'); await page.getByRole('button', { name: 'Passwort zurücksetzen' }).click(); await expect(page.getByRole('alert')).toContainText('stimmen nicht überein'); await page.getByLabel('Neues Passwort', { exact: true }).fill('ü'.repeat(65)); await page.getByRole('button', { name: 'Passwort zurücksetzen' }).click(); await expect(page.getByRole('alert')).toContainText('zu lang'); expect(calls).toHaveLength(0); await page.reload(); await expect(page.getByRole('alert')).toContainText('Kein gültiger Reset-Link')
})
