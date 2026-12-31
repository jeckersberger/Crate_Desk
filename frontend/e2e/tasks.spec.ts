import { expect, test, type Page } from '@playwright/test'
import { actor, customer, equipment, equipmentRow, now, project, projectRow, serve, tenant, type Row } from './core.fixture'
import { pick } from './picker.fixture'

const colleague = '55555555-5555-4555-8555-555555555555'
const people = [{ id: colleague, name: 'Kim Beispiel' }, { id: actor, name: 'Testlager' }]
const taskId = (digit: string) => `${digit.repeat(8)}-aaaa-4aaa-8aaa-aaaaaaaaaaaa`
const task = (over: Row = {}): Row => ({
  id: taskId('1'), tenant_id: tenant, title: 'Kabel nachbestellen', description: '', status: 'open', priority: 'normal', assignee_id: actor, assignee_name: 'Testlager',
  due_date: '', due_time: '', overdue: false, project_name: '', customer_name: '', equipment_name: '', created_by: colleague, created_by_name: 'Kim Beispiel',
  completed_by_name: '', revision: 1, created_at: now, updated_at: now, can_edit: true, can_delete: true, ...over,
})
const late = task({ id: taskId('2'), title: 'Rückruf Stadtfest', due_date: '2026-01-05', due_time: '14:30', overdue: true, priority: 'high', project_id: project, project_name: 'Stadtfest' })

/** Kleiner Nachbau des Dienstes: Schreibende Aufrufe ändern den Stand. */
async function tasks(page: Page, rows: Row[], role = 'manager', conflict = false) {
  const reads: string[] = []
  const writes = await serve(page, ({ method, path, query, body }, reply) => {
    if (path === '/api/v1/users/names') return reply.ok(people)
    if (path === `/api/v1/projects/${project}`) return reply.ok(projectRow())
    if (path === '/api/v1/projects') return reply.page([projectRow()])
    if (path === '/api/v1/customers') return reply.page([{ id: customer, company_name: 'Muster GmbH', email: '', phone: '' }])
    if (path === '/api/v1/equipment') return reply.page([equipmentRow()])
    if (path === '/api/v1/tasks' && method === 'GET') {
      reads.push(query.toString())
      const view = query.get('view'), search = (query.get('q') ?? '').toLowerCase()
      return reply.page(rows.filter(row => (view === 'done') === (row.status === 'done') && (view !== 'mine' || row.assignee_id === actor) && (view !== 'overdue' || row.overdue)
        && (!query.get('project_id') || row.project_id === query.get('project_id')) && String(row.title).toLowerCase().includes(search)))
    }
    if (path === '/api/v1/tasks' && method === 'POST') {
      const created = task({ ...body, id: taskId('9'), assignee_name: people.find(person => person.id === body?.assignee_id)?.name ?? '' })
      rows.push(created)
      return reply.ok(created, 201)
    }
    const row = rows.find(entry => path.startsWith(`/api/v1/tasks/${entry.id}`))
    if (!row) return undefined
    if (method === 'DELETE') { rows.splice(rows.indexOf(row), 1); return reply.route.fulfill({ status: 204 }) }
    if (method !== 'GET') {
      if (conflict || body?.expected_revision !== row.revision) { conflict = false; row.revision = 7; row.title = 'Von Kim geändert'; return reply.fail(409, 'Die Aufgabe wurde inzwischen geändert. Bitte neu laden.') }
      Object.assign(row, body, { revision: Number(row.revision) + 1 }, body?.status === 'done' ? { completed_at: now, completed_by_name: 'Testlager', overdue: false } : { completed_at: null })
    }
    return reply.ok(row)
  }, role)
  return { writes, reads }
}

test('the filters ask the service and overdue tasks are named as such', async ({ page }) => {
  const { reads } = await tasks(page, [task(), late, task({ id: taskId('3'), title: 'Fremde Aufgabe', assignee_id: colleague, assignee_name: 'Kim Beispiel' })])
  await page.goto('/tasks')
  const list = page.getByRole('list', { name: 'Aufgaben', exact: true })
  await expect(list.getByRole('listitem')).toHaveCount(2)
  const row = list.getByRole('listitem').filter({ hasText: 'Rückruf Stadtfest' })
  await expect(row).toContainText('Überfällig')
  await expect(row).toContainText('Wichtig')
  await expect(row).toContainText('14:30 Uhr')
  await expect(row.getByRole('link', { name: 'Stadtfest' })).toHaveAttribute('href', `/projects/${project}`)
  const filters = page.getByRole('navigation', { name: 'Aufgaben filtern' })
  await filters.getByRole('link', { name: 'Alle' }).click()
  await expect(list.getByRole('listitem')).toHaveCount(3)
  await filters.getByRole('link', { name: 'Überfällig' }).click()
  await expect(list.getByRole('listitem')).toHaveCount(1)
  await expect(filters.getByRole('link', { name: 'Überfällig' })).toHaveAttribute('aria-current', 'page')
  await filters.getByRole('link', { name: 'Erledigt' }).click()
  await expect(page.getByText('Noch nichts erledigt.')).toBeVisible()
  await filters.getByRole('link', { name: 'Alle' }).click()
  await page.getByLabel('Aufgaben suchen').fill('fremde')
  await expect(list.getByRole('listitem')).toHaveCount(1)
  expect(reads.some(read => read.includes('q=fremde'))).toBe(true)
})

test('a task is created quickly, completed and reopened', async ({ page }) => {
  const { writes } = await tasks(page, [])
  await page.goto('/tasks')
  await expect(page.getByLabel('Zuständig')).toHaveValue(actor)
  await page.getByRole('button', { name: 'Aufgabe anlegen' }).click()
  await expect(page.getByText('Bitte kurz beschreiben, was zu tun ist.')).toBeVisible()
  expect(writes).toHaveLength(0)
  await page.getByLabel('Was ist zu tun?').fill('Nebelfluid kaufen')
  await page.getByLabel('Fällig am').fill('2027-03-04')
  await page.getByRole('button', { name: 'Aufgabe anlegen' }).click()
  await expect(page.getByRole('button', { name: 'Nebelfluid kaufen', exact: true })).toBeVisible()
  await expect(page.getByLabel('Was ist zu tun?')).toHaveValue('')
  expect(writes[0].body).toMatchObject({ title: 'Nebelfluid kaufen', assignee_id: actor, due_date: '2027-03-04', due_time: '', priority: 'normal', project_id: null })
  await page.getByRole('button', { name: 'Nebelfluid kaufen erledigen' }).click()
  await expect(page.getByText('Dir ist gerade nichts zugewiesen.')).toBeVisible()
  expect(writes[1]).toMatchObject({ method: 'PATCH', body: { status: 'done', expected_revision: 1 } })
  await page.getByRole('link', { name: 'Erledigt', exact: true }).click()
  await page.getByRole('button', { name: 'Nebelfluid kaufen wieder öffnen' }).click()
  await expect.poll(() => writes[2]?.body).toEqual({ status: 'open', expected_revision: 2 })
})

test('the dialog saves person, time and links and explains a conflict', async ({ page }) => {
  const { writes } = await tasks(page, [task()], 'manager', true)
  await page.goto('/tasks')
  await page.getByRole('button', { name: 'Kabel nachbestellen', exact: true }).click()
  let dialog = page.getByRole('dialog', { name: 'Aufgabe bearbeiten' })
  await dialog.getByLabel('Uhrzeit (wenn nötig)').fill('09:15')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog.getByRole('alert')).toContainText('auch ein Datum')
  await dialog.getByLabel('Fällig am').fill('2027-03-04')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog.getByRole('alert')).toContainText('inzwischen geändert')
  await dialog.getByRole('button', { name: 'Aktuellen Stand laden' }).click()
  dialog = page.getByRole('dialog', { name: 'Aufgabe bearbeiten' })
  await expect(dialog.getByLabel('Titel')).toHaveValue('Von Kim geändert')
  await dialog.getByLabel('Zuständig').selectOption(colleague)
  await dialog.getByLabel('Status').selectOption('in_progress')
  await dialog.getByLabel('Fällig am').fill('2027-03-04')
  await dialog.getByLabel('Uhrzeit (wenn nötig)').fill('09:15')
  await pick(dialog, 'Projekt', 'Stadtfest')
  await pick(dialog, 'Kunde', 'Muster GmbH')
  await pick(dialog, 'Gerät', 'LED Scheinwerfer')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes.at(-1)).toMatchObject({ method: 'PUT', body: { assignee_id: colleague, status: 'in_progress', due_date: '2027-03-04', due_time: '09:15', project_id: project, customer_id: customer, equipment_id: equipment, expected_revision: 7 } })
})

test('deleting asks first', async ({ page }) => {
  const { writes } = await tasks(page, [task()])
  await page.goto(`/tasks?task=${taskId('1')}`)
  await page.getByRole('dialog', { name: 'Aufgabe bearbeiten' }).getByRole('button', { name: 'Löschen' }).click()
  expect(writes).toHaveLength(0)
  await page.getByRole('button', { name: 'Endgültig löschen' }).click()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(page.getByText('Dir ist gerade nichts zugewiesen.')).toBeVisible()
  expect(writes[0]).toMatchObject({ method: 'DELETE' })
})

test('freelancers only read and complete their own tasks', async ({ page }) => {
  const { writes } = await tasks(page, [task({ description: 'Bitte schwarze Kabel.', can_edit: false, can_delete: false, customer_id: customer, customer_name: 'Muster GmbH' })], 'viewer')
  await page.goto('/tasks')
  await expect(page.getByRole('navigation', { name: 'Aufgaben filtern' }).getByRole('link')).toHaveText(['Meine', 'Überfällig', 'Erledigt'])
  await expect(page.getByLabel('Was ist zu tun?')).toHaveCount(0)
  await expect(page.getByRole('listitem').filter({ hasText: 'Kabel nachbestellen' }).getByRole('link')).toHaveCount(0)
  await page.getByRole('button', { name: 'Kabel nachbestellen', exact: true }).click()
  const dialog = page.getByRole('dialog', { name: 'Kabel nachbestellen' })
  await expect(dialog).toContainText('Bitte schwarze Kabel.')
  await expect(dialog.getByRole('textbox')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Als erledigt melden' }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes).toHaveLength(1)
  expect(writes[0]).toMatchObject({ method: 'PATCH', body: { status: 'done', expected_revision: 1 } })
})

test('the project tab shows and creates tasks of this project only', async ({ page }) => {
  const { writes, reads } = await tasks(page, [task(), late])
  await page.goto(`/projects/${project}?tab=tasks`)
  const list = page.getByRole('list', { name: 'Aufgaben', exact: true })
  await expect(list.getByRole('listitem')).toHaveCount(1)
  expect(reads[0]).toContain(`project_id=${project}`)
  await page.getByRole('button', { name: 'Mehr Angaben' }).click()
  const dialog = page.getByRole('dialog', { name: 'Neue Aufgabe' })
  await expect(dialog.getByRole('combobox', { name: 'Projekt' })).toHaveValue('Stadtfest')
  await dialog.getByLabel('Titel').fill('Bühnenplan schicken')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(list.getByRole('listitem')).toHaveCount(2)
  expect(writes[0].body).toMatchObject({ title: 'Bühnenplan schicken', project_id: project })
})

test('the dashboard lists my tasks and the navigation leads to the page', async ({ page }) => {
  await tasks(page, [late])
  await page.goto('/dashboard')
  await expect(page.getByText('Überfällig · ')).toBeVisible()
  await page.getByRole('link', { name: 'Rückruf Stadtfest' }).click()
  await expect(page.getByRole('dialog', { name: 'Aufgabe bearbeiten' }).getByLabel('Titel')).toHaveValue('Rückruf Stadtfest')
  await page.getByRole('button', { name: 'Dialog schließen' }).click()
  await expect(page).toHaveURL(/\/tasks$/)
})

test('a failed request is shown instead of an empty list', async ({ page }) => {
  await serve(page, ({ path }, reply) => path === '/api/v1/tasks' ? reply.fail(500, 'boom') : undefined)
  await page.goto('/tasks')
  await expect(page.getByText('Aufgaben konnten nicht geladen werden')).toBeVisible({ timeout: 15_000 })
})

for (const theme of ['dark', 'light'] as const) test(`the page fits a phone in the ${theme} theme`, async ({ page }, info) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.addInitScript(value => localStorage.setItem('theme-storage', JSON.stringify({ state: { isDarkMode: value === 'dark', hasExplicitChoice: true }, version: 0 })), theme)
  await tasks(page, [late, task({ title: `Sehr${'lang'.repeat(30)}` })])
  await page.goto('/tasks')
  await expect(page.getByRole('listitem').filter({ hasText: 'Rückruf Stadtfest' })).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
  await page.screenshot({ path: info.outputPath(`tasks-${theme}.png`), fullPage: true })
  await page.getByRole('button', { name: 'Rückruf Stadtfest', exact: true }).click()
  await expect(page.getByRole('dialog')).toBeVisible()
  await page.waitForTimeout(400) // Einblenden abwarten
  await page.screenshot({ path: info.outputPath(`task-dialog-${theme}.png`) })
})
