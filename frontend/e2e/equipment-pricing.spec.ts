import { test, expect, type Page } from '@playwright/test'

const id = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const code = 'EQP-2026-00017'

async function setup(page: Page, mode: 'ok' | 'malformed' | 'error' | 'missing-code' = 'ok') {
  const writes: { path: string; method: string; body: unknown }[] = []
  await page.addInitScript(({ tenant, actor }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${btoa(JSON.stringify({ tenant_id: tenant, sub: actor, role: 'manager' }))}.fixture`,
      refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true,
      user: { id: actor, email: 'fixture@example.invalid', name: 'Testlager' },
    } }))
  }, { tenant, actor })
  await page.route('**/api/v1/**', async route => {
    const req = route.request(), path = new URL(req.url()).pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === `/api/v1/equipment/${id}`) return reply({
      id, tenant_id: tenant, name: 'Testlager LED', sku: 'UNRESOLVABLE-SKU', barcode: mode === 'missing-code' ? null : code,
      category_id: null, equipment_type_id: null, quantity_total: 3, quantity_available: 3, quantity_blocked: 0,
      rental_price_day: 1234, rental_price_week: 6000, replacement_value: 100000, purchase_price: 80000,
      status: 'available', condition: 'operational', is_active: true, custom_fields: {},
      created_at: '2026-09-01T10:00:00Z', updated_at: '2026-09-19T10:00:00.123456Z',
    })
    if (path === `/api/v1/equipment/${id}/calculate-price`) {
      writes.push({ path, method: req.method(), body: req.postDataJSON() })
      if (mode === 'error') return reply(null, 503)
      const request = req.postDataJSON()
      return reply({ base_price_per_day: 1234, days: request.days, quantity: request.quantity,
        subtotal_base: 7404, tier_discount: 404, qty_discount: 700, season_surcharge: 630,
        unit_price: 3465, season_days: 0, discount_bp: 0, customer_discount: 0,
        total_net: mode === 'malformed' ? 6931 : 6930, applied_rule: 'equipment_rule', explanation: ['Preisregel für dieses Gerät'] })
    }
    if (path.endsWith('/rfid')) return reply({ equipment_id: id, rfid_revision: 0, rfid_tag: null })
    return reply([])
  })
  await page.goto(`/equipment/${id}`)
  await expect(page.getByRole('heading', { name: 'Testlager LED', exact: true })).toBeVisible()
  return writes
}

test('calculator uses real POST contract, cents, quantity and net discounts; editing hides previous answer', async ({ page }) => {
  const writes = await setup(page)
  const calculator = page.getByRole('region', { name: 'Preisrechner' })
  await calculator.getByLabel('Anzahl Tage').fill('3')
  await calculator.getByLabel('Stückzahl').fill('2')
  await calculator.getByLabel('Mietbeginn').fill('2026-09-19')
  await calculator.getByRole('button', { name: 'Berechnen', exact: true }).click()
  await expect(calculator.getByRole('status')).toContainText('Gesamt netto: 69,30')
  await expect(calculator).toContainText('Grundpreis: 74,04')
  await expect(calculator).toContainText('Staffelrabatt: −4,04')
  await expect(calculator).toContainText('Mengenrabatt: −7,00')
  await expect(calculator).toContainText('Saisonzuschlag: +6,30')
  await expect(calculator).not.toContainText('inkl. MwSt.')
  expect(writes).toEqual([{ path: `/api/v1/equipment/${id}/calculate-price`, method: 'POST', body: { days: 3, quantity: 2, date: '2026-09-19' } }])
  await calculator.getByLabel('Anzahl Tage').fill('4')
  await expect(calculator.getByRole('status')).toHaveCount(0)
})

for (const mode of ['malformed', 'error'] as const) {
  test(`calculator exposes ${mode} response instead of inventing a price`, async ({ page }) => {
    await setup(page, mode)
    const calculator = page.getByRole('region', { name: 'Preisrechner' })
    await calculator.getByRole('button', { name: 'Berechnen', exact: true }).click()
    await expect(calculator.getByRole('alert')).toBeVisible()
    await expect(calculator.getByRole('status')).toHaveCount(0)
  })
}

test('QR code is generated locally from stored barcode and never sends identifiers to external QR service', async ({ page }) => {
  await setup(page)
  const external: string[] = []
  page.on('request', request => { if (request.url().includes('qrserver.com')) external.push(request.url()) })
  await page.getByRole('button', { name: 'QR-Code', exact: true }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('img')).toHaveAttribute('src', /^data:image\/png;base64,/)
  await expect(dialog).toContainText(code)
  expect(external).toHaveLength(0)
})

test('missing stored barcode prevents printing unresolvable SKU or UUID', async ({ page }) => {
  await setup(page, 'missing-code')
  await page.getByRole('button', { name: 'QR-Code', exact: true }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('alert')).toContainText('kein Barcode gespeichert')
  await expect(dialog.getByRole('img')).toHaveCount(0)
  await expect(dialog.getByRole('button', { name: 'Drucken' })).toHaveCount(0)
  await expect(dialog.getByRole('link', { name: 'Herunterladen' })).toHaveCount(0)
})
