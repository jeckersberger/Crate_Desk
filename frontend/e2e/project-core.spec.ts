import { pick } from './picker.fixture'
import { test, expect, type Page } from '@playwright/test'
import { customer, equipment, project, projectRow, serve, type Reply, type Row } from './core.fixture'

const copyId = '55555555-5555-4555-8555-555555555555', reservationId = '66666666-6666-4666-8666-666666666666', listId = '77777777-7777-4777-8777-777777777777'
const customerRow = { id: customer, company_name: 'Eventhaus GmbH', email: 'kontakt@example.invalid', phone: '' }
const copied: Row = {
  project: projectRow({ id: copyId, name: 'Stadtfest 2028', status: 'inquiry', start_date: '2028-05-01', end_date: '2028-05-03' }), created: true,
  reservations: [{ reservation_id: reservationId, equipment_id: equipment, quantity: 2, start_date: '2028-05-01', end_date: '2028-05-03' }],
  shortages: [{ reservation_id: reservationId, equipment_id: equipment, equipment_name: 'LED Scheinwerfer', quantity: 5, start_date: '2028-05-01', end_date: '2028-05-03', available: 3, missing: 2, reason: 'not_available', message: 'Nicht genügend Bestand im Zeitraum.' }],
  packlists: [{ id: listId, name: 'Hauptliste', items: 1, skipped: 1 }], unmatched_positions: [],
}

async function fixture(page: Page, over: { row?: Row; role?: string; copy?: (attempt: number, reply: Reply) => Promise<void> } = {}) {
  const state = { row: projectRow({ customer_id: customer, ...over.row }), checklist: { revision: 3, items: [{ text: 'Strom geprüft', done: false }] as Row[] }, attempts: 0 }
  const writes = await serve(page, ({ method, path, body }, reply) => {
    if (path === `/api/v1/projects/${project}/copy`) return over.copy ? over.copy(++state.attempts, reply) : reply.ok(copied, 201)
    if (path === `/api/v1/projects/${project}/checklist`) {
      if (method === 'GET') return reply.ok({ project_id: project, ...state.checklist })
      if (body?.expected_revision !== state.checklist.revision) return reply.fail(409, 'Die Checkliste wurde geändert.')
      state.checklist = { revision: state.checklist.revision + 1, items: body.items as Row[] }
      return reply.ok({ project_id: project, ...state.checklist })
    }
    if (path === `/api/v1/projects/${project}`) {
      if (method === 'PUT') Object.assign(state.row, body)
      return reply.ok(state.row)
    }
    if (path === `/api/v1/projects/${copyId}`) return reply.ok(copied.project)
    if (path === '/api/v1/projects/calendar') return reply.ok([
      { id: project, title: 'Firmengala', start_date: '2026-12-05', end_date: '2026-12-05', status: 'confirmed', color: '', customer: '', customer_id: customer, venue_name: '' },
      { id: copyId, title: 'Ohne Kunde', start_date: '2026-12-07', end_date: '2026-12-08', status: 'confirmed', color: '', customer: '', customer_id: null, venue_name: '' },
    ])
    if (path === '/api/v1/projects' && method === 'GET') return reply.page([state.row])
    if (path === '/api/v1/projects') { state.row = projectRow({ ...body }); return reply.ok(state.row, 201) }
    if (path === `/api/v1/customers/${customer}`) return reply.ok(customerRow)
    if (path === '/api/v1/customers' && method === 'POST') return reply.ok({ ...body, id: copyId, is_active: true, created_at: '2026-01-01T08:00:00Z', updated_at: '2026-01-01T08:00:00Z' }, 201)
    if (path === '/api/v1/customers') return reply.page([customerRow])
    return undefined
  }, over.role)
  return { writes, state }
}
const copyDialog = (page: Page, name = 'Projekt kopieren') => page.getByRole('dialog', { name })

test('Projekt kopieren sendet den Auftrag und zeigt Fehlmengen statt zu überbuchen', async ({ page }) => {
  const { writes } = await fixture(page)
  await page.goto(`/projects/${project}`)
  await page.getByRole('button', { name: 'Projekt kopieren' }).click()
  await copyDialog(page).getByLabel('Name des neuen Projekts *').fill('Stadtfest 2028')
  await copyDialog(page).getByLabel('Neuer Beginn *').fill('2028-05-01')
  await copyDialog(page).getByRole('button', { name: 'Projekt kopieren' }).click()
  const result = copyDialog(page, 'Projekt kopiert')
  await expect(result.getByRole('alert')).toContainText('Nicht alles ist verfügbar.')
  await expect(result.getByRole('row', { name: /LED Scheinwerfer/ }).getByRole('cell')).toHaveText([
    'LED Scheinwerfer', /01\.05\.2028.*03\.05\.2028/, '5', '3', '2', 'Nicht genügend Bestand im Zeitraum.Als offener Bedarf im Projekt angelegt.',
  ])
  expect(writes).toHaveLength(1)
  expect(writes[0].body).toEqual({ operation_id: expect.stringMatching(/^[0-9a-f-]{36}$/), name: 'Stadtfest 2028', start_date: '2028-05-01', include_material: true, include_packlists: true })
  await result.getByRole('button', { name: 'Neues Projekt öffnen' }).click()
  await expect(page).toHaveURL(new RegExp(`/projects/${copyId}$`))
  await expect(page.getByRole('heading', { name: 'Stadtfest 2028' })).toBeVisible()
})

test('eine unbestätigte Kopie wird nach Neuladen mit derselben Kennung wiederholt', async ({ page }) => {
  const { writes } = await fixture(page, { copy: (attempt, reply) => attempt === 1 ? reply.route.abort('failed') : reply.ok({ ...copied, created: false }) })
  await page.goto(`/projects/${project}`)
  await page.getByRole('button', { name: 'Projekt kopieren' }).click()
  await copyDialog(page).getByRole('button', { name: 'Projekt kopieren' }).click()
  await expect(copyDialog(page).getByRole('button', { name: 'Erneut senden' })).toBeEnabled()
  await page.reload()
  await page.getByRole('button', { name: 'Projekt kopieren' }).click()
  await expect(copyDialog(page).getByLabel('Name des neuen Projekts *')).toBeDisabled()
  await copyDialog(page).getByRole('button', { name: 'Erneut senden' }).click()
  await expect(copyDialog(page, 'Projekt kopiert')).toContainText('war bereits angelegt')
  expect(writes).toHaveLength(2)
  expect(writes[1].body).toEqual(writes[0].body)
})

test('Projekt ohne Verwaltungsrolle lässt sich nicht kopieren', async ({ page }) => {
  await fixture(page, { role: 'viewer' })
  await page.goto(`/projects/${project}`)
  await expect(page.getByRole('heading', { name: 'Stadtfest' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Projekt kopieren' })).toHaveCount(0)
})

test('Klick in der Projektliste öffnet das Projekt, Kunde und Budget sind sichtbar', async ({ page }) => {
  await fixture(page)
  await page.goto('/projects')
  const row = page.locator('.projectRow')
  await expect(row).toContainText('Eventhaus GmbH')
  await expect(row).toContainText('1.234,56')
  await row.getByText('Stadtfest').click()
  await expect(page).toHaveURL(new RegExp(`/projects/${project}$`))
  await expect(page.getByRole('heading', { name: 'Stadtfest' })).toBeVisible()
})

test('Kalender zeigt Termine an ihrem Tag und nur echte Kundennamen in Klammern', async ({ page }) => {
  await page.clock.setFixedTime(new Date('2026-12-10T10:00:00Z'))
  await fixture(page)
  await page.goto('/calendar')
  const day = (number: number) => page.locator('.dayCell').filter({ has: page.locator('.dayNumber', { hasText: new RegExp(`^${number}$`) }) })
  await expect(day(5).locator('.projectBar')).toHaveText('Firmengala')
  await expect(day(5).locator('.projectBar')).toHaveAttribute('title', /Eventhaus GmbH/)
  await expect(day(7).locator('.projectBar')).toHaveText('Ohne Kunde')
  await expect(day(8).locator('.projectBar')).toHaveText('Ohne Kunde')
  await expect(day(7).locator('.projectBar')).not.toHaveAttribute('title', /\(\s*\)/)
  await expect(page.locator('.projectBar')).toHaveCount(3)
})

test('neues Projekt prüft Eingaben und sendet Cent-Budget, Kunde und reine Tage', async ({ page }) => {
  const { writes } = await fixture(page)
  await page.goto('/projects/new')
  await page.getByLabel('Projektname *').fill('Firmengala')
  await page.getByLabel('Startdatum *').fill('2027-06-10')
  await page.getByLabel('Enddatum').fill('2027-06-01')
  await page.getByLabel('Budget netto (€)').fill('-500')
  await page.getByRole('button', { name: 'Projekt erstellen' }).click()
  await expect(page.getByText('Das Enddatum darf nicht vor dem Startdatum liegen.')).toBeVisible()
  await expect(page.getByLabel('Budget netto (€)')).toHaveValue('-500')
  expect(writes).toHaveLength(0)
  await page.getByLabel('Enddatum').fill('2027-06-12')
  await page.getByRole('button', { name: 'Projekt erstellen' }).click()
  await expect(page.getByText('Bitte die markierten Felder prüfen.')).toBeVisible()
  expect(writes).toHaveLength(0)
  await page.getByLabel('Budget netto (€)').fill('1500,50')
  await pick(page, 'Kunde', 'Eventhaus GmbH')
  await expect(page.getByLabel('E-Mail')).toHaveValue('kontakt@example.invalid')
  await page.getByRole('button', { name: 'Projekt erstellen' }).click()
  await expect(page).toHaveURL(new RegExp(`/projects/${project}$`))
  expect(writes).toHaveLength(1)
  expect(writes[0].body).toMatchObject({ name: 'Firmengala', customer_id: customer, start_date: '2027-06-10', end_date: '2027-06-12', budget: 150050, status: 'inquiry' })
})

test('Checkliste wird am Projekt gespeichert und lokale Altdaten lassen sich übernehmen', async ({ page }) => {
  const { writes, state } = await fixture(page)
  await page.addInitScript(id => { if (!sessionStorage.getItem('seeded')) { sessionStorage.setItem('seeded', '1'); localStorage.setItem(`checklist_project-${id}`, JSON.stringify([{ text: 'Alter Punkt', checked: true }])) } }, project)
  await page.goto(`/projects/${project}`)
  await page.getByRole('checkbox', { name: 'Strom geprüft' }).click()
  await expect(page.getByText('1/1 erledigt')).toBeVisible()
  await page.getByRole('button', { name: 'In das Projekt übernehmen' }).click()
  await expect(page.getByText('2/2 erledigt')).toBeVisible()
  expect(writes.map(write => write.body)).toEqual([
    { expected_revision: 3, items: [{ text: 'Strom geprüft', done: true }] },
    { expected_revision: 4, items: [{ text: 'Strom geprüft', done: true }, { text: 'Alter Punkt', done: true }] },
  ])
  await page.reload()
  await expect(page.getByText('2/2 erledigt')).toBeVisible()
  await expect(page.getByRole('button', { name: 'In das Projekt übernehmen' })).toHaveCount(0)

  // Eine andere Person hat inzwischen gespeichert: nichts überschreiben, neuen Stand zeigen.
  state.checklist = { revision: 9, items: [{ text: 'Von anderen', done: false }] }
  await page.getByRole('checkbox', { name: 'Alter Punkt' }).click()
  await expect(page.getByRole('alert')).toContainText('inzwischen geändert')
  await expect(page.getByRole('checkbox', { name: 'Von anderen' })).toBeVisible()
  expect(state.checklist.revision).toBe(9)
})

test('Kundensuche lässt sich mit der Tastatur bedienen und wieder leeren', async ({ page }) => {
  await fixture(page)
  await page.goto('/projects/new')
  const field = page.getByRole('combobox', { name: 'Kunde', exact: true })
  await field.fill('Event')
  await expect(page.getByRole('option', { name: 'Eventhaus GmbH' })).toBeVisible()
  await field.press('ArrowDown')
  await field.press('Enter')
  await expect(field).toHaveValue('Eventhaus GmbH')
  await expect(page.getByRole('listbox')).toHaveCount(0)
  await expect(page).toHaveURL(/\/projects\/new$/) // Enter wählt nur aus, das Formular wird nicht gesendet.
  await page.getByRole('button', { name: 'Kunde: Auswahl entfernen' }).click()
  await expect(field).toHaveValue('')
})

test('neuer Kunde lässt sich aus dem Projekt anlegen, ohne Eingaben zu verlieren', async ({ page }) => {
  const { writes } = await fixture(page)
  await page.goto('/projects/new')
  await page.getByLabel('Projektname *').fill('Firmengala')
  await page.getByRole('combobox', { name: 'Kunde', exact: true }).fill('Neue Bühne GmbH')
  await page.getByRole('button', { name: 'Neuen Kunden anlegen' }).click()
  const dialog = page.getByRole('dialog', { name: 'Neuer Kunde' })
  await expect(dialog.getByLabel('Firma oder Name *')).toHaveValue('Neue Bühne GmbH')
  await dialog.getByRole('button', { name: 'Speichern', exact: true }).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByRole('combobox', { name: 'Kunde', exact: true })).toHaveValue('Neue Bühne GmbH')
  await expect(page.getByLabel('Projektname *')).toHaveValue('Firmengala')
  expect(writes.map(write => write.path)).toEqual(['/api/v1/customers']) // Das Projekt selbst wurde noch nicht gespeichert.
})
