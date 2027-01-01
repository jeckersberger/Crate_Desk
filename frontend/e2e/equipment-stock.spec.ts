import { test, expect, type Page } from '@playwright/test'
import type { EquipmentStock, StockReceipt } from '../src/types/equipmentStock'
const equipmentId = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const tenantId = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const actorId = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const queueKey = `equipment-stock-write:${tenantId}:${actorId}:${equipmentId}`
const token = (role = 'manager') => `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenantId, sub: actorId, role })).toString('base64')}.fixture`

async function fixture(page: Page, mode = '') {
  const writes: { key: string; body: Record<string, unknown> }[] = []
  let stock: EquipmentStock = { equipment_id: equipmentId, stock_revision: 3, quantity_total: 12, quantity_available: 7, quantity_blocked: 2,
    quantity_outstanding: 3, quantity_in_transit: 0, prepared_remaining: 2, condition: 'good', status: 'available', is_active: true, reconciliation_required: false, conflicts: [] }
  if (mode === 'transit') stock = { ...stock, quantity_total: 17, quantity_in_transit: 5 }
  if (mode === 'legacy') stock = { ...stock, condition: 'poor', reconciliation_required: true, conflicts: [{ code: 'legacy', message: 'Altbestand ausdrücklich prüfen', required: 12, available: 7 }] }
  if (mode === 'negative') stock = { ...stock, quantity_available: -1, quantity_total: 4, reconciliation_required: true }
  if (mode === 'located-repair') stock = { ...stock, locations: [{ location_id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', quantity_available: 7, quantity_blocked: 2 }], unassigned_available: 0, unassigned_blocked: 0 }
  const receipts: StockReceipt[] = mode === 'count-history' ? [{ operation_id: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd', action: 'count_completed', reason: 'Monatsinventur geprüft', actor_id: actorId, accepted_at: '2026-09-28T12:00:00Z', before: structuredClone(stock), after: structuredClone(stock) }] :
    mode === 'rental-history' ? [{ operation_id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', action: 'checkout', reason: 'Ausgabe an Testprojekt', actor_id: actorId, accepted_at: '2026-10-04T13:42:00Z',
      before: { ...structuredClone(stock), stock_revision: 2, quantity_available: 8, quantity_outstanding: 2 }, after: structuredClone(stock) }] : []
  let held: (() => void) | undefined
  let waiting = false
  await page.addInitScript(({ tenantId, actorId, token }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token, refreshToken: 'fixture-refresh', tenantId, isAuthenticated: true, user: { id: actorId, email: 'fixture@example.invalid', name: 'Testlager' },
    } }))
  }, { tenantId, actorId, token: token(mode === 'viewer' ? 'user' : 'manager') })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), path = new URL(request.url()).pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === `/api/v1/equipment/${equipmentId}`) return reply({ id: equipmentId, tenant_id: tenantId, name: 'Testlager · LED Scheinwerfer', sku: 'TEST-LED', status: 'available', condition: 'good', category_id: '', tags: [], created_at: '2026-09-01T10:00:00Z', updated_at: '2026-09-19T10:00:00Z' })
    if (path.endsWith('/stock')) {
      if (mode === 'reload-fails' && writes.length) return reply(null, 503)
      return reply(mode === 'bad-read' ? { ...stock, quantity_available: null } : stock)
    }
    if (path === '/api/v1/locations') return route.fulfill({ json: { data: [{ id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', code: 'Werkstatt-01', tenant_id: tenantId, is_active: true }], error: null, meta: { page: 1, per_page: 100, total: 1 } } })
    if (path.endsWith('/location-history')) return reply([])
    if (path.endsWith('/stock-history')) return reply(receipts.map(result => ({ actor_id: result.actor_id, reason: result.reason, result })))
    if (path.endsWith('/stock-commands')) {
      const body: Record<string, unknown> = request.postDataJSON(), key = request.headers()['idempotency-key']
      writes.push({ key, body })
      if (mode === 'conflict') return route.fulfill({ status: 409, json: { error: { message: 'Vorbereitete Menge übersteigt den gezählten Bestand.' } } })
      let result = receipts.find(receipt => receipt.operation_id === key)
      if (!result) {
        const before = structuredClone(stock)
        stock = body.action === 'release_repaired' ? { ...stock, quantity_available: stock.quantity_available + Number(body.quantity), quantity_blocked: stock.quantity_blocked - Number(body.quantity) } :
          { ...stock, quantity_total: Number(body.quantity_total), quantity_available: Number(body.quantity_available), quantity_blocked: Number(body.quantity_blocked), condition: String(body.condition),
            status: body.service_state === 'maintenance' ? 'in_maintenance' : body.service_state === 'retired' ? 'retired' : 'available' }
        if (mode === 'located-repair') stock = { ...stock, locations: [{ location_id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', quantity_available: stock.quantity_available, quantity_blocked: stock.quantity_blocked }] }
        stock = { ...stock, stock_revision: stock.stock_revision + 1, reconciliation_required: false, conflicts: [] }
        if (mode === 'shortage') stock.conflicts = [{ code: 'PREPARED_STOCK_SHORTAGE', message: 'Vorbereitetes Material überschreitet den Lagerbestand; Packlisten prüfen.', required: 2, available: stock.quantity_available }]
        result = { operation_id: key, action: body.action === 'release_repaired' ? 'release_repaired' : 'reconcile_stock', reason: String(body.reason), actor_id: actorId,
          accepted_at: '2026-10-01T10:00:00Z', before, after: structuredClone(stock) }
        receipts.push(result)
      }
      if (mode === 'lost' && writes.length === 1) {
        stock = { ...stock, stock_revision: stock.stock_revision + 1, quantity_total: stock.quantity_total + 1, quantity_available: stock.quantity_available + 1 }
        return route.abort('failed')
      }
      if (mode === 'race') { waiting = true; await new Promise<void>(resolve => { held = resolve }) }
      if (mode === 'bad-ack') return reply({ ...result, reason: 'anderer Grund' })
      return reply(result)
    }
    return reply([])
  })
  await page.goto('/equipment/' + equipmentId)
  const panel = page.getByRole('region', { name: 'Bestand prüfen' })
  await expect(panel).toBeVisible()
  return { panel, writes, waiting: () => waiting, release: () => held?.() }
}
async function openEditor(page: Page) { await page.getByText('Bestand prüfen / nach Reparatur freigeben', { exact: true }).click() }
async function correction(page: Page) {
  await openEditor(page)
  await page.getByLabel('Gezählt verfügbar').fill('6')
  await page.getByLabel('Gezählt gesperrt').fill('3')
  await page.getByLabel('Grund / Prüfvermerk').fill('Zählung im Testlager')
  await page.getByLabel('Ich habe verfügbare').check()
}
test('explicit count confirmation sends full immutable scope and shows journal; responsive views', async ({ page }) => {
  const { panel, writes } = await fixture(page)
  await correction(page)
  await page.getByLabel('Ich habe verfügbare').uncheck()
  await expect(page.getByRole('button', { name: 'Geprüften Bestand bestätigen' })).toBeDisabled()
  await page.getByLabel('Ich habe verfügbare').check()
  await expect(page.getByRole('button', { name: 'Geprüften Bestand bestätigen' })).toBeEnabled()
  await page.setViewportSize({ width: 1440, height: 1100 })
  await page.evaluate(() => window.scrollTo(0, 0))
  await page.screenshot({ path: test.info().outputPath('cratedesk-stock-desktop.png') })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.screenshot({ path: test.info().outputPath('cratedesk-stock-mobile.png'), fullPage: true })
  await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect(panel.getByRole('status')).toContainText('Bestandsänderung bestätigt')
  expect(writes[0].body).toEqual({ action: 'reconcile_stock', expected_revision: 3, quantity_total: 12, quantity_available: 6, quantity_blocked: 3, condition: 'good', service_state: 'ready', reason: 'Zählung im Testlager' })
  await panel.getByText('Bestandshistorie (1)').click()
  await expect(panel.getByRole('cell', { name: '7 → 6' })).toBeVisible()
})
test('repair releases explicit quantity while total and outstanding stay fixed', async ({ page }) => {
  const { panel, writes } = await fixture(page)
  await openEditor(page); await page.getByLabel('Bestandsaktion').selectOption('release')
  await page.getByLabel('Reparierte Menge').fill('2'); await page.getByLabel('Grund / Prüfvermerk').fill('Reparatur geprüft')
  await page.getByRole('button', { name: 'Reparaturfreigabe bestätigen' }).click()
  await expect(panel.getByRole('status')).toBeVisible()
  expect(writes[0].body).toEqual({ action: 'release_repaired', expected_revision: 3, quantity: 2, reason: 'Reparatur geprüft' })
  await expect(panel.locator('.stockCounts div').filter({ hasText: 'Verfügbar' }).locator('dd')).toHaveText('9')
  await expect(panel.locator('.stockCounts div').filter({ hasText: 'Ausgegeben' }).locator('dd')).toHaveText('3')
})
test('lost response reload retries identical command and displays fresh snapshot rather than receipt', async ({ page }) => {
  const { panel, writes } = await fixture(page, 'lost'); await correction(page)
  await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect(page.getByRole('button', { name: 'Bestandsänderung erneut senden' })).toBeVisible()
  await page.reload()
  await page.getByRole('button', { name: 'Bestandsänderung erneut senden' }).click()
  await expect(panel.getByRole('status')).toBeVisible()
  expect(writes).toHaveLength(2); expect(writes[1]).toEqual(writes[0])
  await expect(panel.locator('.stockCounts div').filter({ has: page.locator('dt', { hasText: 'Gesamt' }) }).locator('dd')).toHaveText('13')
})
test('malformed acknowledgement keeps command frozen and blocks changes', async ({ page }) => {
  await fixture(page, 'bad-ack'); await correction(page); await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect(page.getByRole('button', { name: 'Bestandsänderung erneut senden' })).toBeVisible()
  await expect(page.getByLabel('Gezählt verfügbar')).toBeDisabled()
  expect(await page.evaluate(key => !!localStorage.getItem(key), queueKey)).toBe(true)
})
test('capacity conflict surfaces and reload is available without uncertain retry', async ({ page }) => {
  await fixture(page, 'conflict'); await correction(page); await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect(page.getByText('Vorbereitete Menge übersteigt den gezählten Bestand.', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Bestandsänderung erneut senden' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Bestand neu laden' })).toBeEnabled()
})
test('missing snapshot numbers never invent stock', async ({ page }) => {
  const { panel } = await fixture(page, 'bad-read')
  await expect(panel.getByRole('alert')).toContainText('erfolgreich neu geladen')
  await expect(panel.locator('.stockCounts')).toHaveCount(0)
})
test('accepted command with failed refresh blocks further mutations', async ({ page }) => {
  await fixture(page, 'reload-fails'); await correction(page); await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect(page.getByText('Vor weiterer Änderung müssen aktueller Bestand und Historie erfolgreich neu geladen werden.', { exact: false })).toBeVisible()
  await expect(page.getByLabel('Gezählt verfügbar')).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Bestandsänderung erneut senden' })).toHaveCount(0)
})
test('ordinary user sees stock and history without mutation controls', async ({ page }) => {
  const { panel } = await fixture(page, 'viewer')
  await expect(panel.locator('.stockCounts')).toBeVisible()
  await expect(panel.getByText('Bestand prüfen / nach Reparatur freigeben', { exact: true })).toHaveCount(0)
})
test('legacy condition is displayed and requires explicit choice before reconciliation', async ({ page }) => {
  const { panel } = await fixture(page, 'legacy'); await correction(page)
  await expect(panel.getByText('Ungeprüfter Zustand: poor', { exact: false })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Geprüften Bestand bestätigen' })).toBeDisabled()
  await page.getByLabel('Geprüfter Gesamtzustand').selectOption('good')
  await page.getByLabel('Ich habe verfügbare').check()
  await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect(panel.getByRole('status')).toBeVisible()
})
test('account switch while acknowledgement waits preserves old owner pending command', async ({ page }) => {
  const harness = await fixture(page, 'race'); await correction(page)
  await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect.poll(harness.waiting).toBe(true)
  await page.evaluate(async ({ tenantId }) => {
    const load = (path: string) => import(path)
    const { useAuthStore } = await load('/src/stores/authStore.ts')
    const userId = '831388f5-118a-4183-b915-b673c5138ac3'
    const otherToken = `fixture.${btoa(JSON.stringify({ tenant_id: tenantId, sub: userId, role: 'user' }))}.fixture`
    useAuthStore.getState().login(otherToken, 'fixture-other-refresh', { id: userId, name: 'Other', email: 'other@example.invalid' })
  }, { tenantId })
  harness.release()
  await expect(page.getByText('Bestandsänderungen können Administratoren und Manager bestätigen.')).toBeVisible()
  expect(await page.evaluate(key => !!localStorage.getItem(key), queueKey)).toBe(true)
  expect(harness.writes).toHaveLength(1)
})
test('negative legacy snapshot remains visible and can be explicitly reconciled', async ({ page }) => {
  const { panel } = await fixture(page, 'negative')
  await expect(panel.locator('.stockCounts div').filter({ hasText: 'Verfügbar' }).locator('dd')).toHaveText('-1')
  await correction(page); await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect(panel.getByRole('status')).toBeVisible()
  await expect(panel.locator('.stockCounts div').filter({ hasText: 'Verfügbar' }).locator('dd')).toHaveText('6')
})
test('accepted physical count exposes remaining packing shortage without inventing resolution', async ({ page }) => {
  const { panel } = await fixture(page, 'shortage'); await correction(page)
  await page.getByLabel('Gezählt verfügbar').fill('1'); await page.getByLabel('Gezählt gesperrt').fill('8'); await page.getByLabel('Ich habe verfügbare').check()
  await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click()
  await expect(panel.getByRole('status')).toBeVisible()
  await expect(panel.getByLabel('Bestandskonflikte')).toContainText('Packlisten prüfen')
  await expect(panel.locator('.stockCounts div').filter({ hasText: 'Verfügbar' }).locator('dd')).toHaveText('1')
})

test('equipment listing preserves backend pagination and opens stock from page two', async ({ page }) => {
  await fixture(page)
  const queries: string[] = []
  await page.route('**/api/v1/equipment?*', route => {
    const url = new URL(route.request().url()); queries.push(url.search)
    const current = Number(url.searchParams.get('page'))
    return route.fulfill({ json: { data: [{ id: equipmentId, tenant_id: tenantId, updated_at: '2026-09-19T10:00:00Z', name: `Testlager Seite ${current}`, sku: 'TEST', status: 'available', condition: 'good' }], error: null, meta: { page: current, per_page: 20, total: 21 } } })
  })
  await page.goto('/equipment/items')
  await expect(page.getByText('Seite 1 von 2')).toBeVisible()
  await page.getByRole('button', { name: 'Nächste', exact: true }).click()
  await expect(page.getByText('Seite 2 von 2')).toBeVisible()
  await page.getByRole('cell', { name: 'Testlager Seite 2' }).first().click()
  await expect(page.getByRole('region', { name: 'Bestand prüfen' })).toBeVisible()
  expect(queries.some(query => new URLSearchParams(query).get('page') === '2')).toBe(true)
  // per_page=1 fragt nur die Anzahl für die Navigation ab.
  expect(queries.every(query => ['1', '20', '100'].includes(new URLSearchParams(query).get('per_page') || '') && !new URLSearchParams(query).has('offset') && !new URLSearchParams(query).has('limit'))).toBe(true)
})

test('equipment name is an exact accessible detail link without a fake sort control', async ({ page }) => {
  await fixture(page)
  const firstId = '1158322d-d085-4cfd-b203-4bd8f2e65daf'
  const secondId = '058a02c5-67a0-453d-b9a7-bdcac5d0e2b7'
  await page.route('**/api/v1/equipment?*', route => route.fulfill({ json: { data: [
    { id: firstId, tenant_id: tenantId, updated_at: '2026-09-19T10:00:00Z', name: 'Gerät Eins', sku: 'ONE', status: 'available', condition: 'good' },
    { id: secondId, tenant_id: tenantId, updated_at: '2026-09-19T10:00:00Z', name: 'Gerät Zwei', sku: 'TWO', status: 'available', condition: 'good' },
  ], error: null, meta: { page: 1, per_page: 20, total: 2 } } }))
  await page.route(`**/api/v1/equipment/${secondId}`, route => route.fulfill({ json: { data: {
    id: secondId, tenant_id: tenantId, updated_at: '2026-09-19T10:00:00Z', created_at: '2026-09-01T10:00:00Z',
    name: 'Gerät Zwei', sku: 'TWO', status: 'available', condition: 'good', category_id: '', tags: [],
  }, error: null } }))
  await page.goto('/equipment/items')
  await expect(page.getByRole('columnheader', { name: 'NAME' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'NAME' })).toHaveCount(0)
  const link = page.getByRole('link', { name: 'Gerät Zwei', exact: true })
  await expect(link).toHaveAttribute('href', `/equipment/${secondId}`)
  await link.press('Enter')
  await expect(page).toHaveURL(`/equipment/${secondId}`)
  await expect(page.getByRole('heading', { name: 'Gerät Zwei', exact: true })).toBeVisible()
})

test('equipment search sends page parameters and preserves actual result total', async ({ page }) => {
  await fixture(page)
  let query = new URLSearchParams()
  await page.route('**/api/v1/equipment?*', route => {
    query = new URL(route.request().url()).searchParams
    if (!query.get('search')) return route.fulfill({ json: { data: [], error: null, meta: { page: 1, per_page: 20, total: 0 } } })
    return route.fulfill({ json: { data: [{ id: equipmentId, tenant_id: tenantId, updated_at: '2026-09-19T10:00:00Z', name: 'Gesuchter Scheinwerfer', sku: 'TEST', status: 'available', condition: 'good' }], error: null, meta: { page: 1, per_page: 20, total: 42 } } })
  })
  await page.goto('/equipment/items')
  await page.getByLabel('Geräte suchen').fill('Scheinwerfer')
  await expect(page.getByText('Seite 1 von 3')).toBeVisible()
  expect(Object.fromEntries(query)).toEqual({ search: 'Scheinwerfer', search_sku: 'true', page: '1', per_page: '20' })
})

test('empty equipment list accepts Go omitted zero total', async ({ page }) => {
  await fixture(page)
  await page.route('**/api/v1/equipment?*', route => route.fulfill({ json: { data: [], error: null, meta: { page: 1, per_page: 20 } } }))
  const result = await page.evaluate(async () => {
    const load = (path: string) => import(path)
    const { equipmentApi } = await load('/src/services/api.ts')
    return equipmentApi.list()
  })
  expect(result).toEqual({ data: [], total: 0, limit: 20, offset: 0 })
})

test('nonempty equipment list still rejects missing total', async ({ page }) => {
  await fixture(page)
  await page.route('**/api/v1/equipment?*', route => route.fulfill({ json: { data: [{ id: equipmentId, name: 'Test item' }], error: null, meta: { page: 1, per_page: 20 } } }))
  const rejected = await page.evaluate(async () => {
    const load = (path: string) => import(path)
    const { equipmentApi } = await load('/src/services/api.ts')
    try { await equipmentApi.list(); return false } catch { return true }
  })
  expect(rejected).toBe(true)
})

test('repair chooses the blocked physical source and preserves assignments', async ({ page }) => {
  const { writes, panel } = await fixture(page, 'located-repair')
  await openEditor(page)
  await page.getByLabel('Bestandsaktion').selectOption('release')
  await page.getByLabel('Reparatur aus Lagerort').selectOption('aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa')
  await page.getByLabel('Reparierte Menge').fill('1')
  await page.getByLabel('Grund / Prüfvermerk').fill('Funktionsprüfung Werkstatt')
  await page.getByRole('button', { name: 'Reparaturfreigabe bestätigen' }).click()
  await expect(panel.getByRole('status')).toBeVisible()
  expect(writes[0].body).toMatchObject({ source_location_id: 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', quantity: 1 })
})

test('count completion history renders its actual action', async ({ page }) => { const { panel } = await fixture(page, 'count-history'); await panel.getByText('Bestandshistorie (1)').click(); await expect(panel.getByRole('cell', { name: /Inventur abgeschlossen/ })).toBeVisible() })

test('scanner checkout is visible in stock history', async ({ page }) => { const { panel } = await fixture(page, 'rental-history'); await panel.getByText('Bestandshistorie (1)').click(); await expect(panel.getByRole('cell', { name: /Projekt-Ausgabe/ })).toBeVisible(); await expect(panel.getByRole('cell', { name: /Ausgabe an Testprojekt/ })).toBeVisible() })

test('stock correction preserves goods in transit in total and receipt proof', async ({ page }) => { const { panel, writes } = await fixture(page, 'transit'); await correction(page); await page.getByRole('button', { name: 'Geprüften Bestand bestätigen' }).click(); await expect(panel.getByRole('status')).toBeVisible(); expect(writes[0].body.quantity_total).toBe(17); await expect(panel.locator('.stockCounts div').filter({ hasText: 'Im Transport' }).locator('dd')).toHaveText('5') })
