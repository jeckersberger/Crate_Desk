import { test, expect, type Page } from '@playwright/test'
const equipment = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75', tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const a = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', b = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'
async function fixture(page: Page, mode = '') {
  const writes: Record<string, unknown>[] = []
  const locations = [{ id: a, code: 'A-01', tenant_id: tenant, is_active: true }, { id: b, code: 'B-02', tenant_id: tenant, is_active: mode !== 'inactive' }]
  let stock = { equipment_id: equipment, stock_revision: 3, quantity_total: 12, quantity_available: 7, quantity_blocked: 2, quantity_outstanding: 3, prepared_remaining: 2, condition: 'good', status: 'available', is_active: true, reconciliation_required: false, conflicts: [], locations: [{ location_id: a, quantity_available: 5, quantity_blocked: 2 }, { location_id: b, quantity_available: 1, quantity_blocked: 0 }], unassigned_available: 1, unassigned_blocked: 0 }
  const receipts: Record<string, unknown>[] = []
  await page.addInitScript(({ equipment, tenant, actor }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ role: 'manager', sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, name: 'Lagerteam', email: 'test@example.invalid' } } }))
    void equipment
  }, { equipment, tenant, actor })
  await page.route('**/api/v1/**', async route => {
    const url = new URL(route.request().url()), path = url.pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === `/api/v1/equipment/${equipment}`) return reply({ id: equipment, tenant_id: tenant, name: 'LED Scheinwerfer', sku: 'LED-01', status: 'available', condition: 'operational', quantity_total: 12, quantity_available: 7, quantity_blocked: 2, created_at: '2026-09-01T12:00:00Z', updated_at: '2026-09-01T12:00:00Z' })
    if (path === '/api/v1/locations') { const pageNumber = Number(url.searchParams.get('page')); return route.fulfill({ json: { data: [locations[pageNumber - 1]].filter(Boolean), error: null, meta: { page: pageNumber, per_page: 1, total: locations.length } } }) }
    if (path.endsWith('/stock')) return mode === 'read-error' || mode === 'refresh-error' && writes.length ? reply(null, 503) : reply(stock)
    if (path.endsWith('/location-history')) return reply(receipts)
    if (path.endsWith('/location-commands')) {
      const body = route.request().postDataJSON(); writes.push(body)
      let receipt = receipts.find(r => r.operation_id === body.operation_id)
      if (!receipt) {
        if (mode === 'prepared-changed') stock = { ...stock, prepared_remaining: 4 }
        const before = structuredClone(stock)
        stock = { ...stock, stock_revision: stock.stock_revision + 1, locations: stock.locations.map(row => ({ ...row, quantity_available: row.quantity_available + (row.location_id === body.to_location_id ? body.quantity : 0) - (row.location_id === body.from_location_id ? body.quantity : 0) })) }
        receipt = { ...body, equipment_id: equipment, actor_id: actor, accepted_at: '2026-09-28T12:00:00Z', before, after: structuredClone(stock) }; receipts.push(receipt)
      }
      if (mode === 'lost' && writes.length === 1) return route.abort('failed')
      return reply(mode === 'wrong' ? { ...receipt, quantity: 1 } : receipt)
    }
    return reply([])
  })
  await page.goto(`/equipment/${equipment}`)
  return { writes }
}
async function move(page: Page) { await page.getByLabel('Von Lagerort', { exact: true }).selectOption(a); await page.getByLabel('Nach Lagerort', { exact: true }).selectOption(b); await page.getByLabel('Umlagerungsmenge').fill('2'); await page.getByLabel('Umlagerungsgrund').fill('Nachschub für Ausgabe'); await page.getByRole('button', { name: 'Umlagerung buchen', exact: true }).click() }
test('partial A to B conserves totals and blocked stock; catalog pagination on a phone', async ({ page }) => {
  const { writes } = await fixture(page); await expect(page.getByRole('row', { name: 'A-01 5 2' })).toBeVisible()
  await page.setViewportSize({ width: 390, height: 844 })
  await move(page); await expect(page.getByRole('status')).toContainText('Umlagerung bestätigt'); await expect(page.getByRole('row', { name: 'A-01 3 2' })).toBeVisible(); await expect(page.getByRole('row', { name: 'B-02 3 0' })).toBeVisible(); await expect(page.getByRole('row', { name: 'Im Lager gesamt 7 2' })).toBeVisible(); expect(writes[0]).toMatchObject({ from_location_id: a, to_location_id: b, quantity: 2 })
})
test('read errors never invent empty stock', async ({ page }) => { await fixture(page, 'read-error'); await expect(page.getByRole('region', { name: 'Lagerortbestand' }).getByRole('alert')).toBeVisible(); await expect(page.getByRole('table')).toHaveCount(0) })
test('lost response reload retries identical command', async ({ page }) => { const { writes } = await fixture(page, 'lost'); await move(page); await expect(page.getByRole('button', { name: 'Umlagerung erneut senden' })).toBeVisible(); await page.reload(); await page.getByRole('button', { name: 'Umlagerung erneut senden' }).click(); await expect(page.getByRole('status').filter({ hasText: 'bestätigt' })).toBeVisible(); expect(writes).toHaveLength(2); expect(writes[1]).toEqual(writes[0]) })
test('wrong receipt stays pending without success', async ({ page }) => { await fixture(page, 'wrong'); await move(page); await expect(page.getByRole('button', { name: 'Umlagerung erneut senden' })).toBeVisible(); await expect(page.getByRole('status')).toHaveCount(0) })
test('accepted move and failed refresh never rebooks', async ({ page }) => { const { writes } = await fixture(page, 'refresh-error'); await move(page); await expect(page.getByRole('status').filter({ hasText: 'bestätigt' })).toBeVisible(); await expect(page.getByRole('button', { name: 'Umlagerung erneut senden' })).toHaveCount(0); expect(writes).toHaveLength(1) })
test('another tenant cannot replay pending move', async ({ page }) => { const { writes } = await fixture(page, 'lost'); await move(page); await expect(page.getByRole('button', { name: 'Umlagerung erneut senden' })).toBeVisible(); await page.evaluate(() => { const saved = JSON.parse(localStorage.getItem('auth-storage')!); saved.state.tenantId = 'other-tenant'; localStorage.setItem('auth-storage', JSON.stringify(saved)) }); await page.reload(); await expect(page.getByRole('button', { name: 'Umlagerung erneut senden' })).toHaveCount(0); expect(writes).toHaveLength(1) })

test('changed preparation without physical revision does not block accepted move', async ({ page }) => {
  await fixture(page, 'prepared-changed'); await move(page)
  await expect(page.getByRole('status').filter({ hasText: 'bestätigt' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Umlagerung erneut senden' })).toHaveCount(0)
})
test('inactive destination cannot be selected', async ({ page }) => {
  await fixture(page, 'inactive')
  await expect(page.getByLabel('Nach Lagerort', { exact: true }).locator(`option[value="${b}"]`)).toHaveJSProperty('disabled', true)
  await expect(page.getByLabel('Von Lagerort', { exact: true }).locator(`option[value="${b}"]`)).toHaveJSProperty('disabled', false)
})
