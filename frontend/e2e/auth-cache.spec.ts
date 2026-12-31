import { test, expect } from '@playwright/test'

const equipment = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const otherTenant = 'abc93845-5475-44e4-bad6-d4601be0d90c'
const token = (tenantId: string, suffix = 'fixture') => `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenantId, sub: actor, role: 'manager' })).toString('base64')}.${suffix}`

test('account change discards cached private equipment and drafts; token rotation preserves current drafts', async ({ page }) => {
  const firstToken = token(tenant), secondToken = token(otherTenant)
  await page.addInitScript(({ tenant, actor, firstToken }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: firstToken, refreshToken: 'fixture-refresh', tenantId: tenant, isAuthenticated: true,
      user: { id: actor, email: 'fixture@example.invalid', name: 'Testlager' },
    } }))
  }, { tenant, actor, firstToken })
  const equipmentReads: string[] = []
  await page.route('**/api/v1/**', route => {
    const path = new URL(route.request().url()).pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === `/api/v1/equipment/${equipment}`) {
      const auth = route.request().headers().authorization
      equipmentReads.push(auth)
      if (auth === `Bearer ${secondToken}`) return reply(null, 404)
      return reply({ id: equipment, tenant_id: tenant, name: 'Nur im ersten Konto', sku: 'TEST', status: 'available', condition: 'operational', updated_at: '2026-09-19T10:00:00Z', created_at: '2026-09-19T10:00:00Z' })
    }
    if (path.endsWith('/rfid')) return reply({ equipment_id: equipment, rfid_revision: 0, rfid_tag: null })
    return reply([])
  })
  await page.goto(`/equipment/${equipment}`)
  await expect(page.getByRole('heading', { name: 'Nur im ersten Konto' })).toBeVisible()
  await page.getByLabel('Anzahl Tage').fill('4')
  await page.evaluate(async next => {
    const load = (path: string) => import(path)
    const { useAuthStore } = await load('/src/stores/authStore.ts')
    const state = useAuthStore.getState()
    state.rotateTokens(state.sessionId, state.token, state.refreshToken, next, 'rotated-refresh')
  }, token(tenant, 'rotated'))
  await expect(page.getByLabel('Anzahl Tage')).toHaveValue('4')
  const beforeChange = equipmentReads.length
  await page.evaluate(async secondToken => {
    const load = (path: string) => import(path)
    const { useAuthStore } = await load('/src/stores/authStore.ts')
    useAuthStore.getState().login(secondToken, 'other-refresh', { id: '06dc0bb1-cc55-41cf-9eee-d0a5be3ce11f', email: 'other@example.invalid', name: 'Anderes Testlager' })
  }, secondToken)
  await expect(page.getByRole('heading', { name: 'Nur im ersten Konto' })).toHaveCount(0)
  await expect(page.getByRole('alert').filter({ hasText: 'Gerät konnte nicht geladen werden' })).toBeVisible()
  expect(equipmentReads.slice(beforeChange)).toContain(`Bearer ${secondToken}`)
  await page.evaluate(async ({ firstToken, actor }) => {
    const load = (path: string) => import(path)
    const { useAuthStore } = await load('/src/stores/authStore.ts')
    useAuthStore.getState().login(firstToken, 'new-refresh', { id: actor, email: 'fixture@example.invalid', name: 'Testlager' })
  }, { firstToken, actor })
  await expect(page.getByRole('heading', { name: 'Nur im ersten Konto' })).toBeVisible()
  await expect(page.getByLabel('Anzahl Tage')).toHaveValue('1')
})
