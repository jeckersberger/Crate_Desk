import { expect, test } from '@playwright/test'
import { mockApi, signIn, tenantId, userId } from './platform.fixture'

const entityId = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const entry = {
  id: '97fb1cc5-22c6-4361-adde-5ed6cf8b7f75', tenant_id: tenantId, sequence_number: 8, user_id: userId, action: 'update', entity_type: 'project', entity_id: entityId,
  step: '', details: {}, created_at: '2026-10-04T18:00:00Z', checksum: 'a'.repeat(64),
}

test('list, filter, chain check and export use the contract of the audit service', async ({ page }) => {
  const queries: URLSearchParams[] = []
  const exports: URLSearchParams[] = []
  const checks: string[] = []
  await signIn(page)
  await mockApi(page, (request, url, route) => {
    if (url.pathname === '/api/v1/audit-logs') { queries.push(url.searchParams); return { data: [entry], meta: { page: 1, per_page: 25, total: 60 } } }
    if (url.pathname === '/api/v1/audit-logs/verify') { checks.push(request.method()); return { data: { valid: false, total_checked: 7, checked_from: 1, checked_to: 8, first_broken: 5 } } }
    if (url.pathname === '/api/v1/audit-logs/export') {
      exports.push(url.searchParams)
      void route.fulfill({ status: 200, contentType: 'text/csv; charset=utf-8', headers: { 'Content-Disposition': 'attachment; filename="protokoll.csv"' }, body: 'Nr.;Zeitpunkt\r\n8;x\r\n' })
      return 'handled'
    }
    return undefined
  })
  await page.goto('/audit')
  await expect(page.getByRole('heading', { name: 'Protokoll' })).toBeVisible()
  await expect(page.getByRole('table').getByText('Projekt').first()).toBeVisible()
  await page.getByRole('button', { name: 'Weiter', exact: true }).click()
  await expect.poll(() => queries.at(-1)?.get('page')).toBe('2')

  await page.getByLabel('Bereich').selectOption('project')
  await page.getByLabel('Von').fill('2026-10-01')
  await page.getByLabel('Bis').fill('2026-10-04')
  await expect.poll(() => queries.at(-1)?.get('to')).toBeTruthy()
  // The end is exclusive, so the last day is included completely.
  const [from, to] = await page.evaluate(() => [new Date(2026, 9, 1).toISOString(), new Date(2026, 9, 5).toISOString()])
  expect(Object.fromEntries(queries.at(-1)!)).toEqual({ entity_type: 'project', from, to, page: '1', per_page: '25' })

  await page.getByRole('button', { name: 'Auf Lücken prüfen' }).click()
  await expect(page.getByRole('status', { name: 'Prüfergebnis' })).toContainText('Das Protokoll wurde verändert')
  await expect(page.getByRole('status', { name: 'Prüfergebnis' })).toContainText('Nr. 5')
  expect(checks).toEqual(['GET'])

  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Als CSV herunterladen' }).click()
  expect((await download).suggestedFilename()).toBe('protokoll.csv')
  expect(Object.fromEntries(exports[0])).toEqual({ entity_type: 'project', from, to })
})

test('an unreadable log is shown as an error, not as an empty list', async ({ page }) => {
  await signIn(page)
  await mockApi(page, (_, url) => url.pathname === '/api/v1/audit-logs' ? { status: 500, error: { code: 'INTERNAL', message: 'x' } } : undefined)
  await page.goto('/audit')
  await expect(page.getByText('Protokoll konnte nicht geladen werden')).toBeVisible({ timeout: 15_000 })
})

test('users without management rights get no access and send no request', async ({ page }) => {
  const calls: string[] = []
  await signIn(page, 'user')
  await mockApi(page, (_, url) => { if (url.pathname.startsWith('/api/v1/audit-logs')) calls.push(url.pathname); return undefined })
  await page.goto('/audit')
  await expect(page.getByText('Kein Zugriff')).toBeVisible()
  expect(calls).toEqual([])
})
