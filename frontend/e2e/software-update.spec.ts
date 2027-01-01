import { expect, test } from '@playwright/test'
import { mockApi, signIn } from './platform.fixture'

const none = { enabled: true, state: 'current', installed: '2.0.0', latest: '2.0.0', notes: [], scanner_state: 'no_release', scanner_notes: [], checked_at: '2027-01-10T08:00:00Z' }
const found = {
  ...none, state: 'available', latest: '2.1.0', scanner_state: 'current', scanner_latest: '2.5.0',
  notes: [{ version: '2.1.0', date: '2027-01-09', changes: ['Schlussrechnung <b>neu</b>'] }],
  scanner_notes: [{ version: '2.5.0', changes: ['Schneller'] }],
}
const publish = (page: import('@playwright/test').Page, version: string | null, code = 20500) =>
  page.route('**/scanner-app/latest.json', route => version === null
    ? route.fulfill({ status: 404, body: '' })
    : route.fulfill({ json: { version, version_code: code, file: 'a.apk', size: 1, sha256: 'x' } }))

test('administrators see a new version with its changes and the command for the server', async ({ page }) => {
  let checks = 0
  await signIn(page)
  await publish(page, '2.4.0', 20400)
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/system/version') return { data: { version: '2.0.0' } }
    if (url.pathname === '/api/v1/system/update') return { data: none }
    if (url.pathname === '/api/v1/system/update/check' && request.method() === 'POST') { checks++; return { data: found } }
    return undefined
  })
  await page.goto('/settings/update')
  await expect(page.getByText('CrateDesk ist aktuell.')).toBeVisible()
  await expect(page.getByRole('link', { name: /Update verfügbar/ })).toHaveCount(0)
  await page.getByRole('button', { name: 'Jetzt suchen' }).click()
  await expect(page.getByText('Neue Version verfügbar: 2.1.0')).toBeVisible()
  await expect(page.getByText('Version 2.1.0 vom 09.01.2027')).toBeVisible()
  await expect(page.getByText('Schlussrechnung <b>neu</b>')).toBeVisible()
  await expect(page.getByText('bash scripts/deploy.sh')).toBeVisible()
  await expect(page.getByText('Schneller')).toBeVisible()
  await expect(page.getByRole('link', { name: 'Update verfügbar: 2.1.0' })).toHaveAttribute('href', '/settings/update')
  expect(checks).toBe(1)
})

test('a failed search is not shown as up to date', async ({ page }) => {
  await signIn(page)
  await publish(page, null)
  await mockApi(page, (_, url) => url.pathname === '/api/v1/system/update' ? { data: { ...none, state: 'failed', scanner_state: 'failed' } } : undefined)
  await page.goto('/settings/update')
  await expect(page.getByText('Die Suche ist fehlgeschlagen. Der Server erreicht GitHub gerade nicht.')).toBeVisible()
  await expect(page.getByText('CrateDesk ist aktuell.')).toHaveCount(0)
  await expect(page.getByText('Auf diesem Server bereitgestellt: keine')).toBeVisible()
})

test('other roles neither ask for updates nor see the notice', async ({ page }) => {
  const asked: string[] = []
  await signIn(page, 'manager')
  await mockApi(page, (_, url) => { if (url.pathname.startsWith('/api/v1/system/update')) asked.push(url.pathname); return undefined })
  await page.goto('/')
  await expect(page.locator('.sidebar')).toBeVisible()
  await page.goto('/settings/update')
  await expect(page.getByRole('button', { name: 'Jetzt suchen' })).toHaveCount(0)
  expect(asked).toEqual([])
})

test('an update is requested for outdated scanners and stays open until the device reports the version', async ({ page }) => {
  const device = (id: string, name: string, version: string, code: number) => ({
    id: `9a1c55a0-9f3e-4d3c-8f55-0a4c7f1b2d3${id}`, device_id: name, device_name: name, device_type: '', ring_requested: false, update_pending: false,
    last_seen: new Date().toISOString(), created_at: '2026-01-01T08:00:00Z', ...(code ? { app_version: version, app_version_code: code } : {}),
  })
  const devices = [device('1', 'Lager', '2.4.0', 20400), device('2', 'Büro', '2.5.0', 20500), device('3', 'Alt', '', 0)]
  const sent: unknown[] = []
  await signIn(page)
  await publish(page, '2.5.0')
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/scanner/devices/update') { sent.push(request.postDataJSON()); devices[0].update_pending = true; return { data: { devices: 1 } } }
    if (url.pathname === '/api/v1/scanner/devices') return { data: devices }
    return undefined
  })
  await page.goto('/settings/scanner-devices')
  await expect(page.getByText('Ein Scanner hat eine ältere Version.')).toBeVisible()
  await expect(page.getByRole('row', { name: /Alt/ })).toContainText('unbekannt')
  await page.getByRole('button', { name: 'Scanner aktualisieren' }).click()
  await expect(page.getByText('Update auf 1 Scanner angestoßen')).toBeVisible()
  await expect(page.getByRole('row', { name: /Lager/ })).toContainText('wartet auf das Gerät')
  expect(sent).toEqual([{ version_code: 20500 }])
  Object.assign(devices[0], { app_version: '2.5.0', app_version_code: 20500, update_pending: false })
  await expect(page.getByText('Kein Scanner wartet auf dieses Update.')).toBeVisible({ timeout: 10_000 })
  await expect(page.getByRole('button', { name: 'Scanner aktualisieren' })).toBeDisabled()
})

test('the setup guide explains what is missing instead of showing a code that cannot work', async ({ page }) => {
  let address: string | null = null
  await signIn(page)
  await page.route('**/scanner-app/latest.json', route => address === null ? route.fulfill({ status: 404, body: '' }) : route.fulfill({ json: { version: '2.5.0', version_code: 20500, file: address } }))
  await mockApi(page, (request, url) => url.pathname === '/api/v1/scanner/devices' ? { data: [] } : undefined)
  await page.goto('/settings/scanner-devices')
  await expect(page.getByText('Auf diesem Server liegt noch keine Scanner-App.')).toContainText('bash scripts/fetch-scanner.sh')
  address = '../../fremd.apk'
  await page.reload()
  await expect(page.getByRole('alert')).toContainText('konnte nicht gelesen werden')
  address = 'a.apk'
  await page.reload()
  test.skip(process.env.E2E_HTTP === '1', 'needs the address of this computer')
  await expect(page.getByText('die nur dieser Rechner kennt')).toBeVisible()
  await expect(page.getByRole('img', { name: 'QR-Code zum Herunterladen der Scanner-App' })).toHaveCount(0)
})
