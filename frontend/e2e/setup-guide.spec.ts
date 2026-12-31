import { expect, test, type Page } from '@playwright/test'
import { serve, tenant, type Handler, type Row } from './core.fixture'

/** Eine frisch eingerichtete Firma: Name und Anschrift stehen, sonst fast nichts. */
interface Company { config: Record<string, unknown>; locations: number; ai: boolean; broken?: string }
const fresh = (over: Partial<Company> = {}): Company => ({ config: { 'modules.enabled': ['warehouse', 'projects', 'finance', 'team', 'ai'] }, locations: 0, ai: false, ...over })

const answers = (company: Company): Handler => ({ method, path, body }, reply) => {
  if (path === company.broken) return reply.fail(503, 'Dienst nicht erreichbar')
  const key = /^\/api\/v1\/config\/([\w.]+)$/.exec(path)?.[1]
  if (key === 'modules.enabled') return reply.ok(company.config[key])
  if (key) {
    if (method === 'GET') return reply.ok({ key, value: company.config[key] ?? {} })
    company.config[key] = (body as Row).value
    return reply.route.fulfill({ status: 204 })
  }
  if (path === `/api/v1/tenants/${tenant}` || path === '/api/v1/tenants/current') return reply.ok({ id: tenant, name: 'Muster Verleih', slug: 'muster', address_street: 'Weg 1', address_zip: '90000', address_city: 'Nürnberg' })
  if (path === '/api/v1/locations') return reply.page([], company.locations)
  if (path === '/api/v1/projects/counts') return reply.ok({ current: 0, due: 0, done: 0, all: 0 })
  if (path === '/api/v1/ai/status') return reply.ok({ configured: company.ai, model: 'test' })
  if (path === '/api/v1/ai/complete') return reply.ok({ content: 'Öffnen Sie „Preise“.', model: 'test', tokens_used: 10 })
}
const step = (page: Page, title: string) => page.getByRole('region', { name: 'Einrichtung', exact: true }).getByRole('listitem').filter({ hasText: title })

test('erkennt selbst, was fertig ist, und lässt Unnötiges weglassen', async ({ page }) => {
  const company = fresh({ locations: 3 })
  await serve(page, answers(company), 'admin')
  await page.goto('/setup-guide')
  await expect(step(page, 'Lagerorte').getByText('Erledigt')).toBeAttached()
  await expect(step(page, 'Firmendaten und Steuernummer').getByRole('link', { name: 'Firmendaten eintragen' })).toHaveAttribute('href', '/settings/company')
  await expect(page.getByText(/^1 von \d+ erledigt$/)).toBeVisible()
  const before = Number(/von (\d+)/.exec(await page.getByText(/^1 von \d+ erledigt$/).innerText())![1])

  await page.getByRole('button', { name: 'Bankverbindung: brauche ich nicht' }).click()
  await expect(page.getByText(`1 von ${before - 1} erledigt`)).toBeVisible()
  expect(company.config['setup.guide']).toEqual({ skipped: ['bank'], hidden: false })
  await page.getByRole('button', { name: 'Bankverbindung: doch einrichten' }).click()
  await expect(page.getByText(`1 von ${before} erledigt`)).toBeVisible()
})

test('ein ausgefallener Dienst gilt nicht als offen oder erledigt', async ({ page }) => {
  await serve(page, answers(fresh({ broken: '/api/v1/locations' })), 'admin')
  await page.goto('/setup-guide')
  await expect(step(page, 'Lagerorte').getByText('Konnte nicht geprüft werden').first()).toBeAttached()
  await expect(step(page, 'Firmendaten und Steuernummer')).toBeVisible()
})

test('die Startseite führt zum nächsten Schritt, bis der Hinweis ausgeblendet wird', async ({ page }) => {
  const company = fresh()
  await serve(page, answers(company), 'admin')
  await page.goto('/')
  const notice = page.getByRole('region', { name: 'Einrichtung', exact: true })
  await expect(notice.getByText(/Als Nächstes: Firmendaten und Steuernummer/)).toBeVisible()
  await expect(notice.getByRole('link', { name: 'Firmendaten eintragen' })).toHaveAttribute('href', '/settings/company')
  await notice.getByRole('button', { name: 'Ausblenden' }).click()
  await expect(notice).toHaveCount(0)
  expect(company.config['setup.guide']).toEqual({ skipped: [], hidden: true })
})

test('Mitarbeiter sehen nur die Anleitungen', async ({ page }) => {
  await serve(page, answers(fresh()), 'user')
  await page.goto('/setup-guide')
  await expect(page.getByRole('heading', { name: 'Wie geht das?' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Einrichtung', exact: true })).toHaveCount(0)
  await page.goto('/')
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Einrichtung', exact: true })).toHaveCount(0)
})

test('die Suche findet Anleitungen ohne KI', async ({ page }) => {
  const writes = await serve(page, answers(fresh()), 'admin')
  await page.goto('/setup-guide')
  const help = page.getByRole('region', { name: 'Hilfe', exact: true })
  await help.getByLabel('Wobei brauchen Sie Hilfe?').fill('Wie lege ich eine Staffel an?')
  await expect(help.locator('details').first().getByText('Wie lege ich Staffelpreise an?')).toBeVisible()
  await expect(help.getByRole('link', { name: 'Preise öffnen' })).toBeVisible()
  await expect(help.getByRole('button', { name: 'KI fragen' })).toHaveCount(0)
  await help.getByLabel('Wobei brauchen Sie Hilfe?').press('Enter')
  await help.getByLabel('Wobei brauchen Sie Hilfe?').fill('Quantenphysik')
  await expect(help.getByText(/Dazu gibt es keine Anleitung/)).toBeVisible()
  expect(writes).toEqual([])
})

test('mit KI geht nur die Frage samt Anleitungen hinaus', async ({ page }) => {
  const writes = await serve(page, answers(fresh({ ai: true })), 'admin')
  await page.goto('/setup-guide')
  const help = page.getByRole('region', { name: 'Hilfe', exact: true })
  await help.getByLabel('Wobei brauchen Sie Hilfe?').fill('Wie lege ich eine Staffel an?')
  await expect(step(page, 'Lagerorte').getByText('Offen')).toBeAttached()
  await help.getByRole('button', { name: 'KI fragen' }).click()
  await expect(help.getByText('Öffnen Sie „Preise“.')).toBeVisible()
  const sent = writes.find(write => write.path === '/api/v1/ai/complete')!.body!
  expect(sent.user_message).toBe('Wie lege ich eine Staffel an?')
  expect(sent.system_prompt).toContain('Wie lege ich Staffelpreise an?')
  expect(sent.system_prompt).toContain('Noch offene Schritte der Einrichtung')
  expect(sent.system_prompt).not.toContain('Muster Verleih')
  expect(String(sent.system_prompt).length).toBeLessThan(19_000)
})
