import { test, expect } from '@playwright/test'
import { settingsFixture } from './settings-recovery.fixture'
test('generic config reads values and wraps every JSON value exactly once', async ({ page }) => {
  const f = await settingsFixture(page)
  const values = ['event_tech', 7, false, null, ['warehouse'], { text: 'hello', value: { nested: true } }]
  const actual = await page.evaluate(async values => { const load = (p: string) => import(p), { configApi } = await load('/src/services/api.ts'); const results = []; for (let i = 0; i < values.length; i++) { await configApi.set(`test.${i}`, values[i]); results.push(await configApi.get(`test.${i}`)) } return results }, values)
  expect(actual).toEqual(values); expect(f.generic.map(v => v.value)).toEqual(values.map(value => ({ value })))
})
test('SMTP keeps secrets masked and distinguishes keep replace clear', async ({ page }) => {
  const f = await settingsFixture(page); await expect(page.getByLabel('Host', { exact: true })).toHaveValue('smtp.example.invalid'); await expect(page.getByLabel('Neues SMTP-Kennwort')).toHaveCount(0)
  await page.getByLabel('Absendername', { exact: true }).fill('Testversand'); await page.getByRole('button', { name: 'SMTP-Einstellungen speichern' }).click(); await expect(page.getByText('SMTP-Einstellungen gespeichert.', { exact: false })).toBeVisible(); expect(f.saves[0]).toMatchObject({ expected_revision: 4, password_action: 'keep' }); expect(f.saves[0]).not.toHaveProperty('password')
  await page.getByLabel('SMTP-Passwort').selectOption('replace'); await page.getByLabel('Neues SMTP-Kennwort').fill('fixture-secret-only'); await page.getByRole('button', { name: 'SMTP-Einstellungen speichern' }).click(); await expect(page.getByLabel('Neues SMTP-Kennwort')).toHaveCount(0); expect(f.saves[1]).toMatchObject({ expected_revision: 5, password_action: 'replace', password: 'fixture-secret-only' })
  expect(await page.evaluate(() => JSON.stringify(localStorage))).not.toContain('fixture-secret-only')
  await page.getByLabel('SMTP-Passwort').selectOption('clear'); await page.getByRole('button', { name: 'SMTP-Einstellungen speichern' }).click(); await expect(page.getByText('Kein Kennwort gespeichert.', { exact: true })).toBeVisible(); expect(f.saves[2]).toMatchObject({ expected_revision: 6, password_action: 'clear' }); expect(f.saves[2]).not.toHaveProperty('password')
})
test('refetch preserves dirty form and stale CAS does not pretend success', async ({ page }) => {
  const f = await settingsFixture(page); await page.getByLabel('Host', { exact: true }).fill('draft.example.invalid'); f.update({ host: 'other.example.invalid', revision: 5 }); await page.getByRole('button', { name: 'Gespeicherte Einstellungen laden' }).click(); await expect(page.getByText('Geladener Serverstand 5;', { exact: false })).toBeVisible(); await expect(page.getByLabel('Host', { exact: true })).toHaveValue('draft.example.invalid')
  await page.getByRole('button', { name: 'SMTP-Einstellungen speichern' }).click(); await expect(page.getByRole('alert')).toContainText('Konfiguration wurde geändert'); expect(f.saves[0]).toMatchObject({ expected_revision: 4 }); await expect(page.getByText('SMTP-Einstellungen gespeichert.', { exact: false })).toHaveCount(0)
})
for (const status of ['accepted', 'unknown', 'failure']) test(`SMTP test reports ${status} without claiming delivery`, async ({ page }) => {
  const f = await settingsFixture(page, status); await page.getByLabel('Testempfänger').fill('capture@example.invalid'); await page.getByRole('button', { name: 'Test-E-Mail senden' }).click()
  await expect(page.getByText(status === 'accepted' ? 'Vom SMTP-Server angenommen.' : status === 'unknown' ? 'Versandstatus unbekannt.' : 'SMTP-Versuch fehlgeschlagen.', { exact: false })).toBeVisible(); expect(f.tests[0]).toMatchObject({ to: 'capture@example.invalid', expected_revision: 4 }); expect(f.tests[0].operation_id).toBeTruthy()
})
test('lost SMTP test reply reload retries same operation without a fresh send', async ({ page }) => {
  const f = await settingsFixture(page, 'lost'); await page.getByLabel('Testempfänger').fill('capture@example.invalid'); await page.getByRole('button', { name: 'Test-E-Mail senden' }).click(); await expect(page.getByRole('button', { name: 'Gespeicherten Teststatus erneut abrufen' })).toBeEnabled(); await page.reload(); await page.getByRole('button', { name: 'Gespeicherten Teststatus erneut abrufen' }).click(); await expect(page.getByText('Vom SMTP-Server angenommen.', { exact: false })).toBeVisible(); expect(f.tests).toHaveLength(2); expect(f.tests[1]).toEqual(f.tests[0])
})
test('wrong SMTP receipt remains pending and account switch hides prior state', async ({ page }) => {
  const f = await settingsFixture(page, 'wrong-receipt'); await page.getByLabel('Testempfänger').fill('capture@example.invalid'); await page.getByRole('button', { name: 'Test-E-Mail senden' }).click(); await expect(page.getByRole('heading', { name: 'Unbestätigter SMTP-Test' })).toBeVisible()
  await page.evaluate(async () => { const load = (p: string) => import(p), { useAuthStore } = await load('/src/stores/authStore.ts'); useAuthStore.setState({ sessionId: 'changed', user: { id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', name: 'Other', email: 'other@example.invalid' } }) }); await expect(page.getByRole('heading', { name: 'Unbestätigter SMTP-Test' })).toHaveCount(0); expect(f.tests).toHaveLength(1)
})

test('interrupted SMTP attempt remains recoverable until exact retry returns a terminal receipt', async ({ page }) => {
  const f = await settingsFixture(page)
  let first = true
  await page.route('**/api/v1/config/smtp-test', async route => {
    if (!first) return route.fallback()
    first = false; const c = route.request().postDataJSON(); f.tests.push(c)
    const { tenant, actor } = await import('./settings-recovery.fixture')
    return route.fulfill({ json: { data: { operation_id: c.operation_id, tenant_id: tenant, actor_id: actor, revision: c.expected_revision, to: c.to, status: 'unknown', code: 'interrupted_attempt', attempted_at: '2026-09-28T12:00:00Z' }, error: null } })
  })
  await page.getByLabel('Testempfänger').fill('capture@example.invalid'); await page.getByRole('button', { name: 'Test-E-Mail senden' }).click()
  await expect(page.getByRole('button', { name: 'Gespeicherten Teststatus erneut abrufen' })).toBeEnabled(); await page.reload()
  await page.getByRole('button', { name: 'Gespeicherten Teststatus erneut abrufen' }).click(); await expect(page.getByText('Vom SMTP-Server angenommen.', { exact: false })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Unbestätigter SMTP-Test' })).toHaveCount(0); expect(f.tests).toHaveLength(2); expect(f.tests[1]).toEqual(f.tests[0])
})
test('failed load is not an empty editable configuration and viewer cannot administer SMTP', async ({ page }) => { await settingsFixture(page, 'read-error'); await expect(page.getByRole('alert')).toContainText('konnten nicht geladen'); await expect(page.getByLabel('Host', { exact: true })).toHaveCount(0) })

test('terminal orphan test records uncertainty and permits only an explicit new test', async ({ page }) => {
  const f = await settingsFixture(page); let first = true
  await page.route('**/api/v1/config/smtp-test', async route => {
    if (!first) return route.fallback()
    first = false; const c = route.request().postDataJSON(); f.tests.push(c)
    const { tenant, actor } = await import('./settings-recovery.fixture')
    return route.fulfill({ json: { data: { operation_id: c.operation_id, tenant_id: tenant, actor_id: actor, revision: c.expected_revision, to: c.to, status: 'unknown', code: 'interrupted_attempt_final', attempted_at: '2026-09-28T12:00:00Z' }, error: null } })
  })
  await page.getByLabel('Testempfänger').fill('capture@example.invalid'); await page.getByRole('button', { name: 'Test-E-Mail senden' }).click()
  await expect(page.getByText('Versandstatus unbekannt.', { exact: false })).toBeVisible(); await page.reload()
  await expect(page.getByText('Versandstatus unbekannt.', { exact: false })).toBeVisible(); await expect(page.getByRole('heading', { name: 'Unbestätigter SMTP-Test' })).toHaveCount(0)
  await page.evaluate(async () => { const load = (p: string) => import(p), { smtpSettings, smtpOwner } = await load('/src/services/smtpSettings.ts'); await smtpSettings.retry(smtpOwner()) }); expect(f.tests).toHaveLength(1)
  await page.getByLabel('Testempfänger').fill('capture@example.invalid'); await page.getByRole('button', { name: 'Test-E-Mail senden' }).click(); await expect(page.getByText('Vom SMTP-Server angenommen.', { exact: false })).toBeVisible()
  expect(f.tests).toHaveLength(2); expect(f.tests[1].operation_id).not.toEqual(f.tests[0].operation_id)
})
test('viewer has no SMTP write or test controls', async ({ page }) => { const f = await settingsFixture(page, 'viewer'); await expect(page.getByText('Nur Administratoren', { exact: false })).toBeVisible(); await expect(page.getByRole('button', { name: 'Test-E-Mail senden' })).toHaveCount(0); expect(f.tests).toHaveLength(0) })
test('generic reader rejects wrong keys and foreign tenant instead of treating them as values', async ({ page }) => {
  await settingsFixture(page)
  const rejected = await page.evaluate(async () => { const load = (p: string) => import(p), { parseConfigEntry } = await load('/src/services/configValues.ts'); return [{ key: 'wrong', value: false }, { key: 'wanted', tenant_id: 'foreign', value: 'secret' }, { key: 'wanted' }].map(v => { try { parseConfigEntry(v, 'tenant', 'wanted'); return false } catch { return true } }) })
  expect(rejected).toEqual([true, true, true])
})
test('late SMTP save response cannot restore fields or success into another account', async ({ page }) => {
  await settingsFixture(page)
  let release!: () => void; const gate = new Promise<void>(resolve => { release = resolve }); let received = false
  await page.route('**/api/v1/config/smtp', async route => { if (route.request().method() !== 'PUT') return route.fallback(); const c = route.request().postDataJSON(); received = true; await gate; const { expected_revision, password_action, password, ...fields } = c; void password_action; void password; await route.fulfill({ json: { data: { ...fields, revision: expected_revision + 1, password_set: true, configured: true }, error: null } }) })
  await page.getByLabel('Absendername', { exact: true }).fill('Old account draft'); await page.getByRole('button', { name: 'SMTP-Einstellungen speichern' }).click(); await expect.poll(() => received).toBe(true)
  await page.evaluate(async () => { const load = (p: string) => import(p), { useAuthStore } = await load('/src/stores/authStore.ts'); useAuthStore.setState({ sessionId: 'other-session', user: { id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', name: 'Other', email: 'other@example.invalid' } }) }); release()
  await expect(page.getByLabel('Absendername', { exact: true })).toHaveValue('Testdaten Lager'); await expect(page.getByText('SMTP-Einstellungen gespeichert.', { exact: false })).toHaveCount(0)
})
test('desktop and mobile show labelled isolated SMTP fixture', async ({ page }) => { await settingsFixture(page); await expect(page.getByLabel('Absendername', { exact: true })).toHaveValue('Testdaten Lager'); await page.setViewportSize({ width: 1440, height: 1100 }); await page.screenshot({ path: test.info().outputPath('cratedesk-smtp-desktop.png'), fullPage: true }); await page.setViewportSize({ width: 390, height: 844 }); await page.screenshot({ path: test.info().outputPath('cratedesk-smtp-mobile.png'), fullPage: true }) })
