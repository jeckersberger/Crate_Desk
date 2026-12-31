import { expect, test, type Page } from '@playwright/test'
import { finance, ids, item, quote } from './finance.fixture'
import { layoutPage } from './document-layout.fixture'
import { pick } from './picker.fixture'
import { mockApi } from './platform.fixture'
import { rentalPeriods, rentalText, translateLine, withoutPeriod } from '../src/pages/Invoices/documentLanguage'

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const german = 'Lautsprecher, Miete 01.05.2026 bis 03.05.2026', english = 'Lautsprecher, rental 1 May 2026 to 3 May 2026'

test('the customer decides the language of a new quote, own texts stay untouched', async ({ page }) => {
  const { writes } = await finance(page, '/quotes/new', { language: 'en' })
  await page.locator('#quote-outro_text').fill('Bis bald in Fürth!')
  await expect(page.locator('#quote-intro_text')).toHaveValue('Gerne unterbreiten wir Ihnen folgendes Angebot:')
  await pick(page, 'Kunde aus Kontakten', 'Muster GmbH')
  await expect(page.getByLabel('Sprache des Belegs')).toHaveValue('en')
  await expect(page.locator('#quote-intro_text')).toHaveValue('We are pleased to offer you the following:')
  await expect(page.locator('#quote-outro_text')).toHaveValue('Bis bald in Fürth!')

  await button(page, '+ Gerät oder Set hinzufügen').click()
  await page.getByLabel('Mietbeginn').fill('2026-05-01')
  await page.getByLabel('Mietende').fill('2026-05-03')
  await pick(page, 'Gerät', 'Lautsprecher')
  await button(page, 'Als Position hinzufügen').click()
  const description = page.locator('#line-1-description')
  await expect(description).toHaveValue(english)
  await page.getByLabel('Sprache des Belegs').selectOption('de')
  await expect(description).toHaveValue(german)
  await expect(page.locator('#quote-intro_text')).toHaveValue('Gerne unterbreiten wir Ihnen folgendes Angebot:')
  await page.getByLabel('Sprache des Belegs').selectOption('en')
  await button(page, 'Angebot speichern').click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].body).toMatchObject({ language: 'en', intro_text: 'We are pleased to offer you the following:', outro_text: 'Bis bald in Fürth!', items: [{ description: english, unit: 'Stück' }] })
})

test('a saved English quote opens unchanged and names its language', async ({ page }) => {
  const { writes } = await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ status: 'draft', language: 'en', intro_text: 'Hello' })], items: [item({ description: english })] })
  await expect(page.getByText('Sprache', { exact: true }).locator('..')).toContainText('English')
  await page.goto(`/quotes/${ids.quote}/edit`)
  await expect(page.getByLabel('Sprache des Belegs')).toHaveValue('en')
  await expect(page.locator('#line-1-description')).toHaveValue(english)
  await button(page, 'Angebot speichern').click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].body).toMatchObject({ language: 'en', intro_text: 'Hello' })
})

test('rental periods can be read back in every language', () => {
  const span = ['2026-05-01T16:00:00Z', '2026-05-03'] as const
  const de = rentalText('de', 'Truss', ...span), en = rentalText('en', 'Truss', ...span)
  expect(de).toBe('Truss, Miete 01.05.2026, 18:00 Uhr bis 03.05.2026')
  expect(en).toBe('Truss, rental 1 May 2026, 18:00 to 3 May 2026')
  expect(translateLine(de, 'en')).toBe(en)
  expect(translateLine(en, 'de')).toBe(de)
  expect(translateLine(en, 'en')).toBe(en)
  expect(rentalPeriods(en)).toEqual(rentalPeriods(de))
  expect(rentalPeriods(de)).toEqual([{ start: '2026-05-01', startTime: '18:00', end: '2026-05-03', endTime: '' }])
  expect([withoutPeriod(en), withoutPeriod(de), withoutPeriod('Beschallung')]).toEqual(['Truss', 'Truss', 'Beschallung'])
})

test('own layout texts are translated beside the preview, texts of CrateDesk are not asked for', async ({ page }) => {
  const server = await layoutPage(page)
  await expect.poll(() => server.previews.length).toBeGreaterThan(0)
  expect(server.previews[0]).toMatchObject({ language: 'de' })
  await page.getByLabel('Sprache der Vorschau').selectOption('en')
  await expect(page.getByText('Dieser Beleg hat keine eigenen Texte.', { exact: false })).toBeVisible()
  await expect.poll(() => server.previews.at(-1)).toMatchObject({ language: 'en' })

  await page.locator('summary', { hasText: /^Texte$/ }).click()
  await page.getByLabel('Schlusstext', { exact: true }).fill('Danke für Ihren Auftrag!')
  await expect(page.getByText('Ohne Übersetzung erscheint der deutsche Text.', { exact: false })).toBeVisible()
  await page.getByLabel('Danke für Ihren Auftrag!', { exact: true }).fill('Thank you for your order!')
  await expect(page.getByText('Alle eigenen Texte dieses Belegs sind übersetzt.', { exact: false })).toBeVisible()
  await button(page, 'Speichern').click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(server.saves).toMatchObject([{ settings: { translations: { en: { 'Danke für Ihren Auftrag!': 'Thank you for your order!' } } } }])
})

test('customers see an English quote in English and can switch', async ({ page }) => {
  const token = 'a'.repeat(43)
  const answer = {
    quote: { language: 'en', quote_number: 'AN-2026-00001', status: 'sent', customer_name: 'Customer Ltd', subject: 'Festival', intro_text: '', outro_text: '', quote_date: '2026-03-01', valid_until: '2026-04-01', kleinunternehmer: false, payment_terms_days: 14, discount_pct: 0,
      total_net: 10_000, total_vat: 1_900, total_gross: 11_900, vat_groups: [{ rate: 1900, net: 10_000, vat: 1_900 }], customer_response: '', responded_at: null, can_respond: true },
    items: [{ position: 1, description: 'PA system', quantity: 2, unit: 'days', unit_price: 5_000, vat_rate: 1900, discount_pct: 0, total_net: 10_000 }],
    company: { name: 'Verleih', street: '', zip: '', city: '', phone: '', email: '' },
  }
  await mockApi(page, (_request, url) => url.pathname.startsWith('/api/v1/public/quotes/') ? { data: answer } : undefined)
  await page.goto(`/portal/quote/${token}`)
  await expect(page.getByRole('heading', { name: 'Quote AN-2026-00001' })).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute('lang', 'en')
  await button(page, 'Deutsch').click()
  await expect(page.getByRole('heading', { name: 'Angebot AN-2026-00001' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Angebot AN-2026-00001' })).toBeVisible()
})
