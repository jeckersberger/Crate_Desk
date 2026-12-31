import { test, expect, type Page } from '@playwright/test'
import { customer, equipment, project, projectRow, serve, type Row } from './core.fixture'

const id = (n: number) => `${String(n).repeat(8)}-${String(n).repeat(4)}-4${String(n).repeat(3)}-8${String(n).repeat(3)}-${String(n).repeat(12)}`
const listId = id(7)

// Mittwoch, 16. Juni 2027, in Deutschland schon der 16., in Los Angeles noch der 15.
test.use({ timezoneId: 'America/Los_Angeles' })
const today = '2027-06-16T01:00:00Z'

const row = (n: number, name: string, start: string | null, end: string | null, over: Row = {}) => projectRow({ id: id(n), name, start_date: start && `${start}T00:00:00Z`, end_date: end && `${end}T00:00:00Z`, ...over })
const current = [
  row(1, 'Aufbau läuft', '2027-06-17', '2027-06-18', { setup_date: '2027-06-16T00:00:00Z', project_number: 'P-7' }), row(2, 'Sommerfest', '2027-06-20', '2027-06-20'),
  row(3, 'Firmenlauf', '2027-06-21', '2027-06-22'), row(4, 'Herbstgala', '2027-10-01', '2027-10-02'), row(5, 'Ohne Datum', null, null),
]

async function listPage(page: Page, counts: unknown = { current: 5, due: 1, done: 0, all: 6 }) {
  const queries: string[] = []
  await page.clock.setFixedTime(new Date(today))
  await serve(page, ({ path, query }, reply) => {
    if (path === '/api/v1/projects/counts') return reply.ok(counts)
    if (path !== '/api/v1/projects') return undefined
    queries.push(query.toString())
    const view = query.get('view')
    if (query.get('search')) return reply.page([row(6, 'Altes Fest', '2026-05-01', '2026-05-02', { status: 'invoiced' })])
    return reply.page(view === 'current' ? current : view === 'due' ? [row(6, 'Frühlingsfest', '2027-06-10', '2027-06-14', { status: 'active' })] : [])
  })
  return queries
}

test('aktuelle Projekte stehen nach Nähe des Termins gegliedert', async ({ page }) => {
  await listPage(page)
  await page.goto('/projects')
  await expect(page.locator('.projectGroup')).toHaveText(['Läuft gerade', 'Diese Woche', 'Demnächst', 'Später', 'Ohne Termin'])
  await expect(page.getByRole('tab', { name: 'Aktuell 5' })).toHaveAttribute('aria-selected', 'true')
  await expect(page.locator('.projectRow').nth(0)).toContainText('noch 2 Tage')
  await expect(page.locator('.projectRow').nth(0)).toContainText('P-7 · Marktplatz')
  await expect(page.locator('.projectRow').nth(1)).toContainText('in 4 Tagen')
  await expect(page.locator('.projectRow').nth(1).locator('td').first()).toContainText(/So\.?, 20\.06\.2027/)
})

test('Ansichten, Suche und Status fragen genau das Passende ab', async ({ page }) => {
  const queries = await listPage(page)
  await page.goto('/projects')
  await page.getByRole('tab', { name: /Abschließen & abrechnen/ }).click()
  await expect(page.locator('.projectRow')).toHaveCount(1)
  await expect(page.locator('.projectRow')).toContainText('seit 2 Tagen vorbei')
  await expect(page.locator('.projectGroup')).toHaveCount(0)
  await expect(page).toHaveURL(/view=due$/)
  await page.getByLabel('Status').selectOption('active')
  await expect.poll(() => queries.at(-1)).toBe('page=1&per_page=20&status=active&view=due')
  // Aktiv gibt es unter „Erledigt“ nicht, der Filter fällt deshalb weg.
  await page.getByRole('tab', { name: 'Erledigt' }).click()
  await expect(page.getByText('Noch keine erledigten Projekte')).toBeVisible()
  expect(queries.at(-1)).toBe('page=1&per_page=20&view=done')
  await page.getByLabel('Projekte suchen').fill('Altes')
  await expect(page.locator('.projectRow')).toHaveCount(1)
  await expect(page.locator('.projectRow')).toContainText('Altes Fest')
  await expect(page.getByRole('tab', { name: 'Alle 6' })).toHaveAttribute('aria-selected', 'true')
  await page.getByLabel('Projekte suchen').fill('')
  await expect(page.getByRole('tab', { name: 'Aktuell 5' })).toHaveAttribute('aria-selected', 'true')
})

test('ohne Anzahl bleiben die Ansichten benutzbar, am Handy ragt nichts heraus', async ({ page }) => {
  await page.setViewportSize({ width: 360, height: 740 })
  await listPage(page, { current: 'viele' })
  await page.goto('/projects')
  await expect(page.locator('.projectRow')).toHaveCount(5)
  await expect(page.getByRole('tab', { name: 'Aktuell', exact: true })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
})

async function detail(page: Page, over: { role?: string; row?: Row; failing?: string } = {}) {
  await page.clock.setFixedTime(new Date(today))
  const allocation = (n: number, more: Row) => ({ id: id(n), project_id: project, equipment_id: equipment, quantity: 0, checked_out: 0, returned: 0, returned_damaged: 0, outstanding: 0, status: 'reserved', ...more })
  const item = { id: id(8), packlist_id: listId, equipment_id: equipment, allocation_id: id(1), reconciliation_required: false, status: 'packing', quantity_planned: 12, quantity_packed: 8, quantity_checked_out: 0, quantity_returned: 0, quantity_damaged: 0, outstanding: 0, packing_revision: 2 }
  await serve(page, ({ path, query }, reply) => {
    if (over.failing && path.includes(over.failing)) return reply.fail(503, 'Dienst nicht erreichbar')
    if (path === `/api/v1/projects/${project}`) return reply.ok(projectRow({ customer_id: customer, setup_date: '2027-04-30T00:00:00Z', setup_at: '2027-04-30T06:00:00Z', description: 'Bühne am Rathaus', ...over.row }))
    if (path === `/api/v1/customers/${customer}`) return reply.ok({ id: customer, company_name: 'Eventhaus GmbH', email: 'kontakt@example.invalid', phone: '' })
    if (path === `/api/v1/projects/${project}/equipment`) return reply.ok([allocation(1, { quantity: 12 }), allocation(2, { quantity: 5, status: 'released' })])
    if (path === '/api/v1/packlists') return reply.ok([{ id: listId, project_id: project, name: 'Hauptliste', status: 'packing' }])
    if (path === `/api/v1/packlists/${listId}/items`) return reply.ok([item])
    if (path === '/api/v1/tasks') return query.get('view') === 'done' ? reply.page([]) : reply.page([task], query.get('view') === 'open' ? 4 : 1)
    return undefined
  }, over.role)
}
const task = {
  id: id(9), title: 'Strom klären', description: '', status: 'open', priority: 'normal', assignee_id: null, assignee_name: '', due_date: '', due_time: '', overdue: true, project_id: project, project_name: 'Stadtfest',
  customer_id: null, customer_name: '', equipment_id: null, equipment_name: '', created_by_name: '', completed_by_name: '', completed_at: null, revision: 1, created_at: today, can_edit: true, can_delete: true,
}

test('das Projekt zeigt Fortschritt und Stand der Bereiche, jede Kachel führt in ihren Reiter', async ({ page }) => {
  await detail(page)
  await page.goto(`/projects/${project}`)
  const state = page.getByRole('navigation', { name: 'Stand des Projekts' })
  await expect(state.getByRole('link', { name: /^Material/ })).toHaveText('Material12 Stück8 von 12 gepackt')
  await expect(state.getByRole('link', { name: /^Aufgaben/ })).toHaveText('Aufgaben4 offen1 überfällig')
  await expect(page.locator('[aria-current="step"]')).toHaveText('Bestätigt')
  const dates = page.getByRole('region', { name: 'Termine und Ort' })
  await expect(dates).toContainText(/Aufbau.*30\.04\.2027, 08:00/)
  await expect(dates).toContainText('Marktplatz')
  await expect(page.getByRole('region', { name: 'Auftraggeber' })).toContainText('Eventhaus GmbH')
  await state.getByRole('link', { name: /^Aufgaben/ }).click()
  await expect(page).toHaveURL(/tab=tasks$/)
})

test('ein ausgefallener Bereich sieht nicht wie leer aus, Rechnungen sieht nur die Verwaltung', async ({ page }) => {
  await detail(page, { role: 'user', failing: '/equipment', row: { status: 'cancelled' } })
  await page.goto(`/projects/${project}`)
  const state = page.getByRole('navigation', { name: 'Stand des Projekts' })
  await expect(state.getByRole('link', { name: /^Material/ })).toContainText('Gerade nicht abrufbar')
  await expect(state.getByRole('link', { name: /^Rechnungen/ })).toHaveCount(0)
  await expect(page.locator('.projectStopped')).toHaveText('Storniert')
})
