import { expect, test, type Page } from '@playwright/test'
import { day, finance, ids, invoice, quote, type Row } from './finance.fixture'

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const dialog = (page: Page) => page.getByRole('dialog')
/** 2 % von 119,00 € sind 2,38 €. */
const offering = (values: Row = {}) => invoice({ invoice_date: day(-5), due_date: day(9), cash_discount_pct: 200, cash_discount_days: 10, ...values })
const movement = (values: Row = {}): Row => ({ id: ids.transaction, booking_date: day(-1), value_date: day(-1), amount: 11_662, currency: 'EUR', reference: 'RE-2026-00001', counterparty_name: 'Muster GmbH', counterparty_iban: '', matched_invoice_id: ids.invoice, matched_invoice_number: 'RE-2026-00001', matched_customer_name: 'Muster GmbH', match_confidence: 'high', import_source: 'csv', ...values })

test('Zahlung innerhalb der Frist zieht Skonto ab und gleicht die Rechnung aus', async ({ page }) => {
  const { writes } = await finance(page, `/invoices/${ids.invoice}`, { invoices: [offering()] })
  await expect(page.getByRole('region', { name: 'Angaben' })).toContainText('Skonto2 % bis')
  await button(page, 'Zahlung erfassen').click()
  const deduct = page.getByLabel('Skonto von 2,38 € abziehen')
  await expect(deduct).toBeChecked()
  await expect(page.locator('#payment-amount')).toHaveValue('116,62')
  await expect(page.locator('#payment-amount')).toBeDisabled()
  await deduct.uncheck()
  await expect(page.locator('#payment-amount')).toHaveValue('119,00')
  await deduct.check()
  await button(page, 'Zahlung speichern').click()
  await expect(page.getByText('Zahlung über 116,62 € mit 2,38 € Skonto erfasst')).toBeVisible()
  expect(writes[0].body).toMatchObject({ amount: 11_662, discount: 238 })
  await expect(page.getByLabel('Summen')).toContainText('Skonto2,38 €')
  await expect(page.getByLabel('Summen')).toContainText('Offen0,00 €')
  await expect(page.getByRole('region', { name: 'Zahlungen' })).toContainText('Skonto 2,38 €')
  await expect(button(page, 'Zahlung erfassen')).toHaveCount(0)
})

test('nach Ablauf der Frist ist der Abzug nicht vorgewählt und wird erklärt', async ({ page }) => {
  const { writes } = await finance(page, `/invoices/${ids.invoice}`, { invoices: [offering({ invoice_date: day(-20) })] })
  await button(page, 'Zahlung erfassen').click()
  const deduct = page.getByLabel('Skonto von 2,38 € abziehen')
  await expect(deduct).not.toBeChecked()
  await expect(page.locator('#payment-amount')).toHaveValue('119,00')
  await page.locator('#payment-date').fill(day(-12))
  await expect(deduct).toBeChecked()
  await page.locator('#payment-date').fill(day())
  await deduct.check()
  await expect(dialog(page)).toContainText('Skontofrist war am Zahlungstag schon abgelaufen')
  await deduct.uncheck()
  await button(page, 'Zahlung speichern').click()
  await expect(page.getByText('Zahlung über 119,00 € erfasst')).toBeVisible()
  expect(writes[0].body).toMatchObject({ amount: 11_900 })
  expect(writes[0].body).not.toHaveProperty('discount')
})

test('Bankbuchung mit verspätetem Skontoabzug verlangt eine Entscheidung', async ({ page }) => {
  const { writes } = await finance(page, '/banking', { invoices: [offering({ invoice_date: day(-20) })], transactions: [movement()] })
  await button(page, 'Verbuchen').click()
  const accept = page.getByLabel('2,38 € Skonto trotzdem anerkennen')
  await expect(accept).not.toBeChecked()
  await accept.check()
  await dialog(page).getByRole('button', { name: 'Zahlung verbuchen' }).click()
  await expect(dialog(page)).toHaveCount(0)
  expect(writes[0]).toMatchObject({ path: '/banking/confirm-match', body: { invoice_id: ids.invoice, accept_discount: true } })
})

test('Bankbuchung innerhalb der Frist erklärt den Abzug ohne Rückfrage', async ({ page }) => {
  const { writes } = await finance(page, '/banking', { invoices: [offering()], transactions: [movement()] })
  await button(page, 'Verbuchen').click()
  await expect(dialog(page)).toContainText('Der Kunde hat 2,38 € Skonto abgezogen')
  await dialog(page).getByRole('button', { name: 'Zahlung verbuchen' }).click()
  await expect(dialog(page)).toHaveCount(0)
  expect(writes[0].body).toEqual({ transaction_id: ids.transaction, invoice_id: ids.invoice })
})

test('neue Rechnung übernimmt das Skonto der Standardbedingung und prüft Satz und Frist', async ({ page }) => {
  const terms = { data: { key: 'finance.payment_terms', value: { terms: [], days: 21, cash_discount_pct: 250, cash_discount_days: 7 } } }
  const { writes } = await finance(page, '/invoices/new', {}, 'admin', (_, path) => path === '/config/finance.payment_terms' ? terms : undefined)
  await expect(page.locator('#document-cash-pct')).toHaveValue('2,5')
  await expect(page.locator('#document-cash-days')).toHaveValue('7')
  await page.getByLabel('Name oder Firma *').fill('Muster GmbH')
  await page.getByLabel('Beschreibung').first().fill('Tonanlage')
  await page.getByLabel(/Einzelpreis|Preis/).first().fill('100')
  await page.locator('#document-cash-days').fill('')
  await button(page, 'Entwurf speichern').click()
  await expect(page.getByRole('alert')).toContainText('Für Skonto bitte einen Satz bis 20 % und eine Frist von 1 bis 365 Tagen angeben')
  await page.locator('#document-cash-days').fill('30')
  await button(page, 'Entwurf speichern').click()
  await expect(page.getByRole('alert')).toContainText('Die Skontofrist darf nicht nach der Fälligkeit enden')
  await page.locator('#document-cash-days').fill('10')
  await button(page, 'Entwurf speichern').click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].body).toMatchObject({ cash_discount_pct: 250, cash_discount_days: 10 })
})

test('Proforma bietet kein Skonto an', async ({ page }) => {
  await finance(page, '/invoices/new')
  await expect(page.locator('#document-cash-pct')).toBeVisible()
  await page.locator('#invoice_type').selectOption('proforma')
  await expect(page.locator('#document-cash-pct')).toHaveCount(0)
})

test('Angebot zeigt das vereinbarte Skonto', async ({ page }) => {
  await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ cash_discount_pct: 200, cash_discount_days: 10 })] })
  await expect(page.getByRole('region', { name: 'Angaben' })).toContainText('Skonto2 % bei Zahlung innerhalb von 10 Tagen')
})
