import { expect, test, type Page } from '@playwright/test'
import { finance, id, ids, quote, type Row } from './finance.fixture'
import { tenantId, type Reply } from './platform.fixture'

const steps = (page: Page) => page.getByRole('region', { name: 'Nächste Schritte' })
const step = (page: Page, title: string) => steps(page).getByRole('listitem').filter({ has: page.getByText(title, { exact: true }) })
const act = (page: Page, name: string) => steps(page).getByRole('button', { name, exact: true })

/** Belege und Projekt mit eigenem Stand; der Versand scheitert beim ersten Mal. */
function services(status = 'inquiry') {
  const rows: Row[] = [], project: Row = { id: ids.project, tenant_id: tenantId, name: 'Stadtfest', status, budget: 0, customer_id: ids.customer, start_date: '2026-05-01', end_date: '2026-05-03' }
  let mails = 0
  const reply = (method: string, path: string): Reply | undefined => {
    if (path === '/invoices/documents' && method === 'GET') return { data: rows }
    if (path === '/invoices/documents') {
      rows.unshift({ id: ids.created, kind: 'order_confirmation', number: 'AB-2026-00001', document_date: '2026-03-10', customer_name: 'Muster GmbH', quote_id: ids.quote, created_at: '2026-03-10T09:00:00Z' })
      return { data: rows[0], status: 201 }
    }
    if (path === `/invoices/documents/${ids.created}/send`) {
      if (++mails === 1) return { status: 503, error: { code: 'UNAVAILABLE', message: 'Der E-Mail-Dienst ist gerade nicht erreichbar.' } }
      return { data: Object.assign(rows[0], { sent_at: '2026-03-10T10:00:00Z', sent_to: 'kunde@example.invalid' }) }
    }
    if (path === `/projects/${ids.project}` && method === 'GET') return { data: project }
    return undefined
  }
  return { reply, project }
}

test('nach der Zusage führen drei Klicks durch Auftragsbestätigung, Versand und Projekt', async ({ page }) => {
  const { reply, project } = services(), changes: string[] = [], posts: string[] = []
  page.on('request', request => {
    const path = new URL(request.url()).pathname.replace('/api/v1', '')
    if (request.method() !== 'GET') posts.push(`${request.method()} ${path}`)
    if (path.endsWith(`/projects/${ids.project}/status`)) { const next = String((request.postDataJSON() as Row).status); changes.push(next); project.status = next }
  })
  await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ status: 'accepted', project_id: ids.project, customer_response: 'accepted', customer_response_message: 'Bitte mit Aufbau', customer_response_at: '2026-03-10T08:00:00Z' })] }, 'manager',
    (method, path) => path === `/projects/${ids.project}/status` ? { data: project } : reply(method, path))
  await expect(page.getByText('Bitte mit Aufbau')).toBeVisible()
  await expect(step(page, 'Auftragsbestätigung senden').getByRole('button')).toHaveCount(0)
  expect(posts).toEqual([])

  await act(page, 'Auftragsbestätigung erstellen').click()
  await expect(step(page, 'Auftragsbestätigung erstellen').getByText('Erledigt')).toBeVisible()
  await act(page, 'Per E-Mail senden').click()
  await expect(page.getByText('Der E-Mail-Dienst ist gerade nicht erreichbar.')).toBeVisible()
  await act(page, 'Per E-Mail senden').click()
  await expect(step(page, 'Auftragsbestätigung senden')).toContainText('an kunde@example.invalid')
  await expect(act(page, 'Per E-Mail senden')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'AB-2026-00001 erneut senden' })).toBeEnabled()

  await act(page, 'Projekt bestätigen').click()
  await expect(step(page, 'Projekt bestätigen').getByText('Erledigt')).toBeVisible()
  expect(changes).toEqual(['offer_sent', 'confirmed'])
})

test('ein bereits bestätigtes Projekt ist erledigt, ein storniertes nicht', async ({ page }) => {
  for (const [status, done] of [['confirmed', 1], ['cancelled', 0]] as const) {
    await page.unrouteAll()
    await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ status: 'accepted', project_id: ids.project })] }, 'admin', services(status).reply)
    await expect(step(page, 'Projekt bestätigen').getByRole('link', { name: 'Stadtfest' })).toBeVisible()
    await expect(step(page, 'Projekt bestätigen').getByText('Erledigt')).toHaveCount(done)
    await expect(act(page, 'Projekt bestätigen')).toHaveCount(0)
  }
})

test('ohne E-Mail-Adresse wird kein Versand angeboten, ohne Zusage keine Schritte', async ({ page }) => {
  const { reply } = services()
  await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ status: 'accepted', customer_email: '' }), quote({ id: id('9'), status: 'declined', customer_response: 'declined' })] }, 'admin', reply)
  await act(page, 'Auftragsbestätigung erstellen').click()
  await expect(step(page, 'Auftragsbestätigung senden')).toContainText('keine E-Mail-Adresse')
  await expect(act(page, 'Per E-Mail senden')).toHaveCount(0)
  await expect(act(page, 'Projekt anlegen')).toBeVisible()
  await page.goto(`/quotes/${id('9')}`)
  await expect(page.getByText('Der Kunde hat das Angebot abgelehnt')).toBeVisible()
  await expect(steps(page)).toHaveCount(0)
})
