import { execFileSync } from 'node:child_process'
import { expect, test, type Page } from '@playwright/test'
import { finance } from './finance.fixture'
import { mockApi, signIn } from './platform.fixture'
// @ts-expect-error Bauhilfe ohne Typangaben
import { translateSource } from '../config/i18n-source.mjs'

const account = { id: '10000000-0000-4000-8000-000000000001', email: 'person@example.invalid', username: '', first_name: 'Petra', last_name: 'Muster', phone: '', role: 'admin', created_at: '2026-01-01T08:00:00Z' }

async function open(page: Page, path: string, fail = false) {
  const saved: unknown[] = []
  await signIn(page)
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/auth/me') return { data: account }
    if (url.pathname !== '/api/v1/auth/profile') return undefined
    saved.push(request.postDataJSON())
    return fail ? { status: 500, error: { code: 'INTERNAL', message: 'Speichern nicht möglich' } } : { data: { ...account, ...request.postDataJSON() } }
  })
  await page.goto(path)
  return saved
}

test('the language is saved for the account and changes the whole interface', async ({ page }) => {
  const saved = await open(page, '/settings/locale')
  await page.getByLabel('Sprache der Oberfläche').selectOption('en')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Language', exact: true })).toBeVisible()
  expect(saved).toEqual([{ language: 'en' }])
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await expect(page.locator('.sidebar').getByRole('link', { name: 'Warehouse' })).toBeVisible()
  await page.getByLabel('Interface language').selectOption('de')
  await page.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('heading', { name: 'Sprache', exact: true })).toBeVisible()
})

test('a language that could not be saved is not applied', async ({ page }) => {
  await open(page, '/settings/locale', true)
  await page.getByLabel('Sprache der Oberfläche').selectOption('en')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('alert')).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Sprache', exact: true })).toBeVisible()
})

test('the sign-in page offers the other language and signing in applies the own one', async ({ page }) => {
  const token = `x.${Buffer.from(JSON.stringify({ tenant_id: account.id, exp: 4102444800 })).toString('base64')}.x`
  await mockApi(page, (_request, url) => {
    if (url.pathname === '/api/v1/setup/status') return { data: { is_completed: true, has_setup_token: false } }
    if (url.pathname === '/api/v1/auth/login') return { data: { tokens: { access_token: token, refresh_token: 'fixture' }, user: { ...account, language: 'de' } } }
    if (url.pathname === '/api/v1/auth/me') return { data: account }
  })
  await page.goto('/login')
  await page.getByRole('button', { name: 'English' }).click()
  await expect(page.getByRole('heading', { name: 'Open workspace' })).toBeVisible()
  await page.getByLabel('Company ID').fill('muster')
  await page.getByLabel('Username or email').fill(account.email)
  await page.getByLabel('Password', { exact: true }).fill('fixture-password')
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page.locator('.sidebar').getByRole('link', { name: 'Lager' })).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('lang', 'de')
})

test('texts for documents stay German in an English interface', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('cratedesk_language', 'en'))
  await finance(page, '/quotes/new')
  await expect(page.getByLabel('Subject')).toBeVisible()
  await expect(page.getByText('Gerne unterbreiten wir Ihnen folgendes Angebot:')).toBeVisible()
})

test('every visible text has a translation in every language', () => {
  test.setTimeout(60_000)
  expect(() => execFileSync(process.execPath, ['../scripts/i18n.mjs'], { stdio: 'pipe' })).not.toThrow()
})

test('the build step replaces whole sentences and leaves technical values alone', () => {
  const run = (source: string): string => translateSource(source, 'x.tsx', (key: string) => /^(Noch|Speichern|Fertig)/.test(key)).code
  expect(run('const a = <p>Noch {count} Stück <b>offen</b> bis morgen</p>')).toContain('{__rich("Noch {0} Stück {1} bis morgen", count, <b>offen</b>')
  expect(run('const a = <button className="Speichern" title="Speichern">Speichern</button>')).toContain('<button className="Speichern" title={__t("Speichern")}>{__t("Speichern")}</button>')
  expect(run('const a = { Fertig: `Fertig um ${time}` }')).toContain('{ Fertig: __t("Fertig um {0}", time) }')
  const lines = 'const a = <p>\n  Noch\n  offen\n</p>\nconst b = 1'
  expect(run('const a = <p>Noch\r\n  offen {day} bis\r\n</p>'), 'Windows line endings').toContain('__rich("Noch offen {0} bis", day)')
  expect(run(lines).split('\n')).toHaveLength(lines.split('\n').length)
  expect(run(`// i18n: aus\n${lines}`)).toBe(`// i18n: aus\n${lines}`)
})
