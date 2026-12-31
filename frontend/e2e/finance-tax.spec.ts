import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'
import { day, expense, finance, id, ids } from './finance.fixture'

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const dialog = (page: Page) => page.getByRole('dialog')
const confirm = (page: Page, name: string) => dialog(page).getByRole('button', { name, exact: true }).click()

test.describe('Steuer (EÜR)', () => {
  test('Zahltag beim Erfassen und nach der Freigabe eintragen', async ({ page }) => {
    const { writes } = await finance(page, '/expenses')
    await button(page, '+ Neue Ausgabe').click()
    await page.locator('#expense-description').fill('Parkgebühr')
    await page.locator('#expense-amount').fill('5,00')
    await page.locator('#expense-payment_method').selectOption('cash')
    await expect(page.locator('#expense-paid_date')).toHaveValue(day())
    await page.locator('#expense-paid_date').fill(day(1))
    await dialog(page).getByRole('button', { name: 'Ausgabe speichern' }).click()
    await expect(dialog(page).getByRole('alert')).toContainText('nicht in der Zukunft')
    await page.locator('#expense-paid_date').fill('')
    await confirm(page, 'Ausgabe speichern')
    await expect(page.getByText('Ausgabe gespeichert')).toBeVisible()
    expect(writes[0].body).toMatchObject({ payment_method: 'cash', paid_date: '' })
    await expect(button(page, 'Als bezahlt eintragen')).toHaveCount(0)
    await button(page, 'Freigeben').click()
    await expect(dialog(page)).toContainText('später einmalig nachtragen')
    await confirm(page, 'Verbindlich freigeben')
    await button(page, 'Als bezahlt eintragen').click()
    await page.locator('#paid-date').fill(day(1))
    await expect(dialog(page).getByRole('button', { name: 'Zahltag festschreiben' })).toBeDisabled()
    await page.locator('#paid-date').fill(day(-1))
    await confirm(page, 'Zahltag festschreiben')
    await expect(page.getByText('Zahltag eingetragen')).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ method: 'PATCH', path: `/expenses/${ids.expense}/paid`, body: { paid_date: day(-1) } })
    await expect(button(page, 'Als bezahlt eintragen')).toHaveCount(0)
  })

  test('Jahresübersicht zählt nach Zahltag und liefert die Buchungsliste', async ({ page }) => {
    const year = day().slice(0, 4), paid = `${year}-01-01`
    const payment = (values: Record<string, unknown>) => ({ id: id('9'), invoice_id: ids.invoice, invoice_number: 'RE-1', customer_name: 'Muster GmbH', payment_date: paid, payment_method: 'bank_transfer', reference: '', reversed: false, created_at: `${paid}T10:00:00Z`, ...values })
    await finance(page, '/expenses?view=income', {
      payments: [payment({ amount: 50_000 }), payment({ id: id('8'), amount: -10_000, reference: 'Zurücküberwiesen', reverses_payment_id: id('9') })],
      expenses: [
        expense({ status: 'approved', paid_date: paid, category_id: ids.category, receipt_count: 1, description: '=Kabel;lang' }),
        expense({ id: ids.created, status: 'approved', paid_date: paid, description: 'Mischpult', amount: 119_000, vat_amount: 19_000, net_amount: 100_000, receipt_count: 1 }),
        expense({ id: ids.receipt, status: 'approved', description: 'Miete Lager' }),
        expense({ id: ids.device, status: 'cancelled', paid_date: paid, description: 'Storniert' }),
      ],
    })
    const totals = page.getByRole('group', { name: 'Jahreswerte' })
    for (const value of ['400,00 €', '1.309,00 €', '-909,00 €']) await expect(totals).toContainText(value)
    const checks = page.getByRole('region', { name: 'Vor der Steuererklärung prüfen' })
    await expect(checks.getByRole('row', { name: /Miete Lager/ })).toContainText('Zählt noch nicht: Zahltag fehlt')
    await expect(checks.getByRole('row', { name: /Mischpult/ })).toContainText('Kategorie fehlt; Über 800 € netto')
    await expect(checks.getByRole('row')).toHaveCount(3)
    await expect(page.getByText('Kleinunternehmerregelung ist in den Einstellungen nicht aktiv')).toBeVisible()
    const download = page.waitForEvent('download')
    await button(page, 'Alle Buchungen als CSV').click()
    const lines = (await readFile((await (await download).path())!, 'utf8')).split('\r\n')
    expect(lines).toHaveLength(5)
    expect(lines[1]).toBe(`01.01.${year};Einnahme;RE-1;Muster GmbH;Zahlung;Einnahme;;500,00;;`)
    expect(lines[2]).toContain('Gegenbuchung oder Rückzahlung: Zurücküberwiesen;Einnahme;;-100,00;;')
    expect(lines[3]).toBe(`01.01.${year};Ausgabe;;Kabelhandel;"'=Kabel;lang";Material;3400;;119,00;`)
    await checks.getByRole('link', { name: 'Miete Lager' }).click()
    await expect(button(page, 'Als bezahlt eintragen')).toBeVisible()
  })
})
