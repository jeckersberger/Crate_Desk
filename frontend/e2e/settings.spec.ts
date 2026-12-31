import { expect, test, type Page } from '@playwright/test'
import { mockApi, signIn, tenantId, type Role } from './platform.fixture'

const tenant = { id: tenantId, name: 'Musterfirma', slug: 'muster', email: 'info@example.invalid', phone: '', address_street: 'Testweg 1', address_zip: '80331', address_city: 'München', address_country: 'DE', tax_number: '', vat_id: '', currency: 'EUR', invoice_prefix: 'RE' }

/** Config store with the backend contract: GET {key,tenant_id,value}, PUT {value} → 204. */
async function open(page: Page, path: string, options: { role?: Role; config?: Record<string, unknown>; failSave?: boolean } = {}) {
  const config: Record<string, unknown> = { ...options.config }
  const writes: Array<{ path: string; body: unknown }> = []
  const categories = [{ id: 'c1', tenant_id: tenantId, name: 'Beleuchtung', icon: '', color: '#ffffff', sort_order: 0, created_at: '2026-01-01T08:00:00Z' }]
  await signIn(page, options.role)
  await mockApi(page, async (request, url, route) => {
    const body = request.method() === 'GET' ? null : request.postDataJSON()
    if (body) writes.push({ path: `${request.method()} ${url.pathname}`, body })
    if (url.pathname.startsWith('/api/v1/config/')) {
      const key = url.pathname.split('/').pop()!
      if (request.method() === 'GET') return { data: { key, tenant_id: tenantId, value: config[key] ?? {} } }
      if (options.failSave) return { status: 500, error: { code: 'INTERNAL', message: 'Speichern nicht möglich' } }
      config[key] = body.value
      await route.fulfill({ status: 204 })
      return 'handled'
    }
    if (url.pathname === '/api/v1/tenants/current') return { data: request.method() === 'GET' ? tenant : Object.assign(tenant, body) }
    if (url.pathname === '/api/v1/categories') {
      if (request.method() === 'GET') return { data: categories }
      const created = { ...categories[0], id: `c${categories.length + 1}`, ...body }
      categories.push(created)
      return { status: 201, data: created }
    }
  })
  await page.goto(path)
  return { config, writes }
}

test('company page stores tenant and invoice details', async ({ page }) => {
  const { config, writes } = await open(page, '/settings/company', { config: { 'company.details': { founded: 1999 } } })
  await expect(page.getByLabel('Unternehmensname')).toHaveValue('Musterfirma')
  await page.getByLabel('Ort').fill('Nürnberg')
  await page.getByLabel('Geschäftsführung').fill('Erika Muster')
  await page.getByLabel('Land').selectOption('AT')
  await page.getByLabel('Ansprechpartner für Rechnungen').fill('Buchhaltung')
  await page.getByLabel('Elektronische Adresse', { exact: true }).fill('rechnung@example.invalid')
  await expect(page.getByText('Bitte die Art der elektronischen Adresse wählen.')).toBeVisible()
  await page.getByLabel('Art der elektronischen Adresse').selectOption('EM')
  await page.getByLabel('Wo läuft CrateDesk?').fill('Eigener Server im Büro.')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(writes[0]).toMatchObject({ path: 'PUT /api/v1/tenants/current', body: { name: 'Musterfirma', address_city: 'Nürnberg', address_country: 'AT' } })
  expect(config['company.details']).toEqual({
    founded: 1999, tax_number: '', vat_id: '', trade_register: '', managing_director: 'Erika Muster',
    contact_name: 'Buchhaltung', contact_phone: '', contact_email: '', electronic_address: 'rechnung@example.invalid', electronic_address_scheme: 'EM',
  })
  expect(writes[0].body).not.toHaveProperty('contact_name')
  expect(config).not.toHaveProperty('industry_profile')
  expect(config['company.legal']).toEqual({ hosting: 'Eigener Server im Büro.', imprint_extra: '', privacy_extra: '' })
})

test('bank details reject a mistyped IBAN and store the compact form', async ({ page }) => {
  const { config, writes } = await open(page, '/settings/bank-details')
  await page.getByLabel('IBAN').fill('DE89 3704 0044 0532 0130 01')
  await expect(page.getByText('Die IBAN ist ungültig')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Speichern' })).toBeDisabled()
  await page.getByLabel('IBAN').fill('de89 3704 0044 0532 0130 00')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(writes).toHaveLength(1)
  expect(config['finance.bank_details']).toEqual({ account_holder: '', iban: 'DE89370400440532013000', bic: '', bank_name: '' })
})

test('payment terms expose the days of the default term', async ({ page }) => {
  const { config } = await open(page, '/settings/payment-terms')
  await page.getByLabel('30 Tage netto als Standard').check()
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(config['finance.payment_terms']).toMatchObject({ days: 30 })
})

test('payment terms carry a cash discount into the default term', async ({ page }) => {
  const { config } = await open(page, '/settings/payment-terms')
  await page.getByLabel('Bezeichnung').fill('30 Tage, 2 % in 10 Tagen')
  await page.locator('#term-days').fill('30')
  await page.getByLabel('Skonto %').fill('2')
  await expect(page.getByRole('button', { name: 'Zahlungsbedingung hinzufügen' })).toBeDisabled()
  await page.getByLabel('Skontofrist (Tage)').fill('40')
  await expect(page.getByRole('status')).toContainText('Die Skontofrist darf nicht länger sein als die Zahlungsfrist.')
  await page.getByLabel('Skontofrist (Tage)').fill('10')
  await page.getByRole('button', { name: 'Zahlungsbedingung hinzufügen' }).click()
  await expect(page.getByRole('cell', { name: '2 % in 10 Tagen', exact: true })).toBeVisible()
  await page.getByLabel('30 Tage, 2 % in 10 Tagen als Standard').check()
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(config['finance.payment_terms']).toMatchObject({ days: 30, cash_discount_pct: 200, cash_discount_days: 10 })
})

test('a failed save shows the server message and no success', async ({ page }) => {
  await open(page, '/settings/tax-exemption', { failSave: true })
  await page.getByRole('checkbox').check()
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('alert')).toContainText('Speichern nicht möglich')
  await expect(page.getByText('Gespeichert', { exact: true })).toHaveCount(0)
})

test('modules hide and show navigation entries', async ({ page }) => {
  const { config } = await open(page, '/settings/modules')
  const navigation = page.locator('a[href="/invoices"]')
  await expect(navigation.first()).toBeVisible()
  await page.getByRole('checkbox', { name: /^Finanzen/ }).uncheck()
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(navigation).toHaveCount(0)
  expect(config['modules.enabled']).not.toContain('finance')
})

test('categories offer the missing suggestions of the industry', async ({ page }) => {
  const { writes } = await open(page, '/settings/categories', { config: { industry_profile: 'event_tech' } })
  await page.getByRole('button', { name: /Kategorien anlegen/ }).click()
  await expect(page.getByRole('button', { name: /Kategorien anlegen/ })).toHaveCount(0)
  await expect.poll(() => writes.length).toBeGreaterThan(1)
  expect(writes.map(write => (write.body as { name: string }).name)).not.toContain('Beleuchtung')
})

test('settings without effect are gone and employees see only their pages', async ({ page }) => {
  await open(page, '/settings/locale', { role: 'viewer' })
  const menu = page.locator('.settings-sidebar')
  await expect(menu.getByRole('link', { name: 'Rollen' })).toBeVisible()
  for (const name of ['Firmendaten', 'Backups', 'Integrationen', 'Nummernkreise', 'Eigene Felder']) await expect(menu.getByRole('link', { name })).toHaveCount(0)
})
