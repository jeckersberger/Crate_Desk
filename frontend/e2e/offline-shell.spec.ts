import { test, expect, type BrowserContext, type Page } from '@playwright/test'
import { readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'
test.skip(process.env.CRATEDESK_OFFLINE_SHELL_TEST !== '1', 'Requires built production preview, never the development server')
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d', equipment = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75', id = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc', now = '2026-09-28T12:00:00Z'
const countURL = `/inventory?count=${id}`
async function fixture(context: BrowserContext) {
  const check = { id, tenant_id: tenant, status: 'in_progress', revision: 1, location_ids: [null], scope_mode: 'all', equipment_count: 1, line_count: 1, measured_line_count: 0, created_by: actor, created_at: now, completed_by: null, completed_at: null, notes: 'Offline-Shell Testdaten' }
  const baseline = { equipment_id: equipment, stock_revision: 1, quantity_total: 5, quantity_available: 5, quantity_blocked: 0, quantity_outstanding: 0, quantity_in_transit: 0, prepared_remaining: 0, condition: 'good', status: 'available', is_active: true, reconciliation_required: false, conflicts: [], locations: [], unassigned_available: 5, unassigned_blocked: 0 }
  const detail = { check, completion: null, equipment: [{ equipment_id: equipment, name: 'Testdaten LED Offline', barcode: 'OFFLINE-1', current_stock_revision: 1, frozen_at: now, baseline }], lines: [{ equipment_id: equipment, location_id: null, expected_stock_revision: 1, expected_available: 5, expected_blocked: 0, measured_available: null, measured_blocked: null, recorded_by: null, recorded_at: null, notes: '' }] }
  await context.addInitScript(({ tenant, actor }) => { localStorage.setItem('cratedesk_onboarding_done', 'true'); if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ role: 'manager', sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, name: 'Offline Test', email: 'test@example.invalid' } } })) }, { tenant, actor })
  await context.route('**/api/**', route => {
    const url = new URL(route.request().url()), path = url.pathname
    let data: unknown = [], meta: unknown = undefined
    if (path === '/api/v1/setup/status') data = { is_completed: true }
    if (path === '/api/v1/config/modules.enabled') data = ['warehouse']
    if (path === '/api/v1/stock-counts') data = [check]
    if (path === `/api/v1/stock-counts/${id}`) data = detail
    if (path === '/api/v1/locations') meta = { page: 1, per_page: 100, total: 0 }
    if (path.includes('private-probe')) data = { secret: 'never-cache-account-data' }
    return route.fulfill({ json: { data, meta, error: null }, headers: { 'Cache-Control': 'no-store' } })
  })
}
async function controlled(page: Page) {
  await page.evaluate(async () => { await navigator.serviceWorker.ready; if (!navigator.serviceWorker.controller) await new Promise<void>(resolve => navigator.serviceWorker.addEventListener('controllerchange', () => resolve(), { once: true })) })
}
async function keys(page: Page) { return page.evaluate(async () => { const entries: Record<string, string[]> = {}; for (const name of await caches.keys()) entries[name] = (await (await caches.open(name)).keys()).map(r => new URL(r.url).pathname); return entries }) }

test('production shell supports real offline cold pages and never caches API data', async ({ context, page }) => {
  await fixture(context)
  await page.goto('/favicon.svg')
  await page.evaluate(async () => { await (await caches.open('unrelated-origin-cache')).put('/sentinel', new Response('keep')); await caches.open('cratedesk-shell-obsolete'); await caches.open('cratedesk-v1') })
  await page.goto(countURL); await expect(page.getByRole('heading', { name: 'Inventur', exact: true })).toBeVisible(); await expect(page.getByText('Testdaten LED Offline', { exact: true }).first()).toBeVisible(); await controlled(page)
  await expect.poll(() => page.evaluate(() => Object.keys(localStorage).some(k => k.includes('working:cccccccc')))).toBe(true)
  for (const path of ['/api/v1/auth/private-probe', '/api/v1/scanner/photos/private-probe', '/api/v1/stock-counts/private-probe']) expect(await page.evaluate(async path => (await fetch(path)).ok, path)).toBe(true)
  const cached = await keys(page), shell = Object.keys(cached).filter(k => k.startsWith('cratedesk-shell-'))
  expect(shell).toHaveLength(1); expect(cached[shell[0]]).toContain('/index.html'); expect(cached[shell[0]].some(k => /InventoryPage-.*\.js$/.test(k))).toBe(true); expect(cached[shell[0]].some(k => /ScannerPage-.*\.js$/.test(k))).toBe(true)
  expect(cached[shell[0]].every(k => k === '/index.html' || k.startsWith('/assets/') || ['/favicon.svg', '/manifest.json', '/icons/icon-192.png', '/icons/icon-512.png'].includes(k))).toBe(true)
  expect(cached['unrelated-origin-cache']).toEqual(['/sentinel']); expect(cached['cratedesk-v1']).toBeUndefined()
  await context.unrouteAll(); await (await context.newCDPSession(page)).send('Network.clearBrowserCache'); await context.setOffline(true)
  const cold = await context.newPage(); await cold.goto(countURL); await expect(cold.getByRole('heading', { name: 'Inventur', exact: true })).toBeVisible(); await expect(cold.getByText('Testdaten LED Offline', { exact: true }).first()).toBeVisible()
  await cold.reload(); await expect(cold.getByText('Testdaten LED Offline', { exact: true }).first()).toBeVisible()
  expect(await cold.evaluate(async () => { try { await fetch('/api/v1/auth/private-probe'); return 'leaked' } catch { return 'offline' } })).toBe('offline')
  const lazy = await context.newPage(); await lazy.goto('/scanner'); await expect(lazy.getByRole('heading', { name: 'Scanner und Übergabe', exact: true })).toBeVisible()
  expect((await keys(cold))[shell[0]]).toEqual(cached[shell[0]])
  await context.setOffline(false); await fixture(context); await cold.getByRole('button', { name: 'Inventurdaten neu laden' }).click(); await expect(cold.getByText('Testdaten LED Offline', { exact: true }).first()).toBeVisible()
})

test('new build waits for open tabs then activates a complete shell without deleting unrelated cache', async ({ context, page }) => {
  await fixture(context); await page.goto(countURL); await controlled(page)
  const before = Object.keys(await keys(page)).find(k => k.startsWith('cratedesk-shell-'))!
  await page.evaluate(async () => { sessionStorage.setItem('active-form-sentinel', 'unchanged'); await (await caches.open('unrelated-origin-cache')).put('/sentinel', new Response('keep')) })
  const file = resolve('dist/sw.js'), original = readFileSync(file, 'utf8'), next = 'update-test-' + Date.now()
  try {
    writeFileSync(file, original.replace(/const BUILD = '[^']+';/, `const BUILD = '${next}';`))
    await page.evaluate(async () => { const registration = await navigator.serviceWorker.getRegistration(); await registration!.update() })
    await expect.poll(() => page.evaluate(async () => !!(await navigator.serviceWorker.getRegistration())?.waiting)).toBe(true)
    expect(await page.evaluate(() => sessionStorage.getItem('active-form-sentinel'))).toBe('unchanged'); expect(page.url()).toContain(countURL)
    const waiting = await keys(page); expect(waiting[before]).toBeDefined(); expect(waiting[`cratedesk-shell-${next}`]).toBeDefined()
    await page.close()
    const after = await context.newPage(); await after.goto(countURL); await controlled(after)
    await expect.poll(async () => Object.keys(await keys(after)).filter(k => k.startsWith('cratedesk-shell-'))).toEqual([`cratedesk-shell-${next}`])
    expect((await keys(after))['unrelated-origin-cache']).toEqual(['/sentinel'])
    await context.unrouteAll(); await context.setOffline(true); await after.reload(); await expect(after.getByRole('heading', { name: 'Inventur', exact: true })).toBeVisible()
  } finally { writeFileSync(file, original) }
})

test('an online start shows the current server version, a failing server falls back to the stored shell', async ({ context, page }) => {
  await fixture(context); await page.goto(countURL); await controlled(page)
  const file = resolve('dist/index.html'), original = readFileSync(file, 'utf8')
  try {
    writeFileSync(file, original.replace('</head>', '<meta name="release-probe" content="new"></head>'))
    await page.reload(); await expect(page.locator('meta[name="release-probe"]')).toHaveCount(1)
  } finally { writeFileSync(file, original) }
  let failures = 0
  await context.route(url => url.pathname === '/inventory', route => { failures += 1; return route.fulfill({ status: 502, contentType: 'text/html', body: '<h1>Bad gateway</h1>' }) })
  await page.reload(); await expect(page.getByRole('heading', { name: 'Inventur', exact: true })).toBeVisible(); await expect(page.getByText('Bad gateway')).toHaveCount(0)
  expect(failures).toBeGreaterThan(0)
})

test('reloading the only open tab hands over to the new worker without a forced reload', async ({ context, page }) => {
  await fixture(context); await page.goto(countURL); await controlled(page)
  const file = resolve('dist/sw.js'), original = readFileSync(file, 'utf8'), next = 'handover-test-' + Date.now()
  try {
    writeFileSync(file, original.replace(/const BUILD = '[^']+';/, `const BUILD = '${next}';`))
    let loads = 0; page.on('load', () => { loads += 1 })
    await page.reload()
    await expect.poll(async () => Object.keys(await keys(page)).filter(k => k.startsWith('cratedesk-shell-'))).toEqual([`cratedesk-shell-${next}`])
    await expect(page.getByRole('heading', { name: 'Inventur', exact: true })).toBeVisible(); expect(loads).toBe(1)
  } finally { writeFileSync(file, original) }
})
