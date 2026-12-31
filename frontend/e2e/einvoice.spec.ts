import { expect, test, type Page } from '@playwright/test'
import { finance, ids, incoming, invoice, item } from './finance.fixture'

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const region = (page: Page, name: string) => page.getByRole('region', { name, exact: true })
const draft = (values = {}) => invoice({
  status: 'draft', invoice_number: '', finalized_at: undefined, e_invoice_format: 'xrechnung', customer_street: 'Rathausplatz 1', customer_address_extra: '', customer_zip: '12345', customer_city: 'Musterstadt', customer_country: 'DE',
  customer_electronic_address: '', customer_electronic_address_scheme: '', leitweg_id: '', customer_reference: '', purchase_order_number: '', payment_means_code: '58', tax_exemption_category: '', tax_exemption_reason: '', tax_note: '', ...values,
})

test.describe('Ausgehende E-Rechnung', () => {
  test('Fehlende Angaben stehen vor dem Abschluss in der Rechnung, danach gibt es die XML-Datei', async ({ page }) => {
    const missing = ['Leitweg-ID oder Kundenreferenz', 'Ansprechpartner der eigenen Firma (Einstellungen, Firma)']
    const { writes, state } = await finance(page, `/invoices/${ids.invoice}`, { invoices: [draft()], missing })
    const card = region(page, 'E-Rechnung')
    await expect(card).toContainText('XRechnung (XML-Datei)')
    for (const entry of missing) await expect(page.getByRole('note').filter({ hasText: 'Vor dem Abschließen fehlt noch' }).getByRole('listitem').filter({ hasText: entry })).toBeVisible()
    await expect(button(page, 'XML herunterladen')).toHaveCount(0)

    await button(page, 'Abschließen').click()
    await page.getByRole('dialog').getByRole('button', { name: 'Verbindlich abschließen' }).click()
    await expect(page.getByRole('dialog')).toContainText('Leitweg-ID oder Kundenreferenz')
    await expect(page.getByRole('heading', { name: 'Entwurf ohne Nummer' })).toBeVisible()
    await page.getByRole('dialog').getByRole('button', { name: 'Abbrechen' }).click()

    await button(page, 'Bearbeiten').click()
    await page.locator('#leitweg_id').fill('04011000-1234512345-06')
    state.missing = []
    await button(page, 'Entwurf speichern').click()
    await expect(card).toContainText('Alle Pflichtangaben sind vorhanden.')
    expect(writes.at(-1)?.body).toMatchObject({ e_invoice_format: 'xrechnung', leitweg_id: '04011000-1234512345-06', customer_street: 'Rathausplatz 1', customer_address: '' })

    await button(page, 'Abschließen').click()
    await page.getByRole('dialog').getByRole('button', { name: 'Verbindlich abschließen' }).click()
    const file = page.waitForEvent('download')
    await button(page, 'XML herunterladen').click()
    expect((await file).suggestedFilename()).toBe('RE-2026-00007.xml')
    await button(page, 'Per E-Mail senden').click()
    await expect(page.getByRole('dialog')).toContainText('als XRechnung (XML) mit einer PDF zum Lesen')
  })

  test('0 % verlangt einen Grund, Reverse Charge und normale Sätze nicht', async ({ page }) => {
    const { writes } = await finance(page, '/invoices/new')
    await page.locator('#customer_name').fill('Solar Muster')
    await page.locator('#customer_street').fill('Weg 1')
    await page.locator('#customer_country').selectOption('')
    await page.locator('#line-1-description').fill('Modul')
    await page.locator('#line-1-price').fill('100')
    await expect(page.locator('#tax_exemption_category')).toHaveCount(0)
    await page.locator('#line-1-vat').fill('0')
    await page.locator('#tax_exemption_category').selectOption('E')
    await page.locator('#tax_exemption_reason').fill('Steuerfrei nach § 4 Nr. 21 UStG.')
    await button(page, 'Entwurf speichern').click()
    await expect(page.getByRole('alert').first()).toContainText('Bitte das Land des Kunden wählen.')
    expect(writes).toHaveLength(0)
    await page.locator('#customer_country').selectOption({ label: 'Österreich' })
    await button(page, 'Entwurf speichern').click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].body).toMatchObject({ customer_country: 'AT', tax_exemption_category: 'E', tax_exemption_reason: 'Steuerfrei nach § 4 Nr. 21 UStG.' })
  })

  test('alte Entwürfe behalten ihren Anschriftstext, bis er aufgeteilt ist', async ({ page }) => {
    const old = { e_invoice_format: '', customer_street: '', customer_zip: '', customer_city: '', customer_country: '' }
    const { writes } = await finance(page, `/invoices/${ids.invoice}/edit`, { invoices: [draft({ ...old, customer_address: 'Postfach, irgendwo' })] })
    await expect(page.getByText(/Bisherige Anschrift: Postfach, irgendwo/)).toBeVisible()
    await button(page, 'Entwurf speichern').click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].body).toMatchObject({ customer_address: 'Postfach, irgendwo', customer_street: '', e_invoice_format: '' })

    const second = await page.context().newPage()
    await finance(second, `/invoices/${ids.invoice}/edit`, { invoices: [draft({ ...old, customer_address: 'Frau Muster\nWeg 2\n80331 München' })] })
    await expect(second.locator('#customer_street')).toHaveValue('Weg 2')
    await expect(second.locator('#customer_address_extra')).toHaveValue('Frau Muster')
    await expect(second.locator('#customer_city')).toHaveValue('München')
  })
})

test.describe('Empfangene E-Rechnung', () => {
  const xml = { name: 'rechnung.xml', mimeType: 'application/xml', buffer: Buffer.from('<rsm:CrossIndustryInvoice/>') }

  test('hochladen, prüfen und als Ausgaben übernehmen; fremde Texte bleiben Text', async ({ page }) => {
    const { writes } = await finance(page, '/expenses?view=incoming')
    await expect(page.getByText('Noch keine E-Rechnungen empfangen.')).toBeVisible()
    await page.locator('input[type=file]').last().setInputFiles({ name: 'normal.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4') })
    await expect(page.getByText(/enthält keine E-Rechnung/)).toBeVisible()
    await page.locator('input[type=file]').last().setInputFiles(xml)
    await expect(page.getByRole('heading', { name: 'Rechnung L-77' })).toBeVisible()
    await expect(page.getByText('Kabelhandel <b>Nord</b>').first()).toBeVisible()
    await expect(page.getByText(/javascript:alert\(1\)/)).toBeVisible()
    await expect(page.locator('a[href^="javascript"], img[src="x"]')).toHaveCount(0)
    expect(await page.evaluate(() => 'angriff' in window)).toBe(false)
    await expect(page.getByRole('row', { name: /Mikrofonkabel/ })).toContainText('2,5 m')
    await expect(page.getByRole('row', { name: /Fachbuch/ })).toContainText('11,069')
    await expect(page.getByLabel('Summen')).toContainText('130,84 €')

    await button(page, 'Als Ausgabe übernehmen').click()
    await expect(page.getByRole('dialog')).toContainText('Wegen 2 Steuersätzen entstehen 2 Ausgaben.')
    await page.locator('#adopt-category').selectOption({ label: 'Material' })
    await button(page, 'Übernehmen').click()
    await expect(page.getByText('2 Ausgaben angelegt')).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ path: `/expenses/e-invoices/${ids.incoming}/adopt`, body: { category_id: ids.category, project_id: '', booking_account: '' } })
    await expect(button(page, 'Als Ausgabe übernehmen')).toHaveCount(0)
    await expect(button(page, 'Löschen')).toHaveCount(0)
    await page.getByRole('link', { name: 'Ausgabe 1' }).click()
    await expect(page.getByRole('heading', { name: 'Mikrofonkabel' })).toBeVisible()
  })

  test('Gutschriften, Abweichungen und Doppelte werden benannt; Irrläufer lassen sich löschen', async ({ page }) => {
    const blocked = 'Gutschriften und Stornorechnungen können nicht als Ausgabe übernommen werden.'
    await finance(page, `/expenses?incoming=${ids.incoming}`, { incoming: [incoming({ type_code: '381', blocked, warnings: ['Die Summe der Positionen weicht ab.'], duplicates: 1 })] })
    await expect(page.getByRole('heading', { name: 'Gutschrift L-77' })).toBeVisible()
    for (const text of [blocked, 'Die Summe der Positionen weicht ab.', /liegt vom selben Rechnungssteller schon vor/]) await expect(page.getByText(text)).toBeVisible()
    await expect(button(page, 'Als Ausgabe übernehmen')).toHaveCount(0)
    const file = page.waitForEvent('download')
    await button(page, 'Original herunterladen').click()
    expect((await file).suggestedFilename()).toBe('rechnung.xml')
    await button(page, 'Löschen').click()
    await page.getByRole('dialog').getByRole('button', { name: 'E-Rechnung löschen' }).click()
    await expect(page.getByText('Noch keine E-Rechnungen empfangen.')).toBeVisible()
  })

  test('Mitarbeitende sehen keine E-Rechnungen, Verwaltung auch auf dem Handy', async ({ page, context }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await finance(page, '/expenses?view=incoming', { incoming: [incoming()], invoices: [draft()], items: [item()] }, 'manager')
    await expect(page.getByRole('link', { name: /Kabelhandel/ })).toBeVisible()
    for (const path of ['/expenses?view=incoming', `/expenses?incoming=${ids.incoming}`, `/invoices/${ids.invoice}`]) {
      await page.goto(path)
      await expect(page.getByText('Daten werden geladen…')).toHaveCount(0)
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), path).toBeLessThanOrEqual(1)
    }
    const reader = await context.newPage()
    await finance(reader, '/expenses?view=incoming', { incoming: [incoming()] }, 'viewer')
    await expect(reader.getByText('Kein Zugriff')).toBeVisible()
    await expect(reader.getByText(/Kabelhandel/)).toHaveCount(0)
  })
})
