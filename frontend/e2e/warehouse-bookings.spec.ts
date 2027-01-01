import { test, expect, type Page } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { fixture, equipmentId, location } from './warehouse-bookings.fixture'
async function fill(page: Page, action = 'receive_stock', condition = 'good') {
  await expect(page.getByRole('heading', { name: 'Testdaten Artikel 001', exact: true })).toBeVisible()
  await page.getByRole('combobox', { name: 'Buchungsart', exact: true }).selectOption(action)
  await page.getByRole('combobox', { name: action === 'receive_stock' ? 'Zielort' : 'Schadensort', exact: true }).selectOption(location)
  await page.getByLabel('Menge', { exact: true }).fill('3')
  await page.getByLabel('Zustand dieser Menge').selectOption(condition)
  await page.getByLabel('Belegreferenz', { exact: true }).fill('LS-2026-17')
  await page.getByLabel('Grund', { exact: true }).fill('Testdaten: Lieferung oder Schaden geprüft')
  await page.getByRole('button', { name: 'Buchung prüfen', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Buchungsvorschau' })).toContainText('3 Stück bestätigen')
}
async function send(page: Page) { await page.getByRole('button', { name: 'Verbindlich buchen', exact: true }).click() }
for (const [action, condition, total, available, blocked] of [['receive_stock', 'good', 18, 12, 2], ['receive_stock', 'damaged', 18, 9, 5], ['block_stock', 'damaged', 15, 6, 5]] as const) test(`${action}/${condition} previews and confirms exact physical quantities`, async ({ page }) => {
  const f = await fixture(page); await fill(page, action, condition); expect(f.writes).toHaveLength(0); await send(page)
  await expect(page.getByRole('region', { name: 'Bestätigter Buchungsbeleg' })).toBeVisible()
  expect(f.stock()).toMatchObject({ quantity_total: total, quantity_available: available, quantity_blocked: blocked, quantity_outstanding: 3, quantity_in_transit: 1, prepared_remaining: 2, condition: 'good' })
  expect(f.writes).toHaveLength(1)
})
test('article selection pages retain selected identity and barcode never supplies quantity', async ({ page }) => {
  const f = await fixture(page); await page.getByText('Artikel hinzufügen', { exact: true }).click(); await page.getByRole('button', { name: 'Nächste Artikelseite' }).click(); await page.getByRole('button', { name: 'Testdaten Artikel 026 hinzufügen', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Testdaten Artikel 026', exact: true })).toBeVisible()
  expect(f.reads.some(u => u.searchParams.get('page') === '2' && u.searchParams.get('per_page') === '25')).toBe(true)
  await page.getByLabel('Artikel suchen', { exact: true }).fill('Testdaten Artikel 030'); await expect(page.getByRole('heading', { name: 'Testdaten Artikel 026', exact: true })).toBeVisible()
  await page.getByLabel('Artikelkennung', { exact: true }).fill('BC-1'); await page.getByRole('button', { name: 'Artikel erkennen' }).click(); await expect(page.getByLabel('Menge', { exact: true })).toHaveValue(''); await expect(page.getByLabel('Artikelkennung', { exact: true })).toHaveValue(''); await expect(page.getByLabel('Artikelkennung', { exact: true })).toBeFocused()
})
test('lost response reload replays the identical immutable operation once', async ({ page }) => {
  const f = await fixture(page, 'lost'); await fill(page); await send(page); await expect(page.getByRole('button', { name: 'Identischen Auftrag erneut senden' })).toBeEnabled(); await page.reload(); await page.getByRole('button', { name: 'Identischen Auftrag erneut senden' }).click(); await expect(page.getByRole('region', { name: 'Bestätigter Buchungsbeleg' })).toBeVisible(); expect(f.writes).toHaveLength(2); expect(f.writes[1]).toEqual(f.writes[0]); expect(f.stock().quantity_total).toBe(18)
})
test('accepted receipt survives failed refresh and cold API outage without another write', async ({ page }) => {
  const f = await fixture(page, 'refresh-failed'); await fill(page); await send(page); await expect(page.getByRole('region', { name: 'Bestätigter Buchungsbeleg' })).toBeVisible(); await page.reload(); await expect(page.getByRole('region', { name: 'Bestätigter Buchungsbeleg' })).toBeVisible(); expect(f.writes).toHaveLength(1)
})
for (const mode of ['wrong-hash', 'wrong-delta']) test(`${mode} never clears pending`, async ({ page }) => { await fixture(page, mode); await fill(page); await send(page); await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toBeVisible(); await expect(page.getByRole('region', { name: 'Bestätigter Buchungsbeleg' })).toHaveCount(0) })
for (const mode of ['cancel', 'resolve-wrong', 'resolve-lost', 'lost']) test(`authoritative resolution ${mode} preserves exact command`, async ({ page }) => {
  const f = await fixture(page, mode); await fill(page); await send(page); await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toBeVisible(); await page.getByRole('button', { name: 'Auftrag verbindlich klären' }).click(); await expect(page.getByRole('dialog', { name: 'Offenen Auftrag klären' })).toBeVisible(); await page.getByRole('button', { name: 'Auftrag jetzt klären' }).click()
  if (mode === 'resolve-lost') { await expect.poll(() => f.resolves.length).toBe(1); await page.reload(); await page.getByRole('button', { name: 'Identischen Auftrag erneut senden' }).click(); await expect.poll(() => f.resolves.length).toBe(2); expect(f.resolves[1]).toEqual(f.resolves[0]); expect(f.writes).toHaveLength(1) }
  if (mode === 'resolve-wrong') await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toBeVisible()
  else { await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toHaveCount(0); if (mode === 'lost') await expect(page.getByRole('region', { name: 'Bestätigter Buchungsbeleg' })).toBeVisible(); else await expect(page.getByLabel('Menge', { exact: true })).toHaveValue('3') }
  await expect.poll(() => f.resolves.length).toBeGreaterThan(0); expect(f.resolves[0]).toEqual(f.writes[0])
})
test('prepared planning changes without physical revision do not reject a valid receipt', async ({ page }) => { await fixture(page, 'planning'); await fill(page); await send(page); await expect(page.getByRole('region', { name: 'Bestätigter Buchungsbeleg' })).toBeVisible() })
test('cold offline working copy can be found without a query and edited', async ({ page }) => {
  const f = await fixture(page); await fill(page); f.failReads(); await page.goto('/warehouse/bookings'); await page.getByRole('button', { name: 'Testdaten Artikel 001 fortsetzen' }).click(); await expect(page.getByText('Lokale Arbeitskopie vom', { exact: false })).toBeVisible(); await expect(page.getByLabel('Menge', { exact: true })).toHaveValue('3'); await page.getByLabel('Menge', { exact: true }).fill('4'); await expect.poll(() => page.evaluate(() => JSON.stringify(localStorage))).toMatch(/quantity\W+4\W/); await page.reload(); await expect(page.getByLabel('Menge', { exact: true })).toHaveValue('4')
})
test('two windows cannot replace a dirty draft silently', async ({ page, context }) => {
  const f = await fixture(page); await expect(page.getByLabel('Menge', { exact: true })).toBeVisible(); const other = await context.newPage(); await other.route('**/api/v1/**', f.handler); await other.goto(`/warehouse/bookings?equipment=${equipmentId()}`); await expect(other.getByLabel('Menge', { exact: true })).toBeVisible(); await page.getByLabel('Menge', { exact: true }).fill('3'); await other.getByLabel('Menge', { exact: true }).fill('9'); await expect(other.getByText('Der Entwurf wurde in einem anderen Fenster geändert.', { exact: false })).toBeVisible(); await other.close()
})
test('account change removes old pending controls and blocks replay', async ({ page }) => {
  const f = await fixture(page, 'lost'); await fill(page); await send(page); await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toBeVisible(); await page.evaluate(async () => { const load = (p: string) => import(p), { useAuthStore } = await load('/src/stores/authStore.ts'); useAuthStore.setState({ sessionId: 'changed', user: { id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', name: 'Anderes Konto', email: 'other@example.invalid' } }) }); await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toHaveCount(0); expect(f.writes).toHaveLength(1)
})
test('desktop and mobile show labelled warehouse fixture', async ({ page }) => { await fixture(page); await fill(page, 'block_stock', 'damaged'); await page.setViewportSize({ width: 1440, height: 1100 }); await page.screenshot({ path: test.info().outputPath('cratedesk-warehouse-bookings-desktop.png'), fullPage: true }); await page.setViewportSize({ width: 390, height: 844 }); await page.screenshot({ path: test.info().outputPath('cratedesk-warehouse-bookings-mobile.png'), fullPage: true }) })

test('actual Go warehouse JSON passes exact manifest and operation proof', async ({ page }) => {
  test.skip(!process.env.WAREHOUSE_WIRE_FIXTURE, 'Optional real Go fixture supplied by integration gate')
  const wire = JSON.parse(readFileSync(process.env.WAREHOUSE_WIRE_FIXTURE!, 'utf8'))
  await fixture(page)
  const result = await page.evaluate(async w => {
    const load = (path: string) => import(path), { verifyWarehouseReceipt } = await load('/src/services/warehouseBookingProof.ts'), { parseWarehouseResolution } = await load('/src/services/warehouseBookings.ts')
    const receipt = w.receipt, scope = { tenantId: receipt.tenant_id, userId: receipt.actor_id }
    await verifyWarehouseReceipt(scope, receipt.before, w.command, receipt)
    await verifyWarehouseReceipt(scope, w.damage_receipt.before, w.damage_command, w.damage_receipt)
    await parseWarehouseResolution(scope, receipt.equipment_id, { before: receipt.before, command: w.command, resolving: true }, w.resolution)
    return true
  }, wire)
  expect(result).toBe(true)
})
test('local storage failure prevents any booking request', async ({ page }) => {
  const f = await fixture(page); await fill(page)
  await page.evaluate(() => { const original = Storage.prototype.setItem; Storage.prototype.setItem = function(key, value) { if (key.startsWith('warehouse-booking:') && key.includes(':pending:')) throw new Error('Test: Speicher voll'); return original.call(this, key, value) } })
  await send(page); await expect(page.getByText('Test: Speicher voll', { exact: false })).toBeVisible(); expect(f.writes).toHaveLength(0)
})
test('two tabs retry one pending operation under the same Web Lock', async ({ page, context }) => {
  const f = await fixture(page, 'lost'); await fill(page); await send(page); await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toBeVisible()
  const other = await context.newPage(); await other.route('**/api/v1/**', f.handler); await other.goto(`/warehouse/bookings?equipment=${equipmentId()}`); await expect(other.getByRole('region', { name: 'Offener Buchungsauftrag' })).toBeVisible()
  const retry = (p: Page) => p.evaluate(async id => { const load = (path: string) => import(path), { warehouseBookings } = await load('/src/services/warehouseBookings.ts'), { captureCountSelection } = await load('/src/services/countEquipment.ts'); return warehouseBookings.retry(captureCountSelection(), id) }, equipmentId())
  await Promise.all([retry(page), retry(other)]); expect(f.writes).toHaveLength(2); expect(f.writes[0]).toEqual(f.writes[1]); expect(f.stock().quantity_total).toBe(18); await other.close()
})
test('server switch cannot replay a captured pending operation', async ({ page }) => {
  const f = await fixture(page, 'lost'); await fill(page); await send(page); await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toBeVisible()
  const error = await page.evaluate(async id => { const load = (p: string) => import(p), { api } = await load('/src/services/api.ts'), { warehouseBookings } = await load('/src/services/warehouseBookings.ts'), { captureCountSelection } = await load('/src/services/countEquipment.ts'); const scope = captureCountSelection(); api.defaults.baseURL = 'https://other-server.example.invalid'; try { await warehouseBookings.retry(scope, id); return '' } catch (e) { return String(e) } }, equipmentId())
  expect(error).toContain('Server wurde gewechselt'); expect(f.writes).toHaveLength(1)
})
test('an article 404 does not hide recovery for an uncertain operation', async ({ page }) => {
  const f = await fixture(page, 'cancel'); await fill(page); await send(page); await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toBeVisible()
  await page.route(`**/api/v1/equipment/${equipmentId()}`, route => route.fulfill({ status: 404, json: { error: { message: 'not found' } } })); await page.reload(); await expect(page.getByRole('button', { name: 'Auftrag verbindlich klären' })).toBeVisible(); await page.getByRole('button', { name: 'Auftrag verbindlich klären' }).click(); await page.getByRole('button', { name: 'Auftrag jetzt klären' }).click(); await expect.poll(() => f.resolves.length).toBe(1); await expect(page.getByRole('region', { name: 'Offener Buchungsauftrag' })).toHaveCount(0)
})
test('online barcode reassignment uses current server identity instead of cached match', async ({ page }) => {
  await fixture(page); await expect(page.getByRole('heading', { name: 'Testdaten Artikel 001', exact: true })).toBeVisible()
  await page.route('**/api/v1/scan/resolve/BC-1?kind=barcode', route => route.fulfill({ json: { data: { id: equipmentId(2), tenant_id: '0c6a593d-f172-4d54-88be-a2608cfdf64c', name: 'Testdaten Artikel 002', barcode: 'BC-1' }, error: null } }))
  await page.getByLabel('Artikelkennung', { exact: true }).fill('BC-1'); await page.getByRole('button', { name: 'Artikel erkennen' }).click(); await expect(page.getByRole('heading', { name: 'Testdaten Artikel 002', exact: true })).toBeVisible()
})
test('a stale preview cannot book over another windows newer draft', async ({ page, context }) => {
  const f = await fixture(page); await fill(page)
  const other = await context.newPage(); await other.route('**/api/v1/**', f.handler); await other.goto(`/warehouse/bookings?equipment=${equipmentId()}`)
  await other.getByLabel('Menge', { exact: true }).fill('4'); await expect(other.getByText('Entwurf wird lokal gespeichert…')).toHaveCount(0)
  await send(page); await expect(page.getByText('Der gespeicherte Entwurf wurde geändert.', { exact: false })).toBeVisible(); expect(f.writes).toHaveLength(0); await other.close()
})
