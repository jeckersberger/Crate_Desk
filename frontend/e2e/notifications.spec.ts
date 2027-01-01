import { expect, test, type Page } from '@playwright/test'
import { mockApi, signIn, type Role } from './platform.fixture'

type Row = Record<string, unknown>
const quoteId = '6e0db0a2-7fe1-4369-b216-8080161ae10f'
const FINANCE = ['quote_answered', 'invoices_overdue', 'low_stock', 'shop_order'], STAFF = ['returns_overdue', 'checks_due'], OWN = ['crew_assignment', 'crew_reminder', 'task_assigned', 'task_due']

/** Wie der Dienst: Die Liste zeigt nur Arten für die eigene Rolle, die Firma schaltet für alle. */
async function settings(page: Page, role: Role) {
  const kinds = [...(role === 'admin' || role === 'manager' ? FINANCE : []), ...(role === 'viewer' ? [] : STAFF), ...OWN]
  const own: Row[] = kinds.map(type => ({ type, channel: 'in_app', enabled: true, company_off: false })), company: Row[] = [...FINANCE, ...STAFF, ...OWN].map(type => ({ type, enabled: true }))
  const calls: string[] = []
  await signIn(page, role)
  await mockApi(page, (request, url) => {
    if (!url.pathname.startsWith('/api/v1/notification-preferences')) return undefined
    const all = url.pathname.endsWith('/company')
    calls.push(`${request.method()} ${all ? 'company' : 'own'}`)
    if (request.method() === 'GET') return { data: all ? company : own }
    const body = request.postDataJSON() as Row
    const row = (all ? company : own).find(item => item.type === body.type)!
    Object.assign(row, body)
    if (all) own.filter(item => item.type === body.type).forEach(item => { item.company_off = !body.enabled })
    return { data: all ? body : row }
  })
  await page.goto('/settings/notifications')
  return calls
}

test('eine Art lässt sich für sich selbst und für die ganze Firma abschalten', async ({ page }) => {
  await settings(page, 'manager')
  const mine = page.getByRole('checkbox', { name: 'Überfällige Rechnungen', exact: true }), returns = page.getByRole('checkbox', { name: 'Überfällige Rückgaben', exact: true })
  await mine.click()
  await expect(mine).not.toBeChecked()
  await page.getByRole('checkbox', { name: 'Ganze Firma: Überfällige Rückgaben' }).click()
  await expect(returns).toBeDisabled()
  await expect(returns).not.toBeChecked()
  await expect(page.getByText('Für die ganze Firma abgeschaltet.')).toHaveCount(1)
  await page.reload()
  await expect(mine).not.toBeChecked()
  await expect(returns).toBeDisabled()
  await page.getByRole('checkbox', { name: 'Ganze Firma: Überfällige Rückgaben' }).click()
  await expect(returns).toBeEnabled()
  await expect(returns).toBeChecked()
})

for (const role of ['user', 'viewer'] as const) test(`${role} sieht weder Finanzhinweise noch die Schalter der Firma`, async ({ page }) => {
  const calls = await settings(page, role)
  await expect(page.getByRole('checkbox', { name: 'Neuer oder geänderter Einsatz' })).toBeVisible()
  await expect(page.getByText(/Rechnungen/)).toHaveCount(0)
  await expect(page.getByText('Für die ganze Firma')).toHaveCount(0)
  await expect(page.getByRole('checkbox', { name: 'Überfällige Rückgaben' })).toHaveCount(role === 'user' ? 1 : 0)
  expect(calls).not.toContain('GET company')
})

test('jeder Hinweis führt zum Vorgang, auch aus der Glocke', async ({ page }) => {
  const targets: [string, string | undefined, string][] = [
    ['quote', quoteId, `/quotes/${quoteId}`], ['dunning', undefined, '/invoices/dunning'], ['overdue_returns', undefined, '/reports?report=returns'], ['maintenance', undefined, '/maintenance'],
    ['crew_assignment', quoteId, '/my-assignments'], ['project_task', quoteId, `/tasks?task=${quoteId}`], ['project_task', undefined, '/tasks'],
  ]
  const rows = targets.map(([reference_type, reference_id], index) => ({ id: `${String(index).repeat(8)}-7fe1-4369-b216-8080161ae10f`, type: 'x', title: `Hinweis ${index}`, message: '', reference_type, reference_id, is_read: false, created_at: '2026-05-01T08:00:00Z' }))
  const read: string[] = []
  await signIn(page, 'admin')
  await mockApi(page, (request, url) => {
    if (request.method() === 'PATCH') { read.push(url.pathname); return { data: null } }
    if (url.pathname === '/api/v1/notifications/unread-count') return { data: { count: rows.length } }
    if (url.pathname === '/api/v1/notifications') return { data: rows, meta: { page: 1, per_page: 25, total: rows.length } }
    return undefined
  })
  await page.goto('/notifications')
  for (const [index, [, , target]] of targets.entries()) await expect(page.getByRole('row', { name: new RegExp(`Hinweis ${index}`) }).getByRole('link', { name: 'Öffnen' })).toHaveAttribute('href', target)
  await page.getByRole('button', { name: 'Benachrichtigungen' }).click()
  await page.getByRole('link', { name: 'Hinweis 1' }).click()
  await expect(page).toHaveURL('/invoices/dunning')
  await expect(page.getByRole('link', { name: 'Alle Benachrichtigungen' })).toHaveCount(0)
  await expect.poll(() => read).toEqual([`/api/v1/notifications/${rows[1].id}/read`])
})
