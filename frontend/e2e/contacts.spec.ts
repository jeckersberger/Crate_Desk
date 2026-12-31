import { expect, test } from '@playwright/test'
import { mockApi, signIn, type Role } from './platform.fixture'

const id = '7a1c55a0-9f3e-4d3c-8f55-0a4c7f1b2d33'
const personId = '8a1c55a0-9f3e-4d3c-8f55-0a4c7f1b2d34'
const texts = ['company_name', 'customer_number', 'email', 'phone', 'mobile', 'website', 'billing_address_street', 'billing_address_zip', 'billing_address_city', 'billing_address_country',
  'shipping_address_street', 'shipping_address_zip', 'shipping_address_city', 'shipping_address_country', 'vat_id', 'tax_number', 'leitweg_id', 'electronic_address', 'electronic_address_scheme', 'notes']
const customer = (values: object = {}) => ({
  ...Object.fromEntries(texts.map(key => [key, ''])), id, tenant_id: '0c6a593d-f172-4d54-88be-a2608cfdf64c', company_name: 'Müller Bühnenbau', billing_address_city: 'Köln', email: 'buero@example.invalid',
  is_active: true, created_at: '2026-01-01T08:00:00Z', updated_at: '2026-01-01T08:00:00Z', ...values,
})
const person = { id: personId, customer_id: id, first_name: 'Jörg', last_name: 'Weiß', position: '', email: '', phone: '', mobile: '', notes: '', is_primary: true }

async function open(page: import('@playwright/test').Page, path: string, role: Role = 'admin') {
  const calls: { call: string; body: Record<string, unknown> | null }[] = []
  const lists: string[] = []
  let current = customer()
  let persons: object[] = []
  await signIn(page, role)
  await mockApi(page, (request, url) => {
    const method = request.method(), at = url.pathname
    if (method !== 'GET') calls.push({ call: `${method} ${at}`, body: request.postDataJSON() as Record<string, unknown> | null })
    if (at === '/api/v1/customers' && method === 'GET') { lists.push(url.search); return { data: [current], meta: { page: 1, per_page: 25, total: 1 } } }
    if (at === '/api/v1/customers' && method === 'POST') {
      const body = request.postDataJSON() as { company_name: string }
      if (body.company_name === 'Doppelt') return { status: 409, error: { code: 'CONFLICT', message: 'Die Kundennummer ist bereits vergeben.' } }
      current = customer(body)
      return { status: 201, data: current }
    }
    if (at === `/api/v1/customers/${id}` && method === 'PUT') { current = customer({ ...current, ...request.postDataJSON() as object }); return { data: current } }
    if (at === `/api/v1/customers/${id}` && method === 'DELETE') { current = customer({ ...current, is_active: false }); return { data: null } }
    if (at === `/api/v1/customers/${id}`) return { data: current }
    if (at === `/api/v1/customers/${id}/contacts`) return { data: persons }
    if (at === '/api/v1/contacts' && method === 'POST') { persons = [person]; return { status: 201, data: person } }
    return undefined
  })
  await page.goto(path)
  return { calls, lists }
}

test('list searches on the server and creates a contact with the backend fields', async ({ page }) => {
  const { calls, lists } = await open(page, '/contacts')
  await expect(page.getByRole('link', { name: 'Müller Bühnenbau' })).toBeVisible()
  await page.getByLabel('Suche', { exact: true }).fill('Köln')
  await expect.poll(() => lists.at(-1)).toContain('search=K%C3%B6ln')
  await page.getByLabel('Anzeigen').selectOption('1')
  await expect.poll(() => lists.at(-1)).toContain('archived=true')

  await page.goto('/contacts?new=true')
  await page.getByLabel('Firma oder Name *').fill('Öztürk Events')
  await page.getByLabel('Ort', { exact: true }).fill('Fürth')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Öztürk Events' })).toBeVisible()
  expect(calls.map(entry => entry.call)).toEqual(['POST /api/v1/customers'])
  expect(Object.keys(calls[0].body ?? {}).sort()).toEqual([...texts, 'discount_bp', 'document_language'].sort())
  expect(calls[0].body).toMatchObject({ company_name: 'Öztürk Events', billing_address_city: 'Fürth', billing_address_country: 'Deutschland', discount_bp: 0 })
})

test('customer discount: managers change it, other staff keep it unchanged', async ({ page, context }) => {
  const { calls } = await open(page, `/contacts/${id}`, 'manager')
  await expect(page.getByText('Rabatt auf Mietpreise', { exact: true }).locator('..')).toContainText('Keiner')
  await page.getByRole('button', { name: 'Bearbeiten', exact: true }).click()
  await page.getByLabel('Rabatt auf Mietpreise %').fill('120')
  await expect(page.getByText('Bitte einen Wert von 0 bis 100 eingeben.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Speichern' })).toBeDisabled()
  await page.getByLabel('Rabatt auf Mietpreise %').fill('7,5')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('Rabatt auf Mietpreise', { exact: true }).locator('..')).toContainText('7,5 %')
  expect(calls[0]).toMatchObject({ call: `PUT /api/v1/customers/${id}`, body: { discount_bp: 750 } })

  const staff = await context.newPage()
  const other = await open(staff, `/contacts/${id}`, 'user')
  await staff.getByRole('button', { name: 'Bearbeiten', exact: true }).click()
  await expect(staff.getByLabel('Rabatt auf Mietpreise %')).toHaveCount(0)
  await staff.getByRole('button', { name: 'Speichern' }).click()
  await expect.poll(() => other.calls.length).toBe(1)
  expect(other.calls[0].body).toMatchObject({ discount_bp: 0 })
})

test('a rejected contact keeps the form and shows the reason of the server', async ({ page }) => {
  await open(page, '/contacts?new=true')
  await page.getByLabel('Firma oder Name *').fill('Doppelt')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('alert')).toContainText('Die Kundennummer ist bereits vergeben.')
  await expect(page.getByLabel('Firma oder Name *')).toHaveValue('Doppelt')
})

test('contact persons are saved, archiving hides editing and can be undone', async ({ page }) => {
  const { calls } = await open(page, `/contacts/${id}`)
  await page.getByRole('button', { name: '+ Ansprechpartner' }).click()
  await page.getByLabel('Vorname *').fill('Jörg')
  await page.getByLabel('Nachname *').fill('Weiß')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('cell', { name: 'Jörg Weiß' })).toBeVisible()
  expect(calls[0]).toMatchObject({ call: 'POST /api/v1/contacts', body: { customer_id: id, first_name: 'Jörg', last_name: 'Weiß' } })

  await page.getByRole('button', { name: 'Archivieren' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Archivieren' }).click()
  await expect(page.getByRole('button', { name: 'Wiederherstellen' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Bearbeiten' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Wiederherstellen' }).click()
  await expect(page.getByRole('button', { name: 'Archivieren' })).toBeVisible()
  expect(calls.slice(1)).toEqual([{ call: `DELETE /api/v1/customers/${id}`, body: null }, { call: `PUT /api/v1/customers/${id}`, body: { is_active: true } }])
})

test('CSV import reads Windows files, creates persons and lists rejected rows', async ({ page }) => {
  const { calls } = await open(page, '/contacts')
  await page.getByRole('button', { name: 'CSV importieren' }).click()
  const csv = 'Firma;Vorname;Nachname;Straße;Hausnummer;Ort\r\nBäcker GmbH;Jörg;Weiß;Hauptstraße;5;Köln\r\nDoppelt;;;;;\r\n;;;Nur Straße;;\r\n'
  await page.locator('input[type=file]').setInputFiles({ name: 'kontakte.csv', mimeType: 'text/csv', buffer: Buffer.from(csv, 'latin1') })
  await expect(page.getByLabel(/^Hausnummer/)).toHaveValue('house_number')
  await page.getByRole('button', { name: '3 Zeilen übernehmen' }).click()
  await expect(page.getByText('1 von 3 Kontakten übernommen.')).toBeVisible()
  await expect(page.getByText('Zeile 3: Die Kundennummer ist bereits vergeben.')).toBeVisible()
  await expect(page.getByText('Zeile 4: übersprungen, kein Name')).toBeVisible()
  expect(calls[0].body).toMatchObject({ company_name: 'Bäcker GmbH', billing_address_street: 'Hauptstraße 5', billing_address_city: 'Köln' })
  expect(calls[1]).toMatchObject({ call: 'POST /api/v1/contacts', body: { first_name: 'Jörg', last_name: 'Weiß', is_primary: true } })
})

test('invoice details are separate fields and older exports are sorted on import', async ({ page }) => {
  const { calls } = await open(page, `/contacts/${id}`)
  await page.getByRole('button', { name: 'Bearbeiten' }).click()
  await page.getByText('Kundennummer, Steuer und Lieferanschrift').click()
  await page.getByLabel('USt-IdNr.').fill('DE123456789')
  await page.getByText('E-Rechnung', { exact: true }).last().click()
  await page.getByLabel('Leitweg-ID').fill('04011000-1234512345-06')
  await page.getByLabel('Elektronische Adresse für Rechnungen').fill('4012345000009')
  await page.getByLabel('Art der elektronischen Adresse').selectOption('0088')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('region', { name: 'Steuer und E-Rechnung' })).toContainText('4012345000009, GLN (0088)')
  expect(calls[0].body).toMatchObject({ vat_id: 'DE123456789', leitweg_id: '04011000-1234512345-06', electronic_address: '4012345000009', electronic_address_scheme: '0088' })

  await page.goto('/contacts')
  await page.getByRole('button', { name: 'CSV importieren' }).click()
  const csv = 'Name;USt-IdNr. oder Steuernummer\r\nA GmbH;DE 987 654 321\r\nB GmbH;123/456/78901\r\n'
  await page.locator('input[type=file]').setInputFiles({ name: 'alt.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) })
  await page.getByRole('button', { name: '2 Zeilen übernehmen' }).click()
  await expect(page.getByText('2 von 2 Kontakten übernommen.')).toBeVisible()
  expect(calls.slice(1).map(entry => [entry.body?.vat_id, entry.body?.tax_number])).toEqual([['DE987654321', ''], ['', '123/456/78901']])
})

test('viewers can read contacts but not change them', async ({ page }) => {
  await open(page, `/contacts/${id}`, 'viewer')
  await expect(page.getByRole('heading', { name: 'Müller Bühnenbau' })).toBeVisible()
  for (const name of ['Bearbeiten', 'Archivieren', '+ Ansprechpartner']) await expect(page.getByRole('button', { name })).toHaveCount(0)
  await page.getByRole('link', { name: 'Alle Kontakte' }).click()
  await expect(page.getByRole('heading', { name: 'Kontakte' })).toBeVisible()
  await expect(page.getByRole('button', { name: /Neuer Kontakt|importieren/ })).toHaveCount(0)
})
