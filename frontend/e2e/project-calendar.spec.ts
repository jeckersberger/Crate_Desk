import { test, expect, type Page } from '@playwright/test'
test.use({ timezoneId: 'America/Los_Angeles' })
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
async function fixture(page: Page) {
  const requests: URL[] = []; let fail = false
  await page.clock.setFixedTime(new Date('2028-03-01T02:00:00Z')) // Still February locally.
  await page.addInitScript(({ tenant, actor }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ tenant_id: tenant, sub: actor, role: 'viewer' }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, name: 'Testteam', email: 'fixture@example.invalid' } } }))
  }, { tenant, actor })
  await page.route('**/api/v1/**', async route => {
    const url = new URL(route.request().url()), path = url.pathname
    const reply = (data: unknown) => route.fulfill({ json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === '/api/v1/projects/calendar') {
      requests.push(url)
      if (fail) return route.fulfill({ status: 503, json: { error: { message: 'Test outage' } } })
      const from = url.searchParams.get('from')!, to = url.searchParams.get('to')!
      if (!from || !to) return route.fulfill({ status: 400 })
      return reply(Array.from({ length: 125 }, (_, i) => ({ id: `event-${i}`, title: `Termin ${i + 1}`, start_date: from, end_date: to, status: 'confirmed', color: '#0088aa', customer: 'Testkunde', venue_name: 'Testort' })))
    }
    if (path === '/api/v1/projects') {
      requests.push(url)
      const p = Number(url.searchParams.get('page') || 1), size = Math.min(100, Number(url.searchParams.get('per_page') || 20))
      const all = Array.from({ length: 350 }, (_, i) => ({ id: `project-${i + 1}`, tenant_id: tenant, name: `Projekt ${i + 1}`, description: '', status: 'confirmed', budget: 12345, start_date: null, end_date: null, created_at: '2026-01-01T00:00:00Z' }))
      const filtered = url.searchParams.has('search') ? all.filter(x => x.name.includes(url.searchParams.get('search')!)) : all
      return route.fulfill({ json: { data: filtered.slice((p - 1) * size, p * size), error: null, meta: { page: p, per_page: size, total: filtered.length } } })
    }
    return reply([])
  })
  return { requests, setFail: (value: boolean) => { fail = value } }
}
async function list(page: Page, p: number, size: number, search = '') {
  return page.evaluate(async ({ p, size, search }) => {
    const load = (path: string) => import(path), { projectApi } = await load('/src/services/api.ts')
    return projectApi.list(p, size, { search })
  }, { p, size, search })
}
test('public pages translate to bounded server pages and retain totals and cents conversion', async ({ page }) => {
  const f = await fixture(page); await page.goto('/calendar'); await expect(page.locator('.legendItem')).toHaveCount(125)
  f.requests.length = 0
  const second = await list(page, 2, 20)
  expect(second.items[0].name).toBe('Projekt 21'); expect(second.items).toHaveLength(20); expect(second.total).toBe(350); expect(second.items[0].budget).toBe(123.45)
  expect(f.requests[0].search).toBe('?page=2&per_page=20')
  f.requests.length = 0
  const wide = await list(page, 2, 150)
  expect(wide.items[0].name).toBe('Projekt 151'); expect(wide.items.at(-1).name).toBe('Projekt 300'); expect(wide.items).toHaveLength(150)
  expect(f.requests.map(x => x.search)).toEqual(['?page=2&per_page=100', '?page=3&per_page=100'])
  const search = await list(page, 1, 20, 'Projekt 349'); expect(search.total).toBe(1); expect(search.items[0].name).toBe('Projekt 349')
})
test('calendar loads every overlapping event, local leap month and exact server date keys', async ({ page }) => {
  const f = await fixture(page); await page.goto('/calendar'); await expect(page.locator('.legendItem')).toHaveCount(125)
  expect(f.requests.filter(x => x.pathname.endsWith('/calendar')).at(-1)?.search).toBe('?from=2028-02-01&to=2028-02-29')
  await expect(page.locator('.legendDate').first()).toHaveText('01.02.2028 - 29.02.2028')
  await expect(page.locator('.legendName').last()).toHaveText('Termin 125')
  await page.getByRole('button', { name: 'Nächster Monat' }).click()
  await expect(page.locator('.legendDate').first()).toHaveText('01.03.2028 - 31.03.2028')
  expect(f.requests.filter(x => x.pathname.endsWith('/calendar')).at(-1)?.search).toBe('?from=2028-03-01&to=2028-03-31')
})
test('failed month is unknown and retry loads data instead of claiming no projects', async ({ page }) => {
  const f = await fixture(page); f.setFail(true); await page.goto('/calendar')
  await expect(page.getByRole('alert').filter({ hasText: 'Kalender konnte' })).toBeVisible()
  await expect(page.getByText('Keine Projekte in diesem Monat')).toHaveCount(0)
  f.setFail(false); await page.getByRole('button', { name: 'Erneut laden' }).click(); await expect(page.locator('.legendItem')).toHaveCount(125)
})

test('project list UI advances page and searches beyond the current page', async ({ page }) => {
  const f = await fixture(page); await page.goto('/projects')
  await expect(page.locator('tbody').getByText('Projekt 1', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Nächste', exact: true }).click()
  await expect(page.locator('tbody').getByText('Projekt 21', { exact: true })).toBeVisible()
  expect(f.requests.some(x => x.search === '?page=2&per_page=20&view=current')).toBe(true)
  await page.getByPlaceholder('Nach Projektname oder Beschreibung suchen...').fill('Projekt 349')
  await expect(page.locator('tbody').getByText('Projekt 349', { exact: true })).toBeVisible()
  await expect(page.locator('.projectRow')).toHaveCount(1)
  expect(f.requests.at(-1)?.searchParams.get('view')).toBe('all')
})

test('Suche: eine Tipp-Pause löst genau eine Anfrage aus, das Suchwort bleibt in der Adresse', async ({ page }) => {
  const f = await fixture(page); await page.goto('/projects')
  await expect(page.locator('.projectRow')).toHaveCount(20)
  f.requests.length = 0
  const search = page.getByLabel('Projekte suchen')
  await search.pressSequentially('Projekt 349', { delay: 15 })
  await expect(page.locator('.projectRow')).toHaveCount(1)
  expect(f.requests.map(x => x.search)).toEqual(['?page=1&per_page=20&search=Projekt+349&view=all'])
  await page.reload()
  await expect(search).toHaveValue('Projekt 349')
  await expect(page.locator('.projectRow')).toHaveCount(1)
  await search.fill('')
  await expect(page).toHaveURL(/\/projects$/)
  await expect(page.locator('.projectRow')).toHaveCount(20)
})

test('project list calendar entry opens the complete monthly calendar from page two', async ({ page }) => {
  const f = await fixture(page); await page.goto('/projects')
  await expect(page.locator('.projectRow')).toHaveCount(20)
  await page.getByRole('button', { name: 'Nächste', exact: true }).click()
  await expect(page.locator('tbody').getByText('Projekt 21', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Kalender', exact: true }).click()
  await expect(page).toHaveURL(/\/calendar$/)
  await expect(page.locator('.legendItem')).toHaveCount(125)
  await expect(page.locator('.legendName').last()).toHaveText('Termin 125')
  expect(f.requests.filter(x => x.pathname.endsWith('/calendar')).at(-1)?.search).toBe('?from=2028-02-01&to=2028-02-29')
})
