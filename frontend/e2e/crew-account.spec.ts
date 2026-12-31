import { test, expect, type Page } from '@playwright/test'
import { mockApi, signIn, tenantId, userId, type Role } from './platform.fixture'

const memberId = '22222222-2222-4222-8222-222222222222'
const now = '2026-09-28T12:00:00Z'
const account = (id: string, first: string, active = true) => ({
  id, tenant_id: tenantId, email: `${first.toLowerCase()}@example.invalid`, first_name: first, last_name: 'Test', role: 'user', is_active: active, last_login: null, created_at: now, updated_at: now,
})
const kim = account('33333333-3333-4333-8333-333333333333', 'Kim'), alex = account('44444444-4444-4444-8444-444444444444', 'Alex'), old = account('55555555-5555-4555-8555-555555555555', 'Altkonto', false)

async function fixture(page: Page, role: Role) {
  const state = { linked: null as string | null, events: [] as Record<string, unknown>[], writes: [] as unknown[], calls: [] as string[] }
  await signIn(page, role)
  await mockApi(page, (request, url) => {
    state.calls.push(url.pathname)
    const member = () => ({ id: memberId, tenant_id: tenantId, first_name: 'Kim', last_name: 'Fahrt', role: 'driver', skills: [], hourly_rate: 0, is_active: true, user_id: state.linked, created_at: now, updated_at: now })
    if (url.pathname === '/api/v1/users/') return { data: [kim, alex, old] }
    if (url.pathname === `/api/v1/crew/${memberId}/account-events`) return { data: state.events }
    if (url.pathname === `/api/v1/crew/${memberId}/account` && request.method() === 'PUT') {
      const body = request.postDataJSON()
      state.writes.push(body)
      if (body.user_id === alex.id) return { status: 409, error: { code: 'CONFLICT', message: 'Dieses Benutzerkonto ist bereits mit einem anderen Crew-Mitglied verknüpft.' } }
      state.events.unshift({ id: state.events.length + 1, crew_member_id: memberId, old_user_id: state.linked, new_user_id: body.user_id, actor_id: userId, actor_email: 'admin@example.invalid', created_at: now })
      state.linked = body.user_id
      return { data: member() }
    }
    if (url.pathname === `/api/v1/crew/${memberId}`) return { data: member() }
    if (url.pathname.startsWith('/api/v1/crew/time-tracking/active/')) return { data: null }
  })
  await page.goto(`/crew/${memberId}`)
  await expect(page.getByRole('heading', { name: 'Kim Fahrt' })).toBeVisible()
  return state
}

test('admin links and unlinks an account, every change is listed', async ({ page }) => {
  const state = await fixture(page, 'admin')
  const card = page.getByRole('region', { name: 'Benutzerkonto' }), select = card.getByLabel('Benutzerkonto', { exact: true })
  await expect(select.locator('option')).toHaveText(['Kein Benutzerkonto', 'Kim Test (kim@example.invalid)', 'Alex Test (alex@example.invalid)'])
  await expect(card.getByRole('button', { name: 'Konto verknüpfen' })).toBeDisabled()

  await select.selectOption(alex.id)
  await card.getByRole('button', { name: 'Konto verknüpfen' }).click()
  await expect(card.getByRole('alert')).toHaveText('Dieses Benutzerkonto ist bereits mit einem anderen Crew-Mitglied verknüpft.')

  await select.selectOption(kim.id)
  await card.getByRole('button', { name: 'Konto verknüpfen' }).click()
  await expect(card.getByText('Änderungen (1)')).toBeVisible()
  await page.reload()
  await expect(select).toHaveValue(kim.id)
  await select.selectOption('')
  await card.getByRole('button', { name: 'Verknüpfung lösen' }).click()
  await card.getByText('Änderungen (2)').click()
  const history = card.getByRole('list', { name: 'Änderungen der Verknüpfung' }).getByRole('listitem')
  await expect(history.first()).toContainText('Kim Test (kim@example.invalid) → kein Konto')
  await expect(history.first()).toContainText('admin@example.invalid')
  expect(state.writes).toEqual([{ user_id: alex.id }, { user_id: kim.id }, { user_id: null }])
})

test('managers neither see nor load accounts', async ({ page }) => {
  const state = await fixture(page, 'manager')
  await expect(page.getByRole('heading', { name: 'Persönliche Informationen' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Benutzerkonto' })).toHaveCount(0)
  expect(state.calls.some(path => path.startsWith('/api/v1/users') || path.endsWith('/account-events'))).toBe(false)
})
