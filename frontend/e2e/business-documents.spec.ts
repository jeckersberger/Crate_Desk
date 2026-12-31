import { expect, test } from '@playwright/test'
import { finance, id, ids, quote, type Row } from './finance.fixture'
import type { Reply } from './platform.fixture'

const packlist = { id: id('9'), project_id: ids.project, name: 'Bühne links', status: 'draft', created_at: '2026-03-10T09:00:00Z', updated_at: '2026-03-10T09:00:00Z' }
const issued = (values: Row = {}): Row => ({ id: ids.created, kind: 'delivery_note', number: 'LS-2026-00001', document_date: '2026-03-10', customer_name: 'Muster GmbH', created_at: '2026-03-10T09:00:00Z', ...values })

/** Belegdienst: Antwort auf das Erstellen bestimmt der Test. */
function documents(answer: (attempt: number) => Reply) {
  const rows: Row[] = []
  let attempts = 0
  return (method: string, path: string): Reply | undefined => {
    if (path === '/packlists') return { data: [packlist] }
    if (path !== '/invoices/documents') return undefined
    if (method === 'GET') return { data: rows }
    const reply = answer(++attempts)
    if (!reply.error) rows.push(reply.data as Row)
    return reply
  }
}

test('an accepted quote becomes an order confirmation with one click', async ({ page }) => {
  await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ status: 'accepted', project_id: ids.project })] }, 'manager', documents(() => ({ status: 201, data: issued({ kind: 'order_confirmation', number: 'AB-2026-00001' }) })))
  const card = page.getByRole('region', { name: 'Belege zum Auftrag' })
  await expect(page.getByRole('button', { name: 'Lieferschein erstellen' })).toHaveCount(0)
  const sent = page.waitForRequest(request => request.method() === 'POST' && request.url().endsWith('/invoices/documents'))
  const file = page.waitForEvent('download')
  await page.getByRole('region', { name: 'Nächste Schritte' }).getByRole('button', { name: 'Auftragsbestätigung erstellen' }).click()
  expect((await sent).postDataJSON()).toEqual({ kind: 'order_confirmation', quote_id: ids.quote, request_id: expect.stringMatching(/^[0-9a-f-]{36}$/) })
  await file
  await expect(card.getByRole('cell', { name: 'AB-2026-00001', exact: true })).toBeVisible()
})

test('an open quote offers no order confirmation', async ({ page }) => {
  await finance(page, `/quotes/${ids.quote}`, { quotes: [quote()] })
  await expect(page.getByRole('heading', { name: 'AN-2026-00001' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Belege zum Auftrag' })).toHaveCount(0)
})

test('a failed delivery note is retried under the same request and the packing list is used', async ({ page }) => {
  const bodies: Row[] = []
  page.on('request', request => { if (request.method() === 'POST' && request.url().endsWith('/invoices/documents')) bodies.push(request.postDataJSON()) })
  await finance(page, `/projects/${ids.project}?tab=documents`, {}, 'admin', documents(attempt => attempt === 1 ? { status: 503, error: { code: 'UNAVAILABLE', message: 'Die Lagerverwaltung ist gerade nicht erreichbar.' } } : { status: 201, data: issued() }))
  if (await page.getByRole('region', { name: 'Belege zum Auftrag' }).count() === 0) await page.getByRole('button', { name: 'Dokumente', exact: true }).or(page.getByRole('tab', { name: 'Dokumente' })).first().click()
  const card = page.getByRole('region', { name: 'Belege zum Auftrag' })
  await card.getByLabel('Geräte für Liefer- und Rückgabeschein').selectOption({ label: 'Packliste „Bühne links“' })
  const create = card.getByRole('button', { name: 'Lieferschein erstellen' })
  await create.click()
  await expect(page.getByText('Die Lagerverwaltung ist gerade nicht erreichbar.')).toBeVisible()
  await create.click()
  await expect(card.getByRole('cell', { name: 'LS-2026-00001', exact: true })).toBeVisible()
  expect(bodies).toHaveLength(2)
  expect(bodies[0]).toMatchObject({ kind: 'delivery_note', project_id: ids.project, packlist_id: packlist.id })
  expect(bodies[1].request_id).toBe(bodies[0].request_id)
  await create.click()
  await expect.poll(() => bodies.length).toBe(3)
  expect(bodies[2].request_id).not.toBe(bodies[0].request_id)
})

test('warehouse staff creates delivery and return notes but no order confirmation', async ({ page }) => {
  await finance(page, `/projects/${ids.project}?tab=documents`, {}, 'user', documents(() => ({ status: 201, data: issued() })))
  if (await page.getByRole('region', { name: 'Belege zum Auftrag' }).count() === 0) await page.getByRole('button', { name: 'Dokumente', exact: true }).or(page.getByRole('tab', { name: 'Dokumente' })).first().click()
  const card = page.getByRole('region', { name: 'Belege zum Auftrag' })
  await expect(card.getByRole('button', { name: /erstellen/ })).toHaveText(['Lieferschein erstellen', 'Rückgabeschein erstellen'])
  await card.getByRole('button', { name: 'Lieferschein erstellen' }).click()
  await expect(card.getByRole('cell', { name: 'LS-2026-00001', exact: true })).toBeVisible()
})

test('viewers see and download documents but cannot create them', async ({ page }) => {
  await finance(page, `/projects/${ids.project}?tab=documents`, {}, 'viewer', (method, path) => path === '/invoices/documents' && method === 'GET' ? { data: [issued()] } : undefined)
  if (await page.getByRole('region', { name: 'Belege zum Auftrag' }).count() === 0) await page.getByRole('button', { name: 'Dokumente', exact: true }).or(page.getByRole('tab', { name: 'Dokumente' })).first().click()
  const card = page.getByRole('region', { name: 'Belege zum Auftrag' })
  const file = page.waitForEvent('download')
  await card.getByRole('button', { name: 'LS-2026-00001 herunterladen' }).click()
  await file
  await expect(card.getByRole('button', { name: /erstellen/ })).toHaveCount(0)
})
