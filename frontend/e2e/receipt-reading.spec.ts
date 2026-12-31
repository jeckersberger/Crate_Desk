import { expect, test, type Page } from '@playwright/test'
import { day, expense, finance, ids, reading } from './finance.fixture'

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const dialog = (page: Page) => page.getByRole('dialog')
const confirm = (page: Page, name: string) => dialog(page).getByRole('button', { name, exact: true }).click()
const photo = { name: 'beleg.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64') }
const answer = (values = {}) => (_: string, at: string) => at === '/expenses/read-receipt' ? { data: reading(values) } : undefined
const choose = (page: Page) => page.getByLabel('Belegdatei').first().setInputFiles(photo)

test.describe('Belege auslesen', () => {
  test('Foto füllt das Formular, Unsicheres ist markiert und wird mitgespeichert', async ({ page }) => {
    const { writes } = await finance(page, '/expenses', {}, 'admin', answer({ unsure: ['amount', 'expense_date'] }))
    await choose(page)
    await expect(page.locator('#expense-amount')).toHaveValue('119,00')
    await expect(page.locator('#expense-vendor')).toHaveValue('Kabelhandel')
    await expect(page.locator('#expense-description')).toHaveValue('Rechnung R-4711 – Kabelhandel')
    await expect(page.locator('#expense-category_id')).toHaveValue(ids.category)
    await expect(dialog(page).getByRole('img', { name: 'Vorschau des Belegs' })).toBeVisible()
    await expect(dialog(page).getByText('Bitte prüfen')).toHaveCount(2)
    await dialog(page).getByRole('button', { name: 'Belegdatum bestätigen' }).click()
    await expect(dialog(page).getByText('Bitte prüfen')).toHaveCount(1)
    await confirm(page, 'Ausgabe speichern')
    await expect(page.getByText('Ausgabe gespeichert')).toBeVisible()
    expect(writes[0]).toMatchObject({ path: '/expenses', body: { amount: 11_900, vat_rate: 1900, vendor: 'Kabelhandel', expense_date: day(-3), review_fields: ['amount'] } })
    expect(writes[1].path).toBe(`/expenses/${ids.expense}/receipts`)
  })

  test('Ändern gilt als geprüft, und eigene Eingaben bleiben stehen', async ({ page }) => {
    const { writes } = await finance(page, '/expenses', {}, 'admin', answer())
    await button(page, '+ Neue Ausgabe').click()
    await page.locator('#expense-description').fill('Kabel fürs Lager')
    await dialog(page).getByLabel('Belegdatei').setInputFiles(photo)
    await expect(page.locator('#expense-amount')).toHaveValue('119,00')
    await expect(page.locator('#expense-description')).toHaveValue('Kabel fürs Lager')
    await page.locator('#expense-amount').fill('118,00')
    await expect(dialog(page).getByText('Bitte prüfen')).toHaveCount(0)
    await confirm(page, 'Ausgabe speichern')
    await expect(page.getByText('Ausgabe gespeichert')).toBeVisible()
    expect(writes[0].body).toMatchObject({ amount: 11_800, description: 'Kabel fürs Lager', review_fields: [] })
  })

  test('Mehrere Steuersätze, doppelter Beleg und E-Rechnung werden erklärt', async ({ page }) => {
    const mixed = { amount: 5_000, vat_rate: null, unsure: ['vat_rate'], hints: ['mixed_vat'], duplicate_id: ids.expense, e_invoice: true, vat_lines: [{ rate: 1900, gross: 3_000, vat: 479 }, { rate: 700, gross: 2_000, vat: 131 }] }
    const { writes } = await finance(page, '/expenses', {}, 'admin', answer(mixed))
    await choose(page)
    await expect(page.locator('#expense-vat')).toHaveValue('')
    await expect(dialog(page).getByRole('link', { name: 'Vorhandene Ausgabe ansehen' })).toHaveAttribute('href', `/expenses?id=${ids.expense}`)
    await expect(dialog(page).getByRole('button', { name: 'Als E-Rechnung öffnen' })).toBeVisible()
    await dialog(page).getByRole('button', { name: 'Ausgabe speichern' }).click()
    await expect(dialog(page).getByRole('alert')).toContainText('Steuersatz')
    await dialog(page).getByRole('button', { name: /^7 %/ }).click()
    await expect(page.locator('#expense-amount')).toHaveValue('20,00')
    await confirm(page, 'Ausgabe speichern')
    await expect(page.getByText('Ausgabe gespeichert')).toBeVisible()
    expect(writes[0].body).toMatchObject({ amount: 2_000, vat_rate: 700, review_fields: [] })
  })

  test('Ohne Texterkennung lässt sich die Ausgabe von Hand speichern', async ({ page }) => {
    const { writes } = await finance(page, '/expenses')
    await choose(page)
    await expect(dialog(page).getByText(/fehlt die Texterkennung/)).toBeVisible()
    await page.locator('#expense-description').fill('Kabel')
    await page.locator('#expense-amount').fill('10')
    await confirm(page, 'Ausgabe speichern')
    await expect(page.getByText('Ausgabe gespeichert')).toBeVisible()
    expect(writes.map(write => write.path)).toEqual(['/expenses', `/expenses/${ids.expense}/receipts`])
  })

  test('Unsicher gelesene Ausgaben sind auffindbar und erst nach Bestätigung freigebbar', async ({ page }) => {
    const { writes, reads } = await finance(page, '/expenses', { expenses: [expense({ review_fields: ['amount', 'vendor'] })] })
    await expect(page.getByRole('cell', { name: /Unsicher gelesen/ })).toBeVisible()
    await page.locator('#expense-status').selectOption('review')
    await expect.poll(() => reads.some(read => read.startsWith('/expenses?review=true'))).toBe(true)
    expect(reads.some(read => read.includes('status=review'))).toBe(false)
    await page.getByRole('link', { name: 'Mikrofonkabel' }).click()
    await expect(page.getByText('Unsicher gelesen: Betrag, Lieferant')).toBeVisible()
    await expect(button(page, 'Freigeben')).toBeDisabled()
    await button(page, 'Angaben stimmen').click()
    await expect(page.getByText('Angaben bestätigt')).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ method: 'PUT', path: `/expenses/${ids.expense}`, body: { review_fields: [] } })
    await expect(button(page, 'Freigeben')).toBeEnabled()
  })
})
