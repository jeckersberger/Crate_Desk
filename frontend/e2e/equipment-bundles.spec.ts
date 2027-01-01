import { test, expect, type Page } from '@playwright/test'

const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const bundleId = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const itemId = '97fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const typeId = 'a7fb1cc5-22c6-4361-adde-5ed6cf8b7f75'

async function setup(page: Page, mode: 'malformed-list' | 'malformed-detail' | 'ok', role: 'viewer' | 'manager' | 'admin' = 'manager') {
  await page.addInitScript(({ tenant, actor, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${btoa(JSON.stringify({ tenant_id: tenant, sub: actor, role }))}.fixture`,
      refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true,
      user: { id: actor, email: 'fixture@example.invalid', name: 'Testlager' },
    } }))
  }, { tenant, actor, role })
  await page.route('**/api/v1/**', route => {
    const path = new URL(route.request().url()).pathname
    const reply = (data: unknown) => route.fulfill({ json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === '/api/v1/equipment-bundles') {
      if (mode === 'malformed-list') return reply({ unexpected: [] })
      return reply([{ id: bundleId, tenant_id: tenant, name: 'PA Set', description: 'Testdaten', is_active: true,
        created_at: '2026-09-01T10:00:00Z', updated_at: '2026-09-19T10:00:00Z' }])
    }
    if (path === `/api/v1/equipment-bundles/${bundleId}`) {
      if (mode === 'malformed-detail') return reply({ id: bundleId, name: 'PA Set' })
      return reply({ id: bundleId, tenant_id: tenant, name: 'PA Set', description: 'Testdaten', is_active: true,
        created_at: '2026-09-01T10:00:00Z', updated_at: '2026-09-19T10:00:00Z', items: [{ id: itemId,
          bundle_id: bundleId, equipment_type_id: typeId, equipment_type_name: 'Line Array', quantity: 2,
          is_optional: false, sort_order: 0 }] })
    }
    return reply([])
  })
  await page.goto('/equipment/bundles')
}

test('malformed bundle list is an explicit load error instead of an empty inventory', async ({ page }) => {
  await setup(page, 'malformed-list')
  await expect(page.getByRole('alert')).toContainText('Daten konnten nicht geladen werden')
  await expect(page.getByText('Noch keine Sets angelegt.')).toHaveCount(0)
})

test('malformed bundle detail never claims that the bundle has no items', async ({ page }) => {
  await setup(page, 'malformed-detail')
  await page.getByText('PA Set', { exact: true }).click()
  await expect(page.getByRole('alert')).toContainText('Die Angaben zum Set konnten nicht geladen werden')
  await expect(page.getByText('Dieses Set enthält noch keine Artikel.')).toHaveCount(0)
})

test('while the bundle loads, nothing claims that it is empty', async ({ page }) => {
  await setup(page, 'ok', 'manager')
  let answer = () => {}
  const held = new Promise<void>(resolve => { answer = resolve })
  await page.route(`**/api/v1/equipment-bundles/${bundleId}`, async route => { await held; await route.fallback() })
  await page.getByText('PA Set', { exact: true }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Wird geladen…' })).toBeVisible()
  await expect(page.getByText('Dieses Set enthält noch keine Artikel.')).toHaveCount(0)
  answer()
  await expect(page.getByText('Line Array', { exact: true })).toBeVisible()
})

test('viewer sees bundle contents without forbidden write actions', async ({ page }) => {
  await setup(page, 'ok', 'viewer')
  await expect(page.getByRole('button', { name: 'Neues Set' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Bearbeiten' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Löschen' })).toHaveCount(0)
  await page.getByText('PA Set', { exact: true }).click()
  await expect(page.getByText('Line Array', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Artikel hinzufügen' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Entfernen' })).toHaveCount(0)
})

test('manager can edit bundles but cannot perform admin-only deletion', async ({ page }) => {
  await setup(page, 'ok', 'manager')
  await expect(page.getByRole('button', { name: 'Neues Set' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Bearbeiten' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Löschen' })).toHaveCount(0)
  await page.getByText('PA Set', { exact: true }).click()
  await expect(page.getByRole('button', { name: 'Artikel hinzufügen' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Entfernen' })).toHaveCount(0)
})

test('administrator sees destructive bundle actions', async ({ page }) => {
  await setup(page, 'ok', 'admin')
  await expect(page.getByRole('button', { name: 'Löschen' })).toBeVisible()
  await page.getByText('PA Set', { exact: true }).click()
  await expect(page.getByRole('button', { name: 'Entfernen' })).toBeVisible()
})
