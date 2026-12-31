import { test, expect } from '@playwright/test'
import { endInstant, startInstant } from '../src/utils/berlinTime'

test('planning views only show authoritative rental allocations', async ({ page }) => {
  const tenantId = '11111111-1111-4111-8111-111111111111'
  const userId = '66666666-6666-4666-8666-666666666666'
  const equipmentIds = ['22222222-2222-4222-8222-222222222222', '33333333-3333-4333-8333-333333333333']
  const projectId = '44444444-4444-4444-8444-444444444444'
  const allocationId = '55555555-5555-4555-8555-555555555555'
  const timestamp = '2026-10-04T10:00:00Z'

  await page.addInitScript(({ tenantId, userId }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${btoa(JSON.stringify({ tenant_id: tenantId, sub: userId, role: 'manager' }))}.fixture`,
      refreshToken: 'fixture', tenantId, isAuthenticated: true,
      user: { id: userId, name: 'Test Lagerteam', email: 'fixture@example.invalid' },
    } }))
  }, { tenantId, userId })
  await page.route('**/api/v1/**', route => route.fulfill({ json: { data: [], error: null } }))
  await page.route('**/api/v1/setup/status', route => route.fulfill({ json: { data: { is_completed: true }, error: null } }))
  await page.route('**/api/v1/config/modules.enabled', route => route.fulfill({ json: { data: ['warehouse', 'projects'], error: null } }))

  await page.route('**/api/v1/equipment?**', route => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({
      data: equipmentIds.map((id, index) => ({
        id, tenant_id: tenantId, name: index === 0 ? 'Echte Buchung' : 'Ohne Buchung', sku: `EQ-${index + 1}`,
        status: 'available', condition: 'operational', updated_at: timestamp,
      })),
      meta: { total: 2, page: 1, per_page: 50 }, error: null,
    }),
  }))
  await page.route(`**/api/v1/projects/${projectId}`, route => route.fulfill({ json: {
    data: { id: projectId, tenant_id: tenantId, name: 'Verbindliches Projekt', status: 'confirmed', start_date: '2026-10-01', end_date: '2026-10-31' }, error: null,
  } }))
  await page.route('**/api/v1/categories', route => route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: [], error: null }) }))

  let requestedEquipment: string[] = []
  await page.route('**/api/v1/equipment/batch-availability', async route => {
    const body = route.request().postDataJSON() as { items: Array<{ equipment_id: string; start_date: string; end_date: string; quantity: number }> }
    requestedEquipment = body.items.map(item => item.equipment_id)
    const from = startInstant(body.items[0].start_date), to = endInstant(body.items[0].end_date)
    const availability = body.items.map((item, index) => ({
      equipment_id: item.equipment_id, equipment_name: index === 0 ? 'Echte Buchung' : 'Ohne Buchung', from, to,
      as_of: timestamp, stock_revision: 1, total_qty: 10, capacity: 10, available: index === 0 ? 9 : 10,
      reserved: index === 0 ? 1 : 0, blocked: 0, in_maintenance: 0, in_transit: 0, prepared_remaining: 0,
      quantity_outstanding: 0, is_active: true, condition: 'operational', status: 'available', reconciliation_required: false,
      provenance: 'rental_allocations_and_current_stock',
      bookings: index === 0 ? [{ allocation_id: allocationId, project_id: projectId, equipment_id: item.equipment_id, status: 'planned', quantity: 1, quantity_outstanding: 0, starts_at: from, ends_at: to, effective_start: from, effective_end: to, overdue: false, source_kind: 'reservation' }] : [],
      intervals: [{ from, to, reserved: index === 0 ? 1 : 0, available: index === 0 ? 9 : 10 }],
      requested: 1, feasible: true,
    }))
    await route.fulfill({ status: 200, contentType: 'application/json', body: JSON.stringify({ data: availability, error: null }) })
  })

  await page.goto('/equipment/timeline')

  await expect(page.getByText('Verbindliches Projekt')).toBeVisible({ timeout: 10_000 })
  await expect(page.locator('.bookingBar')).toHaveCount(1)
  expect(requestedEquipment).toEqual(equipmentIds)

  await page.goto('/disposition')
  await expect(page.getByText('Verbindliches Projekt').first()).toBeVisible({ timeout: 10_000 })
  await expect(page.locator('.dispoBar')).toHaveCount(1)
  await expect(page.locator('.dispoStatAllocated')).toHaveText('1')
  await expect(page.locator('.dispoStatAvailable')).toHaveText('2')
})
