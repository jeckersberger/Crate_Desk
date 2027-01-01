import { expect, test } from '@playwright/test'
import { networkBrowser, networkHost } from './http-address.fixture'
import { mockApi, signIn } from './platform.fixture'

// So richtet das Installationsskript CrateDesk im eigenen Netz ein. Dort gelten strengere Browserregeln als auf localhost.
const origin = `http://${networkHost}:${process.env.E2E_PORT || 5173}`
test.use({ baseURL: origin, launchOptions: networkBrowser })

test('CrateDesk starts and stays usable without HTTPS', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  await signIn(page)
  await mockApi(page, () => undefined)
  await page.goto('/')
  expect(await page.evaluate(() => isSecureContext)).toBe(false)
  await expect(page.getByRole('navigation').first()).toBeVisible()
  expect(errors).toEqual([])
})

test('checksums, identifiers and copying work without HTTPS', async ({ page }) => {
  await signIn(page)
  await mockApi(page, () => undefined)
  await page.goto('/profile')
  const made = await page.evaluate(async () => {
    const hex = async (name: string, text: string) => [...new Uint8Array(await crypto.subtle.digest(name, new TextEncoder().encode(text)))].map(byte => byte.toString(16).padStart(2, '0')).join('')
    return { id: crypto.randomUUID(), sha1: await hex('SHA-1', 'abc'), sha256: await hex('SHA-256', 'abc'), block: await hex('SHA-256', 'abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq') }
  })
  expect(made.id).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/)
  // Prüfwerte aus FIPS 180-4.
  expect(made.sha1).toBe('a9993e364706816aba3e25717850c26c9cd0d89d')
  expect(made.sha256).toBe('ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad')
  expect(made.block).toBe('248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1')
  await page.evaluate(() => { const button = document.createElement('button'); button.textContent = 'Probe'; button.onclick = () => void navigator.clipboard.writeText('kopiert 1').then(() => { button.textContent = 'Fertig' }); document.body.prepend(button) })
  await page.getByRole('button', { name: 'Probe' }).click()
  await expect(page.getByRole('button', { name: 'Fertig' })).toBeVisible()
  await page.evaluate(() => { const area = document.createElement('textarea'); area.id = 'ziel'; document.body.prepend(area); area.focus() })
  await page.keyboard.press('ControlOrMeta+V')
  await expect(page.locator('#ziel')).toHaveValue('kopiert 1')
})

test('only one window at a time works on a booking without HTTPS, in the order of the requests', async ({ page, context }) => {
  await signIn(page)
  await mockApi(page, () => undefined)
  await page.goto('/')
  const other = await context.newPage()
  await signIn(other)
  await mockApi(other, () => undefined)
  await other.goto('/')
  const run = (target: typeof page, label: string) => target.evaluate(async name => {
    const note = (text: string) => localStorage.setItem('probe', `${localStorage.getItem('probe') ?? ''}${text} `)
    await Promise.all([1, 2, 3].map(number => navigator.locks.request('probe', async () => {
      note(`${name}${number}>`)
      await new Promise(resolve => setTimeout(resolve, 150))
      note(`<${name}${number}`)
    })))
  }, label)
  const first = run(page, 'a')
  await expect.poll(() => page.evaluate(() => localStorage.getItem('probe'))).toContain('a1>')
  await Promise.all([first, run(other, 'b')])
  const order = (await page.evaluate(() => localStorage.getItem('probe')))!.trim()
  const turn = (name: string) => `${name}>\\s<${name}`
  // Jeder Abschnitt endet, bevor der nächste beginnt; jedes Fenster behält seine Reihenfolge.
  expect(order).toMatch(new RegExp(`^(${['a1', 'a2', 'a3', 'b1', 'b2', 'b3'].map(turn).join('|')})(\\s(${['a1', 'a2', 'a3', 'b1', 'b2', 'b3'].map(turn).join('|')})){5}$`))
  for (const name of ['a', 'b']) expect([...order.matchAll(new RegExp(`${name}(\\d)>`, 'g'))].map(match => match[1])).toEqual(['1', '2', '3'])
})

test('a new scanner gets the app and the sign-in code step by step', async ({ page }) => {
  await signIn(page)
  await page.route('**/scanner-app/latest.json', route => route.fulfill({ json: { version: '2.5.0', version_code: 20500, file: 'a.apk' } }))
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/scanner/devices') return { data: [] }
    if (url.pathname === '/api/v1/auth/qr-generate') return { data: { token: 'fixture', expires_at: new Date(Date.now() + 60_000).toISOString() } }
    return undefined
  })
  await page.goto('/settings/scanner-devices')
  await expect(page.getByRole('img', { name: 'QR-Code zum Herunterladen der Scanner-App' })).toBeVisible()
  await expect(page.getByRole('link', { name: /a\.apk$/ })).toHaveAttribute('href', `${origin}/scanner-app/a.apk`)
  await page.screenshot({ path: test.info().outputPath('scanner-anleitung.png'), fullPage: true })
  await page.getByRole('button', { name: 'Anmeldecode anzeigen' }).click()
  await expect(page.getByRole('dialog').getByRole('img')).toBeVisible()
})
