import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'
import { mockApi, signIn, tenantId, userId, type Reply, type Role } from './platform.fixture'

const customerId = '11111111-1111-4111-8111-111111111111'
const personId = '22222222-2222-4222-8222-222222222222'
const projectId = '33333333-3333-4333-8333-333333333333'
const formerId = '44444444-4444-4444-8444-444444444444'
const activeId = '55555555-5555-4555-8555-555555555555'
const crewId = '66666666-6666-4666-8666-666666666666'
const at = '2026-10-04T10:00:00Z'

const texts = Object.fromEntries(['email', 'phone', 'mobile', 'website', 'billing_address_street', 'billing_address_zip', 'billing_address_city', 'billing_address_country',
  'shipping_address_street', 'shipping_address_zip', 'shipping_address_city', 'shipping_address_country', 'vat_id', 'tax_number', 'leitweg_id', 'electronic_address', 'electronic_address_scheme', 'notes'].map(key => [key, '']))
const customer = { ...texts, id: customerId, tenant_id: tenantId, company_name: 'Erika  Muster', customer_number: 'K-1001', email: 'erika@example.invalid', notes: '<img src=x onerror=alert(1)>', discount_bp: 0, is_active: true, created_at: at, updated_at: at }
const person = { id: personId, customer_id: customerId, first_name: 'Kai', last_name: 'Kontakt', position: '', email: 'kai@example.invalid', phone: '', mobile: '', notes: '', is_primary: true }
const project = { id: projectId, name: 'Sommerfest', contact_name: 'Kai Kontakt', contact_email: '', contact_phone: '0911 1' }
const other = { id: '77777777-7777-4777-8777-777777777777', name: 'Andere Feier', contact_name: 'Jemand anders', contact_email: '', contact_phone: '' }
const member = (id: string, first: string, last: string, active: boolean) => ({ id, tenant_id: tenantId, email: `${first.toLowerCase()}@example.invalid`, first_name: first, last_name: last, role: 'user', is_active: active, created_at: at, updated_at: at })
const users = [member(userId, 'Test', 'Person', true), member(formerId, 'Fred', 'Frueher', false), member(activeId, 'Anna', 'Aktiv', true)]
const free = { open: [], removes: ['Name, Anschrift und Telefonnummern'], keeps: ['Rechnungen bleiben wegen der gesetzlichen Aufbewahrungspflicht unverändert'] }
const one = (row: unknown): Reply => ({ data: [row], meta: { page: 1, per_page: 100, total: 1 } })

/** Die Schreibzugriffe mit Pfad und Inhalt, in der Reihenfolge ihres Eintreffens. */
async function setup(page: Page, answers: Record<string, () => Reply> = {}, role: Role = 'admin') {
  const posts: Array<{ path: string; body: unknown }> = [], reads: URL[] = []
  await signIn(page, role)
  await mockApi(page, (request, url) => {
    const key = `${request.method()} ${url.pathname.replace('/api/v1', '').replace(/\/$/, '')}`
    if (request.method() === 'GET') reads.push(url)
    else posts.push({ path: key, body: request.postDataJSON() })
    if (answers[key]) return answers[key]()
    if (key === `GET /customers/${customerId}`) return { data: customer }
    if (key === `GET /customers/${customerId}/contacts`) return one(person)
    if (key === 'GET /users') return { data: users, meta: { page: 1, per_page: 100, total: users.length } }
    if (key === 'GET /projects') return { data: [project, other], meta: { page: 1, per_page: 100, total: 2 } }
    if (['/tasks', '/quotes', '/invoices', '/invoices/deposits', '/transport-orders', '/audit-logs'].some(path => key === `GET ${path}`)) return { data: [], meta: { page: 1, per_page: 100, total: 0 } }
    return undefined
  })
  return { posts, reads }
}

async function download(page: Page, button: string) {
  const [file] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: button }).click()])
  return { name: file.suggestedFilename(), content: await readFile(await file.path(), 'utf8') }
}

const openCustomer = async (page: Page) => {
  await page.goto(`/contacts/${customerId}`)
  await page.locator('header').getByRole('button', { name: 'Datenschutz' }).click()
}

test('customer disclosure is offered as readable page and as data, without running stored markup', async ({ page }) => {
  const { reads } = await setup(page, {
    [`POST /customers/${customerId}/disclosure`]: () => ({ data: { customer, contacts: [{ ...person, note_entries: [{ id: activeId, content: 'Ruft & schreibt', created_at: at }] }] } }),
    'GET /invoices': () => one({ id: activeId, invoice_number: 'RE-7', customer_name: 'Erika Muster' }),
    'GET /invoices/deposits': () => one({ id: activeId, project_name: 'Sommerfest', amount: 50_000, held: 42_000, status: 'held', movements: [{ id: activeId, kind: 'retained', amount: 8_000, date: '2026-10-05', method: '', reason: 'Kabel fehlt' }] }),
    'GET /quotes': () => one({ id: activeId, quote_number: 'AN-3', public_token: 'geheimer-link' }),
  })
  await openCustomer(page)
  await page.getByRole('button', { name: 'Auskunft zusammenstellen' }).click()
  await expect(page.getByRole('list', { name: 'Gefundene Angaben' })).toContainText('Rechnungen: 1')
  await expect(page.getByText('Die Auskunft ist unvollständig.')).toHaveCount(0)

  const html = await download(page, 'Lesbare Fassung herunterladen')
  expect(html.name).toMatch(/^auskunft-personendaten-\d{4}-\d\d-\d\d\.html$/)
  expect(html.content).toContain('&lt;img src=x onerror=alert(1)&gt;')
  expect(html.content).not.toContain('<img')
  expect(html.content).toContain('Ruft &amp; schreibt')
  expect(html.content).toContain('RE-7')
  expect(html.content).toContain('Einbehalt')
  expect(html.content).toContain('Datensicherungen')

  const data = (await download(page, 'Daten als JSON')).content
  for (const content of [html.content, data]) {
    expect(content).toContain('AN-3')
    expect(content).toContain('Kabel fehlt')
    expect(content).not.toContain('geheimer-link')
  }
  const json = JSON.parse(data)
  expect(json.vollstaendig).toBe(true)
  expect(json.bereiche.find((part: { titel: string }) => part.titel === 'Gesprächsnotizen').eintraege[0]).toMatchObject({ person: 'Kai Kontakt', content: 'Ruft & schreibt' })
  for (const path of ['projects', 'tasks', 'quotes', 'invoices']) {
    const calls = reads.filter(url => url.pathname.replace(/\/$/, '') === `/api/v1/${path}` && url.searchParams.has('customer_id'))
    expect(calls.map(url => url.searchParams.get('customer_id')), path).toContain(customerId)
  }
})

test('a source that fails is named on screen and in the file', async ({ page }) => {
  await setup(page, {
    [`POST /customers/${customerId}/disclosure`]: () => ({ data: { customer, contacts: [] } }),
    'GET /quotes': () => ({ status: 500, error: { code: 'INTERNAL', message: 'pq: kaputt' } }),
  })
  await openCustomer(page)
  await page.getByRole('button', { name: 'Auskunft zusammenstellen' }).click()
  await expect(page.getByRole('alert')).toContainText('Angebote: Der Server hat die Anfrage nicht verarbeitet.')
  const html = await download(page, 'Lesbare Fassung herunterladen')
  expect(html.content).toContain('Diese Auskunft ist unvollständig.')
  expect(html.content).not.toContain('pq: kaputt')
  expect(JSON.parse((await download(page, 'Daten als JSON')).content).vollstaendig).toBe(false)
})

test('without the master data there is no file', async ({ page }) => {
  await setup(page, { [`POST /customers/${customerId}/disclosure`]: () => ({ status: 500, error: { code: 'INTERNAL', message: 'x' } }) })
  await openCustomer(page)
  await page.getByRole('button', { name: 'Auskunft zusammenstellen' }).click()
  await expect(page.getByRole('alert')).toContainText('Die Auskunft wurde nicht erstellt.')
  await expect(page.getByRole('button', { name: 'Lesbare Fassung herunterladen' })).toHaveCount(0)
})

test('open work blocks the removal and is listed', async ({ page }) => {
  const { posts } = await setup(page, {
    [`POST /customers/${customerId}/anonymization/preview`]: () => ({ data: { ...free, open: [{ kind: 'invoice', id: projectId, label: 'Rechnung RE-7', reason: 'Noch nicht bezahlt' }] } }),
  })
  await openCustomer(page)
  await page.getByRole('button', { name: 'Prüfen, was entfernt wird' }).click()
  await expect(page.getByRole('alert')).toContainText('Rechnung RE-7')
  await expect(page.getByRole('alert')).toContainText('Noch nicht bezahlt')
  await expect(page.getByRole('button', { name: 'Endgültig entfernen' })).toHaveCount(0)
  expect(posts.map(post => post.path)).toEqual([`POST /customers/${customerId}/anonymization/preview`])
})

test('a customer is removed only after typing the name and is locked afterwards', async ({ page }) => {
  let done = false
  const { posts } = await setup(page, {
    [`GET /customers/${customerId}`]: () => ({ data: done ? { ...customer, ...texts, company_name: 'Anonymisierter Kunde K-1001', is_active: false, anonymized_at: at } : customer }),
    [`GET /customers/${customerId}/contacts`]: () => done ? { data: [], meta: { page: 1, per_page: 100, total: 0 } } : one(person),
    [`POST /customers/${customerId}/anonymization/preview`]: () => ({ data: free }),
    [`POST /customers/${customerId}/anonymization`]: () => { done = true; return { data: null } },
  })
  await openCustomer(page)
  await page.getByRole('button', { name: 'Prüfen, was entfernt wird' }).click()
  await expect(page.getByText('gesetzlichen Aufbewahrungspflicht')).toBeVisible()
  await expect(page.getByText('Das lässt sich nicht rückgängig machen.')).toBeVisible()
  const remove = page.getByRole('button', { name: 'Endgültig entfernen' }), field = page.getByLabel(/Zur Bestätigung/)
  await expect(remove).toBeDisabled()
  await field.fill('Erika')
  await expect(remove).toBeDisabled()
  await field.fill('Erika Muster')
  await remove.click()
  await expect(page.getByRole('heading', { name: 'Anonymisierter Kunde K-1001' })).toBeVisible()
  await expect(page.getByText(/endgültig entfernt\. Der Eintrag bleibt/)).toBeVisible()
  for (const name of ['Datenschutz', 'Bearbeiten', 'Wiederherstellen', '+ Ansprechpartner']) await expect(page.getByRole('button', { name, exact: true })).toHaveCount(0)
  expect(posts.at(-1)).toEqual({ path: `POST /customers/${customerId}/anonymization`, body: { confirm: 'Erika Muster' } })
})

test('a refused removal keeps the dialog open with the reason', async ({ page }) => {
  await setup(page, {
    [`POST /customers/${customerId}/anonymization/preview`]: () => ({ data: free }),
    [`POST /customers/${customerId}/anonymization`]: () => ({ status: 409, error: { code: 'OPEN_ITEMS', message: 'Es gibt noch offene Vorgänge.' } }),
  })
  await openCustomer(page)
  await page.getByRole('button', { name: 'Prüfen, was entfernt wird' }).click()
  await page.getByLabel(/Zur Bestätigung/).fill('Erika Muster')
  await page.getByRole('button', { name: 'Endgültig entfernen' }).click()
  await expect(page.getByRole('alert')).toContainText('Nicht entfernt. Es gibt noch offene Vorgänge.')
})

test('a contact person gets only the projects that name them', async ({ page }) => {
  await setup(page, { [`POST /contacts/${personId}/disclosure`]: () => ({ data: { contacts: [{ ...person, note_entries: [] }] } }) })
  await page.goto(`/contacts/${customerId}`)
  await page.getByRole('row', { name: /Kai Kontakt/ }).getByRole('button', { name: 'Datenschutz' }).click()
  await page.getByRole('button', { name: 'Auskunft zusammenstellen' }).click()
  await expect(page.getByRole('list', { name: 'Gefundene Angaben' })).toContainText('Als Ansprechpartner in Projekten: 1')
  const { content } = await download(page, 'Daten als JSON')
  expect(content).toContain('Sommerfest')
  expect(content).not.toContain('Andere Feier')
})

test('user disclosure follows the linked crew member over all times', async ({ page }) => {
  const { reads } = await setup(page, {
    [`POST /users/${formerId}/disclosure`]: () => ({ data: { user: users[1], sessions: [{ id: activeId, ip_address: '192.0.2.7' }], invitations: [] } }),
    'GET /crew': () => ({ data: [{ id: crewId, user_id: formerId, first_name: 'Fred' }, { id: activeId, user_id: activeId, first_name: 'Anna' }] }),
    'GET /crew-booking-requests': () => ({ data: [{ id: projectId, crew_member_id: crewId }, { id: formerId, crew_member_id: activeId }] }),
  })
  await page.goto('/settings/users')
  await page.getByRole('row', { name: /Fred Frueher/ }).getByRole('button', { name: 'Datenschutz' }).click()
  await page.getByRole('button', { name: 'Auskunft zusammenstellen' }).click()
  const found = page.getByRole('list', { name: 'Gefundene Angaben' })
  await expect(found).toContainText('Anmeldungen: 1')
  await expect(found).toContainText('Crew-Eintrag: 1')
  await expect(found).toContainText('Einsatzanfragen: 1')
  const times = reads.find(url => url.pathname.endsWith('/time-tracking/entries'))
  expect(times?.searchParams.get('member_id')).toBe(crewId)
  expect(times?.searchParams.get('from')).toBe('2000-01-01')
  expect(reads.find(url => url.pathname.endsWith(`/${crewId}/availability-blocks`))?.searchParams.get('from')).toBe('2000-01-01')
  expect(reads.find(url => url.pathname.endsWith('/audit-logs'))?.searchParams.get('user_id')).toBe(formerId)
})

test('only locked accounts of others can be removed', async ({ page }) => {
  const { posts } = await setup(page, {
    [`POST /users/${formerId}/anonymization/preview`]: () => ({ data: free }),
    [`POST /users/${formerId}/anonymization`]: () => ({ data: null }),
  })
  await page.goto('/settings/users')
  const open = (name: RegExp) => page.getByRole('row', { name }).getByRole('button', { name: 'Datenschutz' }).click()
  await open(/Anna Aktiv/)
  await expect(page.getByText('Bitte zuerst den Zugang sperren.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Prüfen, was entfernt wird' })).toHaveCount(0)
  await page.keyboard.press('Escape')
  await open(/Test Person/)
  await expect(page.getByText('Das eigene Konto lässt sich nicht entfernen.')).toBeVisible()
  await page.keyboard.press('Escape')
  await open(/Fred Frueher/)
  await page.getByRole('button', { name: 'Prüfen, was entfernt wird' }).click()
  await expect(page.getByText('Zur Bestätigung bitte „Fred Frueher“ eintippen')).toHaveCSS('text-transform', 'none')
  await page.getByLabel(/Zur Bestätigung/).fill('Fred Frueher')
  await page.getByRole('button', { name: 'Endgültig entfernen' }).click()
  await expect(page.getByText('Personendaten entfernt').first()).toBeVisible()
  expect(posts.at(-1)).toEqual({ path: `POST /users/${formerId}/anonymization`, body: { confirm: 'Fred Frueher' } })
})

test('an anonymized account cannot be unlocked', async ({ page }) => {
  await setup(page, { 'GET /users': () => ({ data: [users[0], { ...users[1], first_name: 'Ehemalige', last_name: 'Person', email: 'geloescht-1@anonymisiert.invalid', anonymized_at: at }], meta: { page: 1, per_page: 100, total: 2 } }) })
  await page.goto('/settings/users')
  const row = page.getByRole('row', { name: /Ehemalige Person/ })
  await expect(row).toContainText('Personendaten entfernt')
  await expect(row.getByRole('button')).toHaveCount(0)
  await expect(row).not.toContainText('anonymisiert.invalid')
})

for (const role of ['manager', 'user', 'viewer'] as const) {
  test(`${role} does not see the privacy functions`, async ({ page }) => {
    await setup(page, {}, role)
    await page.goto(`/contacts/${customerId}`)
    await expect(page.getByText('Kai Kontakt')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Datenschutz' })).toHaveCount(0)
  })
}
