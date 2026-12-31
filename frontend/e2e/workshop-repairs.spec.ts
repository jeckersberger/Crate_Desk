import { expect, test } from '@playwright/test'

test('creates a persisted repair task from the workshop', async ({ page }) => {
  const equipmentId = '7477bdfd-ed85-418b-86b9-b5f86ebbdc95'
  const taskId = '8f70ef27-d1b8-4c51-9604-8ef868d6da4a'
  const tenantId = '11111111-1111-4111-8111-111111111111'
  const actorId = '22222222-2222-4222-8222-222222222222'
  const token = `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenantId, sub: actorId, role: 'manager' })).toString('base64')}.repair`
  let createdTask: Record<string, unknown> | null = null

  await page.addInitScript(({ tenantId, actorId, token }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token,
      refreshToken: 'fixture-refresh',
      tenantId,
      isAuthenticated: true,
      user: { id: actorId, email: 'workshop@example.invalid', name: 'Werkstatt Test' },
    } }))
  }, { tenantId, actorId, token })

  await page.route('**/api/v1/**', route => route.fulfill({ json: { data: [], error: null } }))
  await page.route('**/api/v1/setup/status', route => route.fulfill({ json: { data: { is_completed: true, has_setup_token: false }, error: null } }))
  await page.route('**/api/v1/config/modules.enabled', route => route.fulfill({ json: { data: ['warehouse', 'maintenance'], error: null } }))
  await page.route('**/api/v1/crew**', route => route.fulfill({ json: { data: [], meta: { page: 1, per_page: 200, total: 0 }, error: null } }))

  await page.route('**/api/v1/equipment?**', route => route.fulfill({
    status: 200,
    contentType: 'application/json',
    body: JSON.stringify({
      data: [{
        id: equipmentId,
        tenant_id: tenantId,
        name: 'E2E Test Speaker',
        sku: 'E2E-SPK',
        status: 'available',
        condition: 'operational',
        quantity_total: 4,
        quantity_available: 4,
        quantity_reserved: 0,
        quantity_in_maintenance: 0,
        created_at: '2026-10-04T12:00:00Z',
        updated_at: '2026-10-04T12:00:00Z',
      }],
      meta: { page: 1, per_page: 100, total: 1 },
    }),
  }))

  await page.route('**/api/v1/maintenance-tasks**', async route => {
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON() as Record<string, unknown>
      createdTask = {
        ...body,
        id: taskId,
        tenant_id: tenantId,
        status: 'pending',
        created_at: '2026-10-04T12:10:00Z',
        updated_at: '2026-10-04T12:10:00Z',
      }
      await route.fulfill({ status: 201, contentType: 'application/json', body: JSON.stringify({ data: createdTask }) })
      return
    }
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: createdTask ? [createdTask] : [], meta: { page: 1, per_page: 50, total: createdTask ? 1 : 0 } }),
    })
  })

  for (const endpoint of ['maintenance-schedules', 'maintenance/echeck']) {
    await page.route(`**/api/v1/${endpoint}**`, route => route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ data: [], meta: { page: 1, per_page: 50, total: 0 } }),
    }))
  }

  await page.goto('/workshop')
  await page.getByRole('button', { name: 'Reparatur melden' }).first().click()

  await page.getByLabel('Equipment').selectOption(equipmentId)
  await page.getByLabel('Titel').fill('Gehäuse prüfen')
  await page.getByLabel('Defektbeschreibung').fill('Gehäuse hinten eingerissen')
  await page.getByLabel('Priorität').selectOption('high')
  await page.getByRole('button', { name: 'Reparatur erstellen' }).click()

  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByText('Gehäuse prüfen')).toBeVisible()
  expect(createdTask).toMatchObject({
    equipment_id: equipmentId,
    title: 'Gehäuse prüfen',
    description: 'Gehäuse hinten eingerissen',
    priority: 'high',
  })
})
