import { test, expect, type Page } from '@playwright/test'
import { createHash } from 'node:crypto'
const project = '79a11691-c9bb-412f-8b7e-ad300ce68f42', equipment = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', allocation = '57fbf523-cd31-4468-8f22-d28ef00c9b68'
const locationA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', locationB = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'
const listId = '2a828f02-360c-48da-a99a-55cf40b6909c', itemId = '3a828f02-360c-48da-a99a-55cf40b6909c'
function uuid(key: string, prefix: string) {
  const bytes = createHash('sha1').update(Buffer.from(tenant.replace(/-/g, ''), 'hex')).update(prefix + key).digest().subarray(0, 16)
  bytes[6] = (bytes[6] & 15) | 80; bytes[8] = (bytes[8] & 63) | 128
  const hex = bytes.toString('hex'); return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}
async function fixture(page: Page, mode = '') {
  const writes: { key: string; body: Record<string, unknown> }[] = []
  let header = { id: listId, project_id: project, name: 'Transport A', status: 'draft', operation_id: '' }
  let row = { id: itemId, packlist_id: listId, equipment_id: equipment, allocation_id: allocation, packing_revision: 1,
    quantity_planned: 5, quantity_packed: 0, quantity_checked_out: 0, quantity_returned: 0, quantity_damaged: 0, outstanding: 0,
    reconciliation_required: mode === 'legacy', status: 'planned', source_kind: 'reservation', operation_id: '' }
  if (['lost-move', 'wrong-location', 'legacy-ack', 'refresh-fails', 'inactive', 'legacy-pending'].includes(mode)) row = { ...row, quantity_packed: 4 }
  let hasList = mode !== 'create', hasItem = mode !== 'create'
  const receipts = new Map<string, unknown>()
  await page.addInitScript(({ tenant }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: 'fixture', refreshToken: 'fixture-refresh', isAuthenticated: true, tenantId: tenant,
      user: { id: '4e0db0a2-7fe1-4369-b216-8080161ae10d', name: 'Test', email: 'test@example.invalid' } } }))
  }, { tenant })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), path = new URL(request.url()).pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['projects', 'warehouse'])
    if (path === `/api/v1/projects/${project}`) return reply({ id: project, name: 'Lagerauftrag', status: 'confirmed', start_date: '2026-10-01', end_date: '2026-10-02' })
    if (path === `/api/v1/projects/${project}/equipment`) return reply([{ id: allocation, project_id: project, equipment_id: equipment, quantity: 5, checked_out: row.quantity_checked_out, returned: row.quantity_returned, returned_damaged: row.quantity_damaged, outstanding: row.outstanding, status: 'planned', source_kind: 'reservation' }])
    if (path === `/api/v1/equipment/${equipment}`) return reply({ id: equipment, name: 'LED Scheinwerfer', barcode: 'LED-1', storage_location: 'A / 03' })
    if (path === '/api/v1/locations') return route.fulfill({ json: { data: [{ id: locationA, code: 'A-01', tenant_id: tenant, is_active: true }, { id: locationB, code: 'B-02', tenant_id: tenant, is_active: mode !== 'inactive' }], meta: { page: 1, per_page: 100, total: 2 }, error: null } })
    if (path.endsWith('/stock')) return reply({ equipment_id: equipment, stock_revision: 3, quantity_total: 12, quantity_available: 7, quantity_blocked: 2, quantity_outstanding: 3, prepared_remaining: 4, condition: 'good', status: 'available', is_active: true, reconciliation_required: false, conflicts: [], locations: [{ location_id: locationA, quantity_available: 5, quantity_blocked: 2 }, { location_id: locationB, quantity_available: 1, quantity_blocked: 0 }], unassigned_available: 1, unassigned_blocked: 0 })
    if (path.startsWith('/api/v1/packlists') && request.method() === 'GET' && mode === 'refresh-fails' && writes.length) return reply(null, 503)
    if (path.startsWith('/api/v1/packlists') && request.method() === 'GET') return reply(path.endsWith('/items') ? hasItem ? [row] : [] : hasList ? [header] : [])
    if (path.startsWith('/api/v1/packlists')) {
      const key = request.headers()['idempotency-key'], body = request.postDataJSON(); writes.push({ key, body })
      if (mode === 'conflict') return route.fulfill({ status: 409, json: { error: { message: 'Bestand reicht nicht aus.' } } })
      let result = receipts.get(key)
      if (!result) {
        if (path === '/api/v1/packlists') { header = { ...header, id: uuid(key, 'packlist:'), name: body.name, operation_id: key }; hasList = true; result = header }
        else if (path.endsWith('/items')) { row = { ...row, id: uuid(key, 'packitem:'), packlist_id: header.id, operation_id: key }; hasItem = true; result = row }
        else if (path.endsWith('/reconcile')) { row = { ...row, reconciliation_required: false, operation_id: key }; result = row }
        else if (path.endsWith('/packed')) { row = { ...row, quantity_packed: body.quantity_packed, packing_revision: row.packing_revision + 1, operation_id: key }; result = row }
        else if (path.endsWith('/movements')) {
          row = body.action === 'checkout' ? { ...row, quantity_checked_out: row.quantity_checked_out + body.quantity, outstanding: row.outstanding + body.quantity } :
            { ...row, outstanding: row.outstanding - body.quantity, quantity_damaged: row.quantity_damaged + (body.disposition === 'damaged' ? body.quantity : 0), quantity_returned: row.quantity_returned + (body.disposition === 'serviceable' ? body.quantity : 0) }
          row = { ...row, status: row.outstanding === 0 ? 'returned' : row.quantity_damaged + row.quantity_returned > 0 ? 'partial_return' : 'loaded' }
          if (mode === 'resized') row = { ...row, quantity_planned: 6 }
          result = { operation_id: key, action: body.action, quantity: body.quantity, disposition: body.disposition, item: row, ...(mode === 'legacy-ack' || mode === 'legacy-pending' ? {} : { from_location_id: body.action === 'checkout' ? mode === 'wrong-location' ? locationB : body.location_id || null : null, to_location_id: body.action === 'checkin' ? body.location_id || null : null, stock_revision: 4 }) }
        }
        receipts.set(key, result)
      }
      if ((mode === 'lost' || mode === 'lost-move') && writes.length === 1) return route.abort('failed')
      if (mode === 'stale') return reply({ ...row, packing_revision: 1 })
      if (mode === 'foreign') return reply({ ...row, packlist_id: allocation })
      return reply(result, path.endsWith('/items') || path === '/api/v1/packlists' ? 201 : 200)
    }
    return reply([])
  })
  await open(page)
  return writes
}
async function open(page: Page) {
  await page.goto('/projects/' + project)
  await page.locator('.tabBar button').filter({ hasText: 'Equipment' }).click()
  await page.getByRole('button', { name: 'Packliste öffnen' }).click()
  await expect(page.getByRole('region', { name: 'Projektpacklisten' })).toBeVisible()
}
// Nach einer Buchung wird die Karte zugeklappt neu aufgebaut; erst danach öffnen.
async function edit(page: Page) { await expect(page.getByLabel('Gepackte Gesamtmenge', { exact: true })).toBeHidden(); await page.getByText('Packen und Bewegungen bearbeiten', { exact: true }).click() }
async function pack(page: Page) { await edit(page); await page.getByLabel('Gepackte Gesamtmenge', { exact: true }).fill('4'); await page.getByRole('button', { name: 'Packmenge speichern' }).click() }
test('named list binds existing allocation; packed quantities and partial damaged return use actual balances', async ({ page }) => {
  const writes = await fixture(page, 'create')
  await page.getByLabel('Name der Packliste').fill('Bühne')
  await page.getByRole('button', { name: 'Packliste anlegen', exact: true }).click()
  // Zugewiesene Geräte kommen ohne weiteren Schritt auf die neue Liste.
  await pack(page); await edit(page)
  await page.getByLabel('Bewegungsmenge').fill('3'); await page.getByLabel('Ausgabe aus Lagerort').selectOption(locationA); await page.getByRole('button', { name: 'Ausgabe buchen' }).click()
  await edit(page); await expect(page.getByText('1 Stück können jetzt ausgegeben werden.')).toBeVisible()
  await page.getByLabel('Bewegungsart').selectOption('checkin'); await page.getByLabel('Bewegungsmenge').fill('2'); await page.getByLabel('Rückgabezustand').selectOption('damaged')
  await page.getByLabel('Rückgabe nach Lagerort').selectOption(locationB)
  await page.getByRole('button', { name: 'Rücknahme buchen' }).click(); await edit(page)
  await page.getByLabel('Bewegungsart').selectOption('checkin'); await expect(page.getByText('1 Stück können jetzt zurückgenommen werden.')).toBeVisible()
  expect(writes[1].body).toEqual({ allocation_id: allocation }); expect(writes[3].body).not.toHaveProperty('disposition'); expect(writes[3].body.location_id).toBe(locationA); expect(writes[4].body.location_id).toBe(locationB)
  await page.getByText('Packen und Bewegungen bearbeiten', { exact: true }).click()
  await page.setViewportSize({ width: 1440, height: 1100 })
  await page.screenshot({ path: test.info().outputPath('cratedesk-packlist-desktop.png'), fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.screenshot({ path: test.info().outputPath('cratedesk-packlist-mobile.png'), fullPage: true })
})
test('eine leere Packliste bleibt leer, wenn die Übernahme abgewählt ist; danach einzeln hinzufügen', async ({ page }) => {
  const writes = await fixture(page, 'create')
  await page.getByLabel('Name der Packliste').fill('Bühne')
  await page.getByLabel('Zugewiesenes Gerät gleich übernehmen').uncheck()
  await page.getByRole('button', { name: 'Packliste anlegen', exact: true }).click()
  await expect(page.getByText('Diese Packliste enthält noch keine Positionen.')).toBeVisible(); expect(writes).toHaveLength(1)
  await page.getByText('Material hinzufügen', { exact: true }).click()
  await page.getByLabel('Projektzuweisung', { exact: true }).selectOption(allocation)
  await page.getByRole('button', { name: 'Zuweisung zur Packliste hinzufügen' }).click()
  await expect.poll(() => writes.length).toBe(2); expect(writes[1].body).toEqual({ allocation_id: allocation })
})
test('lost packed response reload retries identical key and body', async ({ page }) => {
  const writes = await fixture(page, 'lost'); await pack(page)
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toBeEnabled(); await open(page)
  await page.getByRole('button', { name: 'Packänderung erneut senden' }).click()
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toHaveCount(0)
  expect(writes).toHaveLength(2); expect(writes[1]).toEqual(writes[0])
})
for (const mode of ['stale', 'foreign']) test(`${mode} ACK stays unconfirmed`, async ({ page }) => {
  await fixture(page, mode); await pack(page)
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toBeEnabled()
  await expect(page.getByRole('button', { name: 'Packmenge speichern' })).toBeDisabled()
})
test('stock conflict is visible and enables a corrected command', async ({ page }) => {
  await fixture(page, 'conflict'); await pack(page)
  await expect(page.getByRole('alert')).toHaveText('Bestand reicht nicht aus.')
  await expect(page.getByRole('button', { name: 'Packmenge speichern' })).toBeEnabled()
})
test('legacy remains visible until explicit allocation reconciliation', async ({ page }) => {
  const writes = await fixture(page, 'legacy')
  await expect(page.getByText('Abgleich erforderlich', { exact: true })).toBeVisible(); expect(writes).toHaveLength(0)
  await page.getByLabel('Passende Zuweisung').selectOption(allocation); await page.getByRole('button', { name: 'Mit Zuweisung abgleichen' }).click()
  await expect(page.getByText('Packen und Bewegungen bearbeiten', { exact: true })).toBeVisible(); expect(writes).toHaveLength(1)
})
test('barcode mismatch cannot confirm packing and repeated barcode never increments quantity', async ({ page }) => {
  const writes = await fixture(page)
  await page.getByText('Barcodeprüfung', { exact: true }).click()
  await page.getByLabel('Scanposition').selectOption(itemId); await page.getByLabel('Barcode zur Prüfung').fill('wrong')
  await page.getByRole('button', { name: 'Barcode und Packmenge bestätigen' }).click(); await expect(page.getByRole('alert')).toHaveText('Barcode passt nicht zur ausgewählten Packposition.'); expect(writes).toHaveLength(0)
  await page.getByLabel('Barcode zur Prüfung').fill('LED-1'); await page.getByLabel('Bestätigte Gesamtmenge').fill('2')
  await page.getByRole('button', { name: 'Barcode und Packmenge bestätigen' }).click(); await expect(page.getByRole('status')).toHaveText('Packänderung bestätigt.')
  await page.getByRole('button', { name: 'Barcode und Packmenge bestätigen' }).click(); await expect.poll(() => writes.length).toBe(2)
  expect(writes.map(write => write.body.quantity_packed)).toEqual([2, 2])
})
test('movement receipt accepts a refreshed allocation plan with immutable command identity', async ({ page }) => {
  await fixture(page, 'resized'); await pack(page); await edit(page)
  await page.getByLabel('Ausgabe aus Lagerort').selectOption(locationA)
  await page.getByRole('button', { name: 'Ausgabe buchen' }).click()
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toHaveCount(0)
  await expect(page.getByRole('status')).toHaveText('Packänderung bestätigt.')
  await expect(page.locator('.packingCounters div').filter({ hasText: 'Geplant' }).locator('dd')).toHaveText('6')
})


async function checkout(page: Page, location = locationA) {
  await edit(page)
  await page.getByLabel('Ausgabe aus Lagerort').selectOption(location)
  await page.getByRole('button', { name: 'Ausgabe buchen' }).click()
}
test('physical lost response reload retains exact selected source and operation', async ({ page }) => {
  const writes = await fixture(page, 'lost-move'); await checkout(page)
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toBeEnabled(); await open(page)
  await page.getByRole('button', { name: 'Packänderung erneut senden' }).click()
  await expect(page.getByRole('status')).toHaveText('Packänderung bestätigt.')
  expect(writes).toHaveLength(2); expect(writes[1]).toEqual(writes[0]); expect(writes[0].body.location_id).toBe(locationA)
})
for (const mode of ['wrong-location', 'legacy-ack']) test(`explicit source rejects ${mode} confirmation`, async ({ page }) => {
  await fixture(page, mode); await checkout(page)
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toBeEnabled()
  await expect(page.getByRole('status')).toHaveCount(0)
})
test('accepted movement with failed refresh cannot be booked twice', async ({ page }) => {
  const writes = await fixture(page, 'refresh-fails'); await checkout(page)
  await expect(page.getByRole('status')).toHaveText('Packänderung bestätigt.')
  await expect(page.getByRole('button', { name: 'Packdaten erneut laden' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toHaveCount(0)
  expect(writes).toHaveLength(1)
})
test('unassigned checkout is explicit and inactive return destination is unavailable', async ({ page }) => {
  const writes = await fixture(page, 'inactive'); await checkout(page, 'unassigned')
  await expect(page.getByRole('status')).toHaveText('Packänderung bestätigt.')
  expect(writes[0].body).toMatchObject({ source_unassigned: true }); expect(writes[0].body).not.toHaveProperty('location_id')
  await edit(page); await page.getByLabel('Bewegungsart').selectOption('checkin')
  await expect(page.getByLabel('Rückgabe nach Lagerort').locator(`option[value="${locationB}"]`)).toHaveJSProperty('disabled', true)
})
test('legacy pending movement without selectors still settles its original receipt', async ({ page }) => {
  const writes = await fixture(page, 'legacy-pending')
  await page.evaluate(({ project, tenant, listId, itemId, equipment, allocation }) => {
    localStorage.setItem(`packing-write:${tenant}:4e0db0a2-7fe1-4369-b216-8080161ae10d:${project}`, JSON.stringify({ operationId: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd', method: 'POST', url: `/api/v1/packlists/${listId}/items/${itemId}/movements`, uncertain: true, body: { kind: 'movement', request: { action: 'checkout', quantity: 1, notes: '' }, expected: { project_id: project, packlist_id: listId, id: itemId, equipment_id: equipment, allocation_id: allocation, action: 'checkout', quantity: 1, notes: '', prior_revision: 1 } } }))
  }, { project, tenant, listId, itemId, equipment, allocation })
  await open(page); await page.getByRole('button', { name: 'Packänderung erneut senden' }).click()
  await expect(page.getByRole('status')).toHaveText('Packänderung bestätigt.')
  expect(writes[0].body).not.toHaveProperty('location_id')
})
test('source bucket shortage prevents a request and physical selectors render on mobile', async ({ page }) => {
  const writes = await fixture(page, 'inactive'); await edit(page)
  await page.getByLabel('Ausgabe aus Lagerort').selectOption(locationB)
  await page.getByLabel('Bewegungsmenge').fill('2')
  await page.getByRole('button', { name: 'Ausgabe buchen' }).click()
  await expect(page.getByRole('alert')).toHaveText('Am gewählten Lagerort ist nicht genügend geprüfter Bestand vorhanden.')
  expect(writes).toHaveLength(0)
  await page.getByLabel('Ausgabe aus Lagerort').selectOption(locationA)
  await page.setViewportSize({ width: 1440, height: 1100 })
  await page.screenshot({ path: test.info().outputPath('cratedesk-packing-locations-desktop.png'), fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })
  await page.screenshot({ path: test.info().outputPath('cratedesk-packing-locations-mobile.png'), fullPage: true })
})
test('new pending command cannot replay against another server', async ({ page }) => {
  const writes = await fixture(page, 'lost-move'); await checkout(page)
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toBeEnabled()
  await page.evaluate(({ project, tenant }) => {
    const key = `packing-write:${tenant}:4e0db0a2-7fe1-4369-b216-8080161ae10d:${project}`
    const value = JSON.parse(localStorage.getItem(key)!); value.body.server = 'https://different-server.invalid/'; localStorage.setItem(key, JSON.stringify(value))
  }, { project, tenant })
  await open(page); await page.getByRole('button', { name: 'Packänderung erneut senden' }).click()
  await expect(page.getByText('Gespeicherte Packänderung gehört zu einem anderen Server oder Konto.', { exact: true })).toBeVisible()
  expect(writes).toHaveLength(1)
  await expect(page.getByRole('button', { name: 'Packänderung erneut senden' })).toBeEnabled()
})
