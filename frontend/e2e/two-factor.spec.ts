import { expect, test, type Page } from '@playwright/test'
import { mockApi, signIn, tenantId, userId, type Reply } from './platform.fixture'

const person = { id: userId, email: 'plattform@example.invalid', username: '', first_name: 'Test', last_name: 'Person', phone: '', role: 'admin', created_at: '2026-01-01T08:00:00Z' }
const accessToken = `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenantId, sub: userId, role: 'admin' })).toString('base64')}.fixture`
const signedIn = { tokens: { access_token: accessToken, refresh_token: 'fixture-refresh' }, user: person }
const key = { secret: 'GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ', uri: 'otpauth://totp/CrateDesk:plattform@example.invalid?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&issuer=CrateDesk' }
const codes = Array.from({ length: 10 }, (_, i) => `${i}ABC-DEFG-HJKM-NPQR`)
const wrong: Reply = { status: 400, error: { code: 'TWO_FACTOR_CODE_WRONG', message: 'Der Code stimmt nicht oder wurde schon benutzt. Bitte den nächsten Code aus der App eingeben.' } }
const expired: Reply = { status: 401, error: { code: 'TWO_FACTOR_EXPIRED', message: 'Die Anmeldung ist abgelaufen. Bitte noch einmal mit dem Passwort beginnen.' } }

type Call = { path: string; body: Record<string, unknown> }

/** Beantwortet Schreibzugriffe nach Pfad und merkt sie sich. */
async function server(page: Page, answers: Record<string, Reply | ((body: Record<string, unknown>) => Reply)>) {
  const calls: Call[] = []
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/auth/me') return { data: person }
    const answer = answers[`${request.method()} ${url.pathname}`]
    if (request.method() === 'GET') return typeof answer === 'function' ? answer({}) : answer
    const body = (request.postDataJSON() ?? {}) as Record<string, unknown>
    calls.push({ path: url.pathname, body })
    return typeof answer === 'function' ? answer(body) : answer
  })
  return calls
}

async function password(page: Page) {
  await page.addInitScript(() => localStorage.setItem('cratedesk_onboarding_done', 'true'))
  await page.goto('/login')
  await page.getByLabel('Firmenkennung').fill('muster')
  await page.getByLabel('Benutzername oder E-Mail').fill(person.email)
  await page.getByLabel('Passwort', { exact: true }).fill('fixture-password')
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
}
const challenge = (setup: boolean): Reply => ({ data: { two_factor: { challenge: 'zwischenkennung', expires_at: '2030-01-01T00:00:00Z', setup_required: setup } } })
const session = (page: Page) => page.evaluate(() => JSON.parse(localStorage.getItem('auth-storage') ?? '{"state":{}}').state)

test('the second step signs in with a code and keeps nobody signed in before', async ({ page }) => {
  const calls = await server(page, {
    'POST /api/v1/auth/login': challenge(false),
    'POST /api/v1/auth/login/two-factor': body => body.code === '123456' ? { data: signedIn } : wrong,
  })
  await password(page)
  await expect(page.getByRole('heading', { name: 'Code eingeben' })).toBeVisible()
  expect((await session(page)).isAuthenticated).not.toBe(true)
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page.getByText('Bitte den Code eingeben.')).toBeVisible()
  await page.getByLabel('Code aus der App').fill('000000')
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('Der Code stimmt nicht')
  await page.getByLabel('Code aus der App').fill('123456')
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page).toHaveURL('/')
  expect(await session(page)).toMatchObject({ isAuthenticated: true, token: accessToken, refreshToken: 'fixture-refresh' })
  expect(calls[0].body).toEqual({ email: person.email, password: 'fixture-password', tenant_slug: 'muster', two_factor: true })
  expect(calls[2]).toEqual({ path: '/api/v1/auth/login/two-factor', body: { challenge: 'zwischenkennung', code: '123456' } })
})

test('a recovery code replaces the phone', async ({ page }) => {
  const calls = await server(page, { 'POST /api/v1/auth/login': challenge(false), 'POST /api/v1/auth/login/two-factor': { data: signedIn } })
  await password(page)
  await page.getByRole('button', { name: 'Handy nicht zur Hand?' }).click()
  await expect(page.getByText('Ein Administrator Ihrer Firma kann den zweiten Schritt')).toBeVisible()
  await page.getByLabel('Wiederherstellungscode').fill(codes[0])
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page).toHaveURL('/')
  expect(calls[1].body.code).toBe(codes[0])
})

test('an expired sign-in starts again with the password', async ({ page }) => {
  await server(page, { 'POST /api/v1/auth/login': challenge(false), 'POST /api/v1/auth/login/two-factor': expired })
  await password(page)
  await page.getByLabel('Code aus der App').fill('123456')
  await page.getByRole('button', { name: 'Anmelden', exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('Die Anmeldung ist abgelaufen')
  await expect(page.getByLabel('Passwort', { exact: true })).toHaveValue('')
  expect((await session(page)).isAuthenticated).not.toBe(true)
})

test('a mandatory second step is set up during sign-in and shows the codes first', async ({ page }) => {
  await server(page, {
    'POST /api/v1/auth/login': challenge(true),
    'POST /api/v1/auth/login/two-factor/setup': { data: key },
    'POST /api/v1/auth/login/two-factor/enable': { data: { ...signedIn, recovery_codes: codes } },
  })
  await password(page)
  await page.getByRole('button', { name: 'Jetzt einrichten' }).click()
  await expect(page.getByAltText('QR-Code für die Authenticator-App')).toBeVisible()
  await expect(page.getByLabel('Schlüssel für die Authenticator-App')).toHaveText('GEZD GNBV GY3T QOJQ GEZD GNBV GY3T QOJQ')
  await page.getByLabel('Code aus der App').fill('123456')
  await page.getByRole('button', { name: 'Einschalten und anmelden' }).click()
  await expect(page.getByRole('list', { name: 'Wiederherstellungscodes' }).getByRole('listitem')).toHaveCount(10)
  expect((await session(page)).isAuthenticated).not.toBe(true)
  const next = page.getByRole('button', { name: 'Weiter zu CrateDesk' })
  await expect(next).toBeDisabled()
  await page.getByLabel('Ich habe die Codes sicher aufbewahrt.').check()
  await next.click()
  await expect(page).toHaveURL('/')
  expect((await session(page)).isAuthenticated).toBe(true)
})

test('the own profile switches the second step on, renews the codes and switches it off', async ({ page }) => {
  await signIn(page)
  let state = { enabled: false, enabled_at: null as string | null, mandatory: false, recovery_codes_left: 0 }
  const on = { enabled: true, enabled_at: '2026-12-01T10:00:00Z', mandatory: false, recovery_codes_left: 10 }
  const calls = await server(page, {
    'GET /api/v1/auth/two-factor': () => ({ data: state }),
    'POST /api/v1/auth/two-factor/setup': body => body.password === 'fixture-password' ? { data: key } : { status: 400, error: { code: 'WRONG', message: 'Das aktuelle Passwort ist falsch.' } },
    'POST /api/v1/auth/two-factor/enable': body => { if (body.code !== '123456') return wrong; state = on; return { data: { recovery_codes: codes } } },
    'POST /api/v1/auth/two-factor/recovery-codes': () => ({ data: { recovery_codes: codes.map(code => code.replace('ABC', 'XYZ')) } }),
    'POST /api/v1/auth/two-factor/disable': () => { state = { ...on, enabled: false, enabled_at: null, recovery_codes_left: 0 }; return { data: null } },
  })
  await page.goto('/profile')
  const card = page.locator('.profile__card', { has: page.getByRole('heading', { name: 'Anmeldung in zwei Schritten' }) })
  await card.getByRole('button', { name: 'Einrichten' }).click()
  await card.getByLabel('Ihr Passwort').fill('falsch')
  await card.getByRole('button', { name: 'Weiter' }).click()
  await expect(card.getByRole('alert')).toHaveText('Das aktuelle Passwort ist falsch.')
  await card.getByLabel('Ihr Passwort').fill('fixture-password')
  await card.getByRole('button', { name: 'Weiter' }).click()
  await expect(card.getByAltText('QR-Code für die Authenticator-App')).toBeVisible()
  await card.getByLabel('Code aus der App').fill('111111')
  await card.getByRole('button', { name: 'Einschalten' }).click()
  await expect(card.getByRole('alert')).toContainText('Der Code stimmt nicht')
  await card.getByLabel('Code aus der App').fill('123456')
  await card.getByRole('button', { name: 'Einschalten' }).click()
  const download = page.waitForEvent('download')
  await card.getByRole('button', { name: 'Als Datei speichern' }).click()
  expect((await download).suggestedFilename()).toBe('CrateDesk-Wiederherstellungscodes.txt')
  await card.getByLabel('Ich habe die Codes sicher aufbewahrt.').check()
  await card.getByRole('button', { name: 'Fertig' }).click()
  await expect(card.getByText('Noch 10 von 10 Wiederherstellungscodes übrig.')).toBeVisible()
  await expect(card.getByText(codes[0])).toHaveCount(0)

  await card.getByRole('button', { name: 'Neue Wiederherstellungscodes' }).click()
  await card.getByLabel('Ihr Passwort').fill('fixture-password')
  await card.getByLabel('Code aus der App oder Wiederherstellungscode').fill('654321')
  await card.getByRole('button', { name: 'Neue Codes erzeugen' }).click()
  await expect(card.getByText('0XYZ-DEFG-HJKM-NPQR')).toBeVisible()
  await card.getByLabel('Ich habe die Codes sicher aufbewahrt.').check()
  await card.getByRole('button', { name: 'Fertig' }).click()

  await card.getByRole('button', { name: 'Ausschalten' }).click()
  await expect(card.getByRole('button', { name: 'Ausschalten' })).toBeDisabled()
  await card.getByLabel('Ihr Passwort').fill('fixture-password')
  await card.getByLabel('Code aus der App oder Wiederherstellungscode').fill('222222')
  await card.getByRole('button', { name: 'Ausschalten' }).click()
  await expect(card.getByText('Ausgeschaltet. Alle anderen Sitzungen wurden beendet.')).toBeVisible()
  expect(calls.at(-1)).toEqual({ path: '/api/v1/auth/two-factor/disable', body: { password: 'fixture-password', code: '222222' } })
})

test('a mandatory second step cannot be switched off', async ({ page }) => {
  await signIn(page)
  await server(page, { 'GET /api/v1/auth/two-factor': { data: { enabled: true, enabled_at: '2026-12-01T10:00:00Z', mandatory: true, recovery_codes_left: 2 } } })
  await page.goto('/profile')
  await expect(page.getByText('Bitte bald neue erzeugen.')).toBeVisible()
  await expect(page.getByText('Sie lässt sich deshalb nicht ausschalten.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Ausschalten' })).toHaveCount(0)
})

const colleague = '33333333-3333-4333-8333-333333333333'
const users = [userId, colleague].map((id, i) => ({ id, tenant_id: tenantId, email: `p${i}@example.invalid`, first_name: ['Test', 'Lara'][i], last_name: ['Person', 'Lager'][i], role: ['admin', 'manager'][i], is_active: true, last_login: '2026-10-04T10:00:00Z', created_at: '2026-10-04T10:00:00Z', updated_at: '2026-10-04T10:00:00Z' }))

test('an administrator prescribes the second step and helps after a lost phone', async ({ page }) => {
  await signIn(page)
  let mandatory = false
  let protectedUsers = [userId, colleague]
  const calls = await server(page, {
    'GET /api/v1/users/': { data: users }, 'GET /api/v1/users/two-factor': () => ({ data: protectedUsers }),
    'GET /api/v1/auth/two-factor/policy': () => ({ data: { mandatory } }),
    'PUT /api/v1/auth/two-factor/policy': body => { mandatory = body.mandatory === true; return { data: null } },
    [`POST /api/v1/users/${colleague}/two-factor/reset`]: () => { protectedUsers = [userId]; return { data: null } },
  })
  await page.goto('/settings/users')
  await page.getByLabel('Für Administratoren und Manager vorschreiben').click()
  await page.getByRole('button', { name: 'Vorschreiben', exact: true }).click()
  await expect(page.getByLabel('Für Administratoren und Manager vorschreiben')).toBeChecked()
  expect(calls[0].body).toEqual({ mandatory: true })

  await expect(page.getByRole('button', { name: 'Zweiten Schritt zurücksetzen' })).toHaveCount(1)
  await page.getByRole('button', { name: 'Zweiten Schritt zurücksetzen' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('Lara Lager')
  await expect(dialog.getByRole('button', { name: 'Zurücksetzen' })).toBeDisabled()
  await dialog.getByLabel('Ihr eigenes Passwort').fill('fixture-password')
  await dialog.getByRole('button', { name: 'Zurücksetzen' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Zweiten Schritt zurücksetzen' })).toHaveCount(0)
  expect(calls[1]).toEqual({ path: `/api/v1/users/${colleague}/two-factor/reset`, body: { password: 'fixture-password' } })
})

test('a manager sees neither the rule nor who uses the second step', async ({ page }) => {
  await signIn(page, 'manager')
  const reads: string[] = []
  page.on('request', request => { if (request.url().includes('two-factor') && request.url().includes('/api/')) reads.push(request.url()) })
  await server(page, { 'GET /api/v1/users/': { data: users } })
  await page.goto('/settings/users')
  await expect(page.getByText('Lara Lager')).toBeVisible()
  await expect(page.getByLabel('Für Administratoren und Manager vorschreiben')).toHaveCount(0)
  expect(reads).toEqual([])
})

test('the QR sign-in for scanners shows why it was refused', async ({ page }) => {
  await signIn(page)
  await server(page, { 'POST /api/v1/auth/qr-generate': { status: 403, error: { code: 'TWO_FACTOR_SETUP_FIRST', message: 'Ihre Firma schreibt die Anmeldung in zwei Schritten vor. Bitte zuerst im Profil einschalten.' } } })
  await page.goto('/profile')
  await page.getByRole('button', { name: 'Scanner per QR-Code anmelden' }).click()
  await expect(page.getByRole('dialog')).toContainText('Bitte zuerst im Profil einschalten.')
})
