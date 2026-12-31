import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'
import { finance, id, ids, type Row } from './finance.fixture'
import type { Role } from './platform.fixture'

const customers: Row[] = [
  { customer_id: ids.customer, customer_name: 'Muster GmbH', invoiced_net: 120_000, received: 50_000, open: 92_800, jobs: 3, last_job_id: ids.project, last_job_name: 'Stadtfest', last_job_date: '2026-05-01' },
  { customer_id: null, customer_name: '=Laufkundschaft', invoiced_net: -4_500, received: 0, open: 0, jobs: 0, last_job_id: null, last_job_name: '', last_job_date: '' },
  { customer_id: id('4'), customer_name: 'Aalener Bühne', invoiced_net: 30_000, received: 35_700, open: 0, jobs: 1, last_job_id: null, last_job_name: '', last_job_date: '' },
]
const device = (values: Row = {}): Row => ({
  equipment_id: ids.device, name: 'Lautsprecher', is_active: true, quantity_total: 4, rental_price_day: 4_550, purchase_price: 89_900, rental_days: 36, possible_days: 400, projects: 5, damaged: 1,
  utilization: 9.5, rental_value: 163_800, revenue: null, repairs: 2, repair_cost: 7_000, ...values,
})
const unbilled: Row[] = [
  { id: ids.project, name: 'Stadtfest', project_number: 'P-0007', status: 'completed', customer_id: ids.customer, customer_name: 'Muster GmbH', start_date: '2026-05-01', end_date: '2026-05-03', invoiced_net: 25_000, open_documents: 1 },
  { id: id('6'), name: 'Hochzeit', project_number: '', status: 'active', customer_id: null, customer_name: '', start_date: '2026-06-01', end_date: '2026-06-01', invoiced_net: 0, open_documents: 0 },
]
const returns: Row[] = [{ equipment_id: ids.device, equipment_name: 'Lautsprecher', project_id: ids.project, project_name: 'Stadtfest', project_number: 'P-0007', quantity: 2, due_date: '2026-05-03', days_overdue: 12 }]

/** Öffnet die Seite und zeichnet jede Anfrage auf, auch die hier beantworteten. */
async function open(page: Page, path: string, role: Role = 'admin', answers: Record<string, unknown> = {}) {
  const reads: string[] = []
  page.on('request', request => { const url = new URL(request.url()); if (url.pathname.startsWith('/api/v1/')) reads.push(url.pathname.slice(7) + url.search) })
  await finance(page, path, {}, role, (method, at) => {
    const data: Record<string, unknown> = { '/reporting/customers': customers, '/reporting/equipment': { revenue_linked: false, rows: [device(), device({ equipment_id: id('7'), name: 'Nebelmaschine', rental_days: 0, utilization: 0, rental_value: 0, is_active: false })] }, '/reporting/unbilled': unbilled, '/reporting/overdue-returns': returns, ...answers }
    return method === 'GET' && at in data ? { data: data[at] } : undefined
  })
  return { reads }
}
const firstCells = (page: Page) => page.locator('.report-table tbody tr td:first-child')

test('the customer report sorts, filters, links and exports what is shown', async ({ page }) => {
  const { reads } = await open(page, '/reports?report=customers&period=custom&from=2026-01-01&to=2026-06-30')
  await expect(firstCells(page)).toHaveText([/Muster GmbH/, /Aalener Bühne/, /Laufkundschaft/])
  expect(reads).toContain('/reporting/customers?from=2026-01-01&to=2026-06-30')
  await expect(page.getByRole('group', { name: 'Summen je Kunde' })).toContainText('1.455,00 €')
  await expect(page.getByRole('link', { name: 'Muster GmbH' })).toHaveAttribute('href', `/contacts/${ids.customer}`)
  await expect(page.getByRole('link', { name: 'Stadtfest' })).toHaveAttribute('href', `/projects/${ids.project}`)
  await page.getByRole('button', { name: 'Kunde', exact: true }).click()
  await expect(firstCells(page).first()).toHaveText(/Laufkundschaft/)
  await expect(page.getByRole('columnheader', { name: 'Kunde' })).toHaveAttribute('aria-sort', 'ascending')
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Als CSV herunterladen' }).click()
  const file = await download
  expect(file.suggestedFilename()).toBe('Kunden_2026-01-01_2026-06-30.csv')
  const lines = (await readFile(await file.path(), 'utf8')).split('\r\n')
  expect(lines[0]).toBe('\uFEFFKunde;Umsatz netto;Bezahlt brutto;Heute offen brutto;Aufträge;Letzter Auftrag')
  expect(lines[1]).toBe("'=Laufkundschaft;-45,00;0,00;0,00;0;")
  expect(lines[3]).toBe('Muster GmbH;1200,00;500,00;928,00;3;2026-05-01')
  await page.getByLabel('In der Liste suchen').fill('aalen')
  await expect(firstCells(page)).toHaveText(['Aalener Bühne'])
  await expect(page.getByText('1 von 3 Kunden')).toBeVisible()
})

test('changing the period keeps the report and asks again', async ({ page }) => {
  const { reads } = await open(page, '/reports?report=customers')
  await page.getByLabel('Zeitraum').selectOption('last-year')
  const year = new Date().getFullYear() - 1
  await expect.poll(() => reads).toContain(`/reporting/customers?from=${year}-01-01&to=${year}-12-31`)
  await expect(page).toHaveURL(/report=customers/)
  await page.getByRole('link', { name: 'Je Gerät' }).click()
  await expect.poll(() => reads).toContain(`/reporting/equipment?from=${year}-01-01&to=${year}-12-31`)
  await page.getByLabel('Zeitraum').selectOption('custom')
  await page.getByLabel('Von', { exact: true }).fill('2030-01-01')
  await expect(page.getByRole('alert')).toContainText('Das Ende darf nicht vor dem Anfang liegen.')
})

test('the device report never calls the calculated value revenue', async ({ page }) => {
  await open(page, '/reports?report=equipment')
  await expect(firstCells(page)).toHaveText([/Lautsprecher/, /Nebelmaschine.*nicht mehr im Bestand/])
  await expect(page.getByRole('columnheader', { name: 'Rechnerischer Mietwert' })).toBeVisible()
  await expect(page.getByRole('columnheader', { name: 'Umsatz netto' })).toHaveCount(0)
  await expect(page.getByText('Umsatz je Gerät ist noch nicht bekannt')).toBeVisible()
  await expect(page.getByRole('row').filter({ hasText: 'Lautsprecher' })).toContainText('9,5 %')
  await expect(page.getByRole('link', { name: 'Lautsprecher' })).toHaveAttribute('href', `/equipment/${ids.device}`)
})

test('the device report shows revenue from linked invoice lines', async ({ page }) => {
  await open(page, '/reports?report=equipment', 'manager', { '/reporting/equipment': { revenue_linked: true, rows: [device({ revenue: 91_000 })] } })
  await expect(page.getByRole('columnheader', { name: 'Umsatz netto' })).toBeVisible()
  await expect(page.getByRole('row').filter({ hasText: 'Lautsprecher' })).toContainText('910,00 €')
})

test('finished but unbilled projects and overdue returns lead to the project', async ({ page }) => {
  await open(page, '/reports?report=unbilled')
  await expect(firstCells(page)).toHaveText([/Stadtfest/, /Hochzeit/])
  await expect(page.getByRole('row').filter({ hasText: 'Stadtfest' })).toContainText('250,00 €')
  await expect(page.getByRole('link', { name: 'Stadtfest' })).toHaveAttribute('href', `/projects/${ids.project}?tab=finance`)
  await page.getByRole('link', { name: 'Rückgabe überfällig' }).click()
  await expect(page.getByRole('row').filter({ hasText: 'Lautsprecher' })).toContainText('12')
  await expect(page.getByRole('link', { name: 'Stadtfest' })).toHaveAttribute('href', `/projects/${ids.project}`)
})

for (const role of ['user', 'viewer'] as const) test(`${role} neither sees nor requests finance reports`, async ({ page }) => {
  const { reads } = await open(page, '/reports?report=customers', role)
  await expect(page.getByRole('navigation', { name: 'Auswertung wählen' }).getByRole('link')).toHaveText(['Rückgabe überfällig'])
  await expect(page.getByRole('row').filter({ hasText: 'Lautsprecher' })).toBeVisible()
  expect(reads).toContain('/reporting/overdue-returns')
  expect(reads.filter(read => /reporting\/(kpis|customers|equipment|unbilled)|^\/(invoices|expenses)/.test(read))).toEqual([])
})

test('the dashboard tiles show both lists and hide the finance one from staff', async ({ page, context }) => {
  await context.addInitScript(() => localStorage.setItem('rentflow-dashboard-layout', JSON.stringify(['unbilled-projects', 'overdue-returns'].map(type => ({ id: type, type, collapsed: false })))))
  await open(page, '/dashboard')
  await expect(page.getByText('Fertig, aber nicht abgerechnet')).toBeVisible()
  await expect(page.getByText('seit 12 Tagen überfällig')).toBeVisible()
  await expect(page.getByRole('link', { name: '2 Projekte ansehen' })).toHaveAttribute('href', '/reports?report=unbilled')
  const staff = await context.newPage()
  const { reads } = await open(staff, '/dashboard', 'user')
  await expect(staff.getByText('2 × Lautsprecher')).toBeVisible()
  await expect(staff.getByText('Fertig, aber nicht abgerechnet')).toHaveCount(0)
  expect(reads).toContain('/reporting/overdue-returns')
  expect(reads).not.toContain('/reporting/unbilled')
})

test('a missing source is reported instead of wrong numbers', async ({ page }) => {
  await finance(page, '/reports?report=customers', {}, 'admin', (_, at) => at === '/reporting/customers' ? { status: 503, error: { code: 'UNAVAILABLE', message: 'Die Rechnungen sind gerade nicht erreichbar.' } } : undefined)
  await expect(page.getByText('Die Rechnungen sind gerade nicht erreichbar.')).toBeVisible({ timeout: 20_000 })
  await expect(page.locator('.report-table')).toHaveCount(0)
})

for (const theme of ['dark', 'light'] as const) test(`every report fits a phone in the ${theme} theme`, async ({ page }, info) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await page.addInitScript(dark => localStorage.setItem('theme-storage', JSON.stringify({ state: { isDarkMode: dark, hasExplicitChoice: true }, version: 0 })), theme === 'dark')
  await open(page, '/reports?report=customers')
  for (const report of ['customers', 'equipment', 'unbilled', 'returns']) {
    await page.goto(`/reports?report=${report}`)
    await expect(firstCells(page).first()).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), report).toBeLessThanOrEqual(0)
    await page.screenshot({ path: info.outputPath(`${report}-${theme}.png`), fullPage: true })
  }
})
