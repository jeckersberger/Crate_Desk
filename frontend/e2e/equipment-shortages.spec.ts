import { test, expect } from '@playwright/test'
import { manualEntry, matching } from './loans.fixture'
import { equipment, project, projectRow, serve, type Row } from './core.fixture'

const category = '44444444-4444-4444-8444-444444444444'
const shortage: Row = { equipment_id: equipment, equipment_name: 'LED Scheinwerfer', capacity: 4, required: 7, missing: 3, from: '2027-04-30T22:00:00Z', to: '2027-05-03T22:00:00Z', projects: [{ project_id: project, confirmed: 2, open: 5 }] }

test('Engpassseite zeigt die berechneten Fehlmengen und übergibt sie an die Zumietung', async ({ page }) => {
  await page.clock.setFixedTime(new Date('2027-04-01T10:00:00Z'))
  const queries: string[] = []
  await serve(page, ({ path, query }, reply) => {
    if (path === '/api/v1/equipment/shortages') { queries.push(query.toString()); return reply.ok(query.get('to') === '2027-04-30' ? [] : [shortage]) }
    if (path === `/api/v1/projects/${project}`) return reply.ok(projectRow())
    if (path === '/api/v1/projects') return reply.page([projectRow()])
    if (path.startsWith('/api/v1/federation') || path.startsWith('/api/v1/sub-rentals') || path.startsWith('/api/v1/partners')) return reply.page([])
    return undefined
  })
  await page.goto('/shortages')
  const row = page.getByRole('row', { name: /LED Scheinwerfer/ })
  await expect(row.getByRole('cell').nth(1)).toHaveText('01.05.2027 – 03.05.2027')
  await expect(row.getByRole('cell').nth(2)).toHaveText('7')
  await expect(row.getByRole('cell').nth(3)).toHaveText('4')
  await expect(row.getByRole('cell').nth(4)).toHaveText('3')
  await expect(row.getByRole('link', { name: 'Stadtfest' })).toHaveAttribute('href', `/projects/${project}?tab=equipment`)
  await expect(row).toContainText('2 zugesagt, 5 offen')
  expect(queries[0]).toBe('from=2027-04-01&to=2027-06-29')
  await row.getByRole('button', { name: 'LED Scheinwerfer zumieten' }).click()
  await expect(page.getByRole('dialog').getByLabel(/Menge/)).toHaveValue('3')
  await page.keyboard.press('Escape')
  await page.getByLabel('Bis', { exact: true }).fill('2027-04-30')
  await expect(page.getByText('Keine Engpässe')).toBeVisible()
})

const partner = '55555555-5555-4555-8555-555555555555'
const rental = (n: number, over: Row): Row => ({
  id: `6666666${n}-6666-4666-8666-666666666666`, partner_id: partner, partner_name: 'Lichtverleih Süd', item_description: 'LED Scheinwerfer', quantity: 1, equipment_id: equipment,
  project_id: project, project_name: 'Stadtfest', status: 'approved', start_date: '2027-05-01', end_date: '2027-05-03', total_cost: 12050, notes: '', revision: 1, ...over,
})

test('zugesagte Zumietungen verkleinern die offene Menge, fremde und zu kurze nicht', async ({ page }) => {
  await page.clock.setFixedTime(new Date('2027-04-01T10:00:00Z'))
  let rentals = [
    rental(1, { status: 'approved', quantity: 1 }), rental(2, { status: 'pending', quantity: 1 }), rental(3, { status: 'canceled', quantity: 3 }),
    rental(4, { end_date: '2027-05-02', quantity: 3 }), rental(5, { equipment_id: null, quantity: 3 }),
  ]
  let broken = false
  await serve(page, ({ path }, reply) => {
    if (path === '/api/v1/equipment/shortages') return reply.ok([shortage])
    if (path === `/api/v1/projects/${project}`) return reply.ok(projectRow())
    if (path === '/api/v1/projects') return reply.page([projectRow()])
    if (path === '/api/v1/federation-requests') return broken ? reply.fail(500, 'intern') : reply.page(rentals)
    if (path.startsWith('/api/v1/federation')) return reply.page([])
    return undefined
  })
  await page.goto('/shortages')
  const row = page.getByRole('row', { name: /LED Scheinwerfer/ }), cell = row.getByRole('cell').nth(5)
  await expect(cell).toContainText('1 zugesagt')
  await expect(cell).toContainText('1 angefragt')
  await expect(cell).toContainText('Noch 2 offen')
  await row.getByRole('button', { name: 'LED Scheinwerfer zumieten' }).click()
  await expect(page.getByRole('dialog').getByLabel(/Menge/)).toHaveValue('1')
  await page.keyboard.press('Escape')
  rentals = [rental(1, { status: 'received', quantity: 3 })]
  await page.reload()
  await expect(cell).toContainText('Gedeckt')
  broken = true
  await page.reload()
  await expect(page.getByText('Die Zumietungen konnten nicht geladen werden.', { exact: false })).toBeVisible()
  await expect(cell).toHaveText('Nicht verfügbar')
})

test('Projekt zeigt nur seine eigenen Zumietungen mit zugesagten Kosten', async ({ page }) => {
  await serve(page, ({ path, query }, reply) => {
    if (path === `/api/v1/projects/${project}`) return reply.ok(projectRow())
    if (path === '/api/v1/federation-loans') return reply.page(matching([rental(1, {}), rental(2, { status: 'pending', total_cost: 9900 }), rental(3, { project_id: null, item_description: 'Fremdes Pult' })].map(manualEntry), query))
    return undefined
  })
  await page.goto(`/projects/${project}?tab=equipment`)
  const section = page.getByRole('region', { name: 'Zumietungen' })
  await expect(section.getByRole('row')).toHaveCount(3)
  await expect(section).not.toContainText('Fremdes Pult')
  await expect(section).toContainText('Zugesagte Kosten: 120,50')
})

test('fehlgeschlagene Berechnung wird nicht als "keine Engpässe" ausgegeben', async ({ page }) => {
  let broken = true
  await serve(page, ({ path }, reply) => path === '/api/v1/equipment/shortages' ? broken ? reply.fail(500, 'intern') : reply.ok([]) : undefined)
  await page.goto('/shortages')
  await expect(page.getByText('Engpässe konnten nicht berechnet werden')).toBeVisible()
  await expect(page.getByText('Keine Engpässe')).toHaveCount(0)
  broken = false
  await page.getByRole('button', { name: /erneut/i }).click()
  await expect(page.getByText('Keine Engpässe')).toBeVisible()
})

test('Pufferzeit je Kategorie wird gespeichert und bleibt nach Neuladen', async ({ page }) => {
  let hours = 0
  const writes = await serve(page, ({ method, path, body }, reply) => {
    const row = () => ({ id: category, name: 'Licht', buffer_hours: hours })
    if (path === '/api/v1/categories') return reply.ok([row()])
    if (path === `/api/v1/categories/${category}` && method === 'PUT') { hours = Number(body?.buffer_hours); return reply.ok(row()) }
    if (path === '/api/v1/equipment-types') return reply.page([])
    return undefined
  })
  await page.goto('/equipment/types')
  await page.getByText('Rüst- und Pufferzeit je Kategorie').click()
  const input = page.getByLabel('Pufferzeit Licht in Stunden'), save = page.getByRole('button', { name: 'Pufferzeit Licht speichern' })
  await expect(input).toHaveValue('0')
  await input.fill('9999')
  await expect(save).toBeDisabled()
  await input.fill('24')
  await save.click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(writes.map(write => write.body)).toEqual([{ buffer_hours: 24 }])
  await page.reload()
  await page.getByText('Rüst- und Pufferzeit je Kategorie').click()
  await expect(input).toHaveValue('24')
})
