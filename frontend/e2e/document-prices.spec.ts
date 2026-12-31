import { expect, test, type Page } from '@playwright/test'
import { finance, id, ids, invoice } from './finance.fixture'
import { pick } from './picker.fixture'
import { rentalIds } from './rental-prices.fixture'

const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const price = (page: Page) => page.getByRole('group', { name: 'Berechneter Mietpreis' })
const line = (page: Page, position: number, field: string) => page.locator(`#line-${position}-${field}`)

async function openPicker(page: Page, start = '2026-05-01', end = '2026-05-03') {
  await button(page, '+ Gerät oder Set hinzufügen').click()
  await page.getByLabel('Mietbeginn').fill(start)
  await page.getByLabel('Mietende').fill(end)
}

test('Gerät auswählen: Preis, Kundenrabatt und freie Menge werden vorgeschlagen und bleiben änderbar', async ({ page }) => {
  const { writes, prices } = await finance(page, '/invoices/new', { discount: 1_000 })
  await pick(page, 'Kunde aus Kontakten', 'Muster GmbH')
  await openPicker(page)
  await pick(page, 'Gerät', 'Lautsprecher')
  await expect(price(page)).toContainText('136,50 € je Stück für 3 Tage, zusammen 122,85 € netto (mit 10 % Kundenrabatt)')
  await expect(page.getByText('Im Zeitraum frei: 4 Stück')).toBeVisible()
  await page.getByLabel('Stückzahl').fill('5')
  await expect(page.getByRole('alert')).toContainText('Für 5 reicht der Bestand nicht')
  await page.getByLabel('Stückzahl').fill('2')
  await expect(price(page)).toContainText('zusammen 245,70 € netto')
  await button(page, 'Als Position hinzufügen').click()
  await expect(page.getByText('„Lautsprecher“ wurde als Position hinzugefügt.')).toBeVisible()
  await button(page, 'Fertig').click()

  // Die leere erste Zeile wird ersetzt, nicht als Lücke stehen gelassen.
  await expect(page.locator('.finance-line')).toHaveCount(1)
  await expect(line(page, 1, 'description')).toHaveValue('Lautsprecher, Miete 01.05.2026 bis 03.05.2026')
  await expect(line(page, 1, 'quantity')).toHaveValue('2')
  await expect(line(page, 1, 'section')).toHaveValue('rental')
  await expect(line(page, 1, 'category')).toHaveValue('Tontechnik')
  await expect(line(page, 1, 'duration')).toHaveValue('3')
  await expect(line(page, 1, 'price')).toHaveValue('45,50')
  await expect(line(page, 1, 'discount')).toHaveValue('10')
  await expect(page.getByText('3 Tage × 45,50 € = 136,50 € · Netto 245,70 €')).toBeVisible()
  expect(prices.at(-1)).toEqual({ customer_id: ids.customer, lines: [{ equipment_id: rentalIds.device, quantity: 2, start_date: '2026-05-01', end_date: '2026-05-03' }] })

  // Ab 10 Stück gilt ein Mengenrabatt; neu gerechnet wird nur auf Wunsch.
  await line(page, 1, 'quantity').fill('10')
  await expect(line(page, 1, 'price')).toHaveValue('45,50')
  await button(page, 'Preis für Position 1 neu berechnen').click()
  await expect(line(page, 1, 'price')).toHaveValue('122,85')
  // Mit Mengenrabatt geht kein Tagespreis mehr auf, der Preis gilt dann für die ganze Dauer.
  await expect(line(page, 1, 'price-for')).toHaveValue('total')
  await expect(page.locator('.finance-line')).toContainText('Mengenrabatt ab 10 Stück')

  await line(page, 1, 'description').fill('Beschallung pauschal')
  await line(page, 1, 'price').fill('99')
  await line(page, 1, 'price-for').selectOption('je Tag')
  await expect(page.getByText('3 Tage × 99,00 € = 297,00 €')).toBeVisible()
  await line(page, 1, 'price-for').selectOption('für die ganze Dauer')
  await line(page, 1, 'discount').fill('')
  await button(page, 'Entwurf speichern').click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].body.items).toEqual([{ description: 'Beschallung pauschal', quantity: 10, unit: 'Stück', unit_price: 9_900, vat_rate: 1900, discount_pct: 0, position: 1, equipment_id: rentalIds.device, section: 'rental', category: 'Tontechnik', contents: '', duration: 3, duration_unit: 'Tage', duration_rate: 0 }])
})

test('Set, freie Zeile mit 2,5 Stunden und Umsortieren im Angebot', async ({ page }) => {
  const { writes } = await finance(page, '/quotes/new')
  await page.locator('#customer_name').fill('Kunde')
  await line(page, 1, 'description').fill('Techniker')
  await line(page, 1, 'quantity').fill('2,5')
  await line(page, 1, 'unit').fill('Stunden')
  await line(page, 1, 'price').fill('33,33')
  // 2,5 × 33,33 = 83,325, kaufmännisch 83,33
  await expect(page.getByText('Netto 83,33 €')).toBeVisible()
  await openPicker(page)
  await page.locator('#rental-kind').selectOption('bundle')
  await pick(page, 'Set', 'Tonset')
  await expect(price(page)).toContainText('270,00 € je Set')
  // Vier Lautsprecher, zwei je Set
  await expect(page.getByText('Im Zeitraum frei: 2 Sets')).toBeVisible()
  await button(page, 'Als Position hinzufügen').click()
  await expect(line(page, 2, 'unit')).toHaveValue('Set')

  await expect(button(page, 'Position 1 nach oben')).toBeDisabled()
  await expect(button(page, 'Position 2 nach unten')).toBeDisabled()
  await button(page, 'Position 2 nach oben').click()
  await expect(line(page, 1, 'description')).toHaveValue('Tonset, Miete 01.05.2026 bis 03.05.2026')
  await expect(line(page, 2, 'description')).toHaveValue('Techniker')
  await button(page, 'Angebot speichern').click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].body.items).toEqual([
    { description: 'Tonset, Miete 01.05.2026 bis 03.05.2026', quantity: 1, unit: 'Set', unit_price: 27_000, vat_rate: 1900, discount_pct: 0, position: 1, equipment_id: null, section: 'rental', category: 'Tontechnik', contents: '2 × Lautsprecher', duration: 3, duration_unit: 'Tage', duration_rate: 9_000 },
    { description: 'Techniker', quantity: 2.5, unit: 'Stunden', unit_price: 3_333, vat_rate: 1900, discount_pct: 0, position: 2, equipment_id: null, section: 'other', category: '', contents: '', duration: 0, duration_unit: '', duration_rate: 0 },
  ])
})

test('Personal je Stunde, Verbrauchsmaterial je Rolle und ein Rabatt nur auf Mietgeräte', async ({ page }) => {
  const { writes } = await finance(page, '/quotes/new')
  await page.locator('#customer_name').fill('Kundin')
  await openPicker(page)
  await pick(page, 'Gerät', 'Lautsprecher')
  await button(page, 'Als Position hinzufügen').click()
  await pick(page, 'Gerät', 'Lautsprecher')
  await button(page, 'Als Position hinzufügen').click()
  await pick(page, 'Gerät', 'Gewebeband')
  await expect(price(page)).toContainText('9,90 €')
  await button(page, 'Als Position hinzufügen').click()
  await button(page, 'Fertig').click()
  // Verbraucht wird das Band einmal, deshalb ohne Mietzeitraum und ohne Dauer.
  await expect(line(page, 3, 'description')).toHaveValue('Gewebeband')
  await expect(line(page, 3, 'unit')).toHaveValue('Rolle')
  await expect(line(page, 3, 'duration')).toHaveCount(0)

  await button(page, '+ Personal hinzufügen').click()
  await expect(line(page, 4, 'unit')).toHaveValue('Personen')
  await line(page, 4, 'description').fill('Tontechnik')
  await line(page, 4, 'quantity').fill('2')
  await line(page, 4, 'duration').fill('7,5')
  await line(page, 4, 'price').fill('45')
  await expect(page.getByText('7,5 Stunden × 45,00 € = 337,50 € · Netto 675,00 €')).toBeVisible()

  await page.getByLabel('Rabatt auf alle Mietgeräte (%)').fill('20')
  await button(page, 'Übernehmen').click()
  for (const [index, value] of ['20', '20', '', ''].entries()) await expect(line(page, index + 1, 'discount')).toHaveValue(value)

  await line(page, 4, 'duration').fill('0')
  await button(page, 'Angebot speichern').click()
  await expect(page.getByText(/Position 4: Bitte eine Dauer größer als 0 eingeben/)).toBeVisible()
  expect(writes).toHaveLength(0)
  await line(page, 4, 'duration').fill('7,5')
  await button(page, 'Angebot speichern').click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].body.items).toMatchObject([
    { section: 'rental', duration: 3, duration_unit: 'Tage', duration_rate: 4_550, unit_price: 13_650, discount_pct: 2_000 },
    { section: 'rental', duration: 3, discount_pct: 2_000 },
    { section: 'consumable', unit: 'Rolle', duration: 0, duration_rate: 0, unit_price: 990, discount_pct: 0 },
    { section: 'staff', quantity: 2, unit: 'Personen', duration: 7.5, duration_unit: 'Stunden', duration_rate: 4_500, unit_price: 33_750 },
  ])
})

test('ein anderer Kunde ändert nur vorgeschlagene Rabatte', async ({ page }) => {
  await finance(page, '/invoices/new', { discount: 750 })
  await openPicker(page)
  for (const position of [1, 2]) {
    await pick(page, 'Gerät', 'Lautsprecher')
    await expect(price(page)).toBeVisible()
    await button(page, 'Als Position hinzufügen').click()
    await expect(line(page, position, 'discount')).toHaveValue('')
  }
  await line(page, 2, 'discount').fill('3')
  await pick(page, 'Kunde aus Kontakten', 'Muster GmbH')
  await expect(line(page, 1, 'discount')).toHaveValue('7,5')
  await expect(line(page, 2, 'discount')).toHaveValue('3')
})

test('ohne hinterlegten Preis bleibt das Preisfeld leer und wird von Hand gefüllt', async ({ page }) => {
  await finance(page, '/invoices/new')
  await openPicker(page)
  await pick(page, 'Gerät', 'Altgerät')
  await expect(page.getByText('Es ist kein Mietpreis hinterlegt. Bitte den Preis von Hand eintragen.')).toBeVisible()
  await page.getByLabel('Mietende').fill('2026-04-30')
  await expect(page.getByText('Das Mietende darf nicht vor dem Mietbeginn liegen.')).toBeVisible()
  await expect(button(page, 'Als Position hinzufügen')).toBeDisabled()
  await page.getByLabel('Mietende').fill('2026-05-01')
  await button(page, 'Als Position hinzufügen').click()
  await expect(line(page, 1, 'description')).toHaveValue('Altgerät, Miete 01.05.2026 bis 01.05.2026')
  await expect(line(page, 1, 'price')).toHaveValue('')
})

test('ein Fehler des Preisdienstes verhindert die Position nicht', async ({ page }) => {
  await finance(page, '/invoices/new', {}, 'manager', (_method, path) => path === '/price-rules/calculate' ? { status: 503, error: { code: 'UNAVAILABLE', message: 'Der Kundenrabatt ist gerade nicht abrufbar.' } } : undefined)
  await openPicker(page)
  await pick(page, 'Gerät', 'Lautsprecher')
  await expect(page.getByText(/Der Preis konnte nicht berechnet werden\. Der Kundenrabatt ist gerade nicht abrufbar/)).toBeVisible()
  await button(page, 'Als Position hinzufügen').click()
  await expect(line(page, 1, 'description')).toHaveValue(/^Lautsprecher, Miete/)
  await expect(line(page, 1, 'price')).toHaveValue('')
})

test('Projekt mit Kundenrabatt: Rabatt steht in der Zeile und in der Projektübersicht', async ({ page }) => {
  await finance(page, `/projects/${ids.project}?tab=finance`, { discount: 1_000 })
  await expect(page.getByText('Summe netto: 245,70 €')).toBeVisible()
  await expect(page.getByText('(mit 10 % Kundenrabatt)')).toBeVisible()
  await button(page, 'Rechnung erstellen').click()
  await expect(line(page, 1, 'price')).toHaveValue('45,50')
  await expect(line(page, 1, 'discount')).toHaveValue('10')
})

test('gespeicherte Dezimalmenge erscheint im Entwurf mit Komma', async ({ page }) => {
  const row = { id: id('7'), invoice_id: ids.invoice, description: 'Techniker', quantity: 2.125, unit: 'Stunden', unit_price: 4_000, vat_rate: 1900, discount_pct: 0, position: 1 }
  await finance(page, `/invoices/${ids.invoice}`, { items: [row], invoices: [invoice({ status: 'draft', invoice_number: '', finalized_at: undefined })] })
  await expect(page.getByRole('cell', { name: /2,125/ })).toBeVisible()
  await page.goto(`/invoices/${ids.invoice}/edit`)
  await expect(line(page, 1, 'quantity')).toHaveValue('2,125')
})

for (const scheme of ['light', 'dark'] as const) {
  test(`Auswahl und Positionen passen auf ein Handy (${scheme})`, async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await page.addInitScript(dark => localStorage.setItem('theme-storage', JSON.stringify({ version: 0, state: { isDarkMode: dark, hasExplicitChoice: true } })), scheme === 'dark')
    await finance(page, '/invoices/new', { discount: 1_000 })
    await openPicker(page)
    await pick(page, 'Gerät', 'Lautsprecher')
    await expect(price(page)).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(1)
    if (process.env.PRICE_SHOT) await page.locator('section[aria-label="Positionen"]').screenshot({ path: `${process.env.PRICE_SHOT}-picker-${scheme}.png` })
    await button(page, 'Als Position hinzufügen').click()
    const overflow = await page.locator('.finance-line').first().evaluate(row => row.scrollWidth - row.clientWidth)
    expect(overflow).toBeLessThanOrEqual(1)
    if (process.env.PRICE_SHOT) await page.locator('section[aria-label="Positionen"]').screenshot({ path: `${process.env.PRICE_SHOT}-line-${scheme}.png` })
  })
}
