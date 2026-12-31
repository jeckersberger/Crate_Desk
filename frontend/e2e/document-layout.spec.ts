import { expect, test, type Page } from '@playwright/test'
import { layoutPage, pixel, samplePdf } from './document-layout.fixture'

const preview = (page: Page) => page.getByRole('region', { name: 'Vorschau' })
const open = (page: Page, title: string) => page.locator('summary', { hasText: title }).click()
const save = (page: Page) => page.getByRole('button', { name: 'Speichern', exact: true })

test('shows the real PDF, follows changes after a short pause and saves them with the revision', async ({ page }) => {
  const server = await layoutPage(page, undefined, 'manager', { pdf: samplePdf('Rechnung', 2) })
  // Der erste Aufruf lädt auch den PDF-Leser nach.
  await expect(preview(page).getByRole('img', { name: 'Vorschau, Seite 2 von 2' })).toBeVisible({ timeout: 15_000 })
  await expect(save(page)).toBeDisabled()
  const before = server.previews.length

  await page.getByLabel('Position des Logos').selectOption('left')
  await page.getByLabel('Schrift', { exact: true }).selectOption({ index: 1 })
  await page.getByLabel('Firmenfarbe').fill('#aa3300')
  await expect.poll(() => server.previews.length).toBeGreaterThan(before)
  await expect(preview(page).getByText('Aktuell')).toBeVisible()
  expect(server.previews.at(-1)).toMatchObject({ document: 'invoice', settings: { style: { logo_position: 'left', accent_color: '#AA3300' } } })
  expect(server.previews.length).toBeLessThan(before + 3)
  expect(server.saves).toHaveLength(0)

  await save(page).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(server.saves).toMatchObject([{ revision: 3, settings: { style: { logo_position: 'left' } } }])
  await page.reload()
  await expect(page.getByLabel('Position des Logos')).toHaveValue('left')
})

test('mandatory details can be moved to safe places only and the editor says why', async ({ page }) => {
  const server = await layoutPage(page)
  await open(page, 'Platz der Pflichtangaben')
  const tax = page.getByLabel('Steuernummer und USt-IdNr.')
  await expect(tax.locator('option')).toHaveCount(9)
  await expect(page.getByText('§ 14 Umsatzsteuergesetz').first()).toBeVisible()
  await tax.selectOption('header_left')
  await page.getByLabel('Bankverbindung').selectOption('below_totals')

  await open(page, 'Angaben ein- und ausschalten')
  await expect(page.getByText('Rechnungsnummer und Rechnungsdatum')).toBeVisible()
  await page.getByLabel('GiroCode zum Bezahlen').check()
  await page.getByLabel('Faltmarken am linken Rand').uncheck()
  await page.getByLabel('Wer steht als Ansprechpartner auf dem Beleg?').selectOption('fixed')
  await page.getByLabel('Name des Ansprechpartners').fill('Alex Beispiel')

  await open(page, 'Spalten der Tabelle')
  const total = page.getByRole('listitem', { name: 'Spalte Gesamt' })
  await expect(total.getByRole('checkbox', { name: 'Gesamt' })).toBeDisabled()
  await expect(total.getByText('Bleibt immer an')).toBeVisible()
  await page.getByRole('checkbox', { name: 'Rabatt', exact: true }).check()
  await page.getByLabel('Überschrift für „Artikel“').fill('Leistung')
  await page.getByLabel('Breite von „Artikel“').fill('50')
  await page.getByRole('button', { name: 'Spalte Artikel nach oben' }).click()

  await save(page).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  const { style, documents } = server.saves[0].settings
  expect(style.blocks).toMatchObject({ tax: 'header_left', bank: 'below_totals', company: 'footer_1' })
  expect(documents.invoice.content).toMatchObject({ options: { giro_code: true, folding_marks: false }, contact: { mode: 'fixed', name: 'Alex Beispiel' } })
  expect(documents.invoice.content.columns.map(column => column.key).slice(0, 3)).toEqual(['position', 'quantity', 'description'])
  expect(documents.invoice.content.columns[2]).toMatchObject({ label: 'Leistung', width: 50 })
  expect(documents.quote.content.contact.mode).toBe('author')
})

test('own text blocks can be added, filled with details, sorted, switched off and deleted', async ({ page }) => {
  const server = await layoutPage(page)
  await page.getByLabel('Welchen Beleg möchten Sie gestalten?').selectOption('delivery_note')
  await open(page, 'Texte')
  const add = page.getByRole('button', { name: 'Textblock hinzufügen' })
  const block = (number: number) => page.getByRole('listitem', { name: `Textblock ${number}` })
  await add.click()
  await expect.poll(() => server.previews.at(-1)?.document).toBe('delivery_note')
  await block(1).getByLabel('Überschrift (freiwillig)').fill('Kaution')
  await block(1).getByRole('textbox', { name: 'Inhalt von Textblock 1' }).fill('Zahlbar auf ')
  await block(1).getByLabel('Angabe einfügen in „Inhalt von Textblock 1“').selectOption({ label: 'IBAN' })
  await expect(block(1).getByRole('textbox', { name: 'Inhalt von Textblock 1' })).toHaveValue('Zahlbar auf {{iban}}')
  await add.click()
  await block(2).getByRole('textbox', { name: 'Inhalt von Textblock 2' }).fill('Bitte trocken lagern.')
  await block(2).getByLabel('Platz auf dem Beleg').selectOption('last_page')
  await add.click()
  await block(3).getByRole('textbox', { name: 'Inhalt von Textblock 3' }).fill('Weg damit')
  await page.getByRole('button', { name: 'Textblock 2 nach oben' }).click()
  await page.getByLabel('Textblock 2 drucken').uncheck()
  await page.getByRole('button', { name: 'Textblock 3 löschen' }).click()
  await save(page).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(server.saves[0].settings.documents.delivery_note.content.texts).toEqual([
    { enabled: true, title: '', text: 'Bitte trocken lagern.', position: 'last_page' },
    { enabled: false, title: 'Kaution', text: 'Zahlbar auf {{iban}}', position: 'after_totals' },
  ])
  expect(server.saves[0].settings.documents.invoice.content.texts).toEqual([])
})

test('a document can have its own look and be reset to the standard', async ({ page }) => {
  const server = await layoutPage(page)
  await page.getByLabel('nur für „Rechnung“').check()
  await page.getByLabel('Breite des Logos in mm').fill('70')
  await page.getByLabel('Breite des Logos in mm').blur()
  await save(page).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(server.saves[0].settings.style.logo_width).toBe(50)
  expect(server.saves[0].settings.documents.invoice.style?.logo_width).toBe(70)

  await page.getByRole('button', { name: '„Rechnung“ zurücksetzen' }).click()
  await page.getByRole('button', { name: 'Zurücksetzen', exact: true }).click()
  await expect(page.getByLabel('Breite des Logos in mm')).toHaveValue('50')
  await expect(page.getByText('Es gibt ungespeicherte Änderungen.')).toBeVisible()
  expect(server.saves).toHaveLength(1)
})

test('an outdated editor does not overwrite the changes of someone else', async ({ page }) => {
  const server = await layoutPage(page)
  await page.getByLabel('Position des Logos').selectOption('left')
  server.revision = 9
  server.settings = { ...server.settings, style: { ...server.settings.style, logo_position: 'center' } }
  await save(page).click()
  await expect(page.getByText('Jemand anderes hat die Vorlagen inzwischen geändert.')).toBeVisible()
  await expect(save(page)).toBeDisabled()
  await page.getByRole('button', { name: 'Neuen Stand laden und meine Änderungen verwerfen' }).click()
  await expect(page.getByLabel('Position des Logos')).toHaveValue('center')
  await expect(page.getByText('Alles gespeichert.')).toBeVisible()
  await expect(page.getByText('von vorhin')).toHaveCount(0)
})

test('leaving with unsaved changes asks first and browser back keeps the draft', async ({ page }) => {
  await layoutPage(page, '/settings/roles')
  await page.getByRole('link', { name: 'Belege gestalten' }).click()
  await page.getByLabel('Position des Logos').selectOption('left')
  await page.getByRole('link', { name: 'Bankdaten' }).click()
  await expect(page.getByRole('dialog', { name: 'Ungespeicherte Änderungen' })).toBeVisible()
  await page.getByRole('button', { name: 'Abbrechen' }).click()
  await expect(page).toHaveURL(/document-layouts/)
  await expect(page.getByLabel('Position des Logos')).toHaveValue('left')

  await page.goBack()
  await expect(page).toHaveURL(/roles/)
  await page.getByRole('link', { name: 'Belege gestalten' }).click()
  await expect(page.getByText('Ihre ungespeicherten Änderungen von vorhin sind noch da.')).toBeVisible()
  await expect(page.getByLabel('Position des Logos')).toHaveValue('left')

  await page.getByRole('link', { name: 'Bankdaten' }).click()
  await page.getByRole('button', { name: 'Ohne Speichern verlassen' }).click()
  await expect(page).toHaveURL(/bank-details/)
  await page.getByRole('link', { name: 'Belege gestalten' }).click()
  await expect(page.getByLabel('Position des Logos')).toHaveValue('right')
})

test('a refused preview names the reason and keeps the input', async ({ page }) => {
  const server = await layoutPage(page)
  await expect(preview(page).getByRole('img')).toBeVisible()
  server.refuse = 'Rechnung: Der Platzhalter „{{konto}}“ ist unbekannt.'
  await open(page, 'Texte')
  await page.getByLabel('Einleitung', { exact: true }).fill('{{konto}}')
  await expect(preview(page).getByRole('alert')).toHaveText(server.refuse)
  await expect(page.getByLabel('Einleitung', { exact: true })).toHaveValue('{{konto}}')
  await expect(preview(page).getByRole('img')).toBeVisible()
})

test('the company logo is uploaded, shown in the navigation and removed again', async ({ page }) => {
  const server = await layoutPage(page)
  const input = page.getByLabel('Logo auswählen')
  await input.setInputFiles({ name: 'logo.svg', mimeType: 'image/svg+xml', buffer: Buffer.from('<svg/>') })
  await expect(page.getByRole('alert')).toHaveText('Bitte ein Bild im Format PNG oder JPG auswählen.')
  await input.setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: Buffer.alloc(2 * 1024 * 1024 + 1) })
  await expect(page.getByRole('alert')).toContainText('höchstens 2 MB')
  expect(server.uploads).toEqual([])
  const previews = server.previews.length
  await input.setInputFiles({ name: 'logo.png', mimeType: 'image/png', buffer: pixel })
  await expect(page.getByRole('img', { name: 'Ihr Firmenlogo' })).toBeVisible()
  await expect(page.getByRole('complementary').getByRole('img', { name: 'Firmenlogo' })).toBeVisible()
  expect(server.uploads).toEqual(['image/png'])
  await expect.poll(() => server.previews.length).toBeGreaterThan(previews)
  await page.getByRole('button', { name: 'Logo entfernen' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Logo entfernen' }).click()
  await expect(page.getByText('Noch kein Logo hinterlegt.')).toBeVisible()
  await expect(page.getByRole('complementary').getByText('CrateDesk')).toBeVisible()
})

test('employees without management rights cannot open the editor', async ({ page }) => {
  const server = await layoutPage(page, undefined, 'user')
  await expect(page.getByRole('heading', { name: 'Kein Zugriff' })).toBeVisible()
  expect(server.previews).toHaveLength(0)
})

for (const theme of ['dark', 'light'] as const) {
  test(`fits a phone in the ${theme} design with the preview below the settings`, async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await page.addInitScript(theme => localStorage.setItem('theme-storage', JSON.stringify({ state: { isDarkMode: theme === 'dark', hasExplicitChoice: true }, version: 0 })), theme)
    await layoutPage(page)
    await expect(page.locator('html')).toHaveAttribute('data-theme', theme)
    for (const title of ['Platz der Pflichtangaben', 'Fußzeile', 'Angaben ein- und ausschalten', 'Spalten der Tabelle', 'Texte']) await open(page, title)
    await page.getByRole('button', { name: 'Textblock hinzufügen' }).click()
    await expect(preview(page).getByRole('img')).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
    const settings = await page.getByLabel('Position des Logos').boundingBox(), pdf = await preview(page).boundingBox()
    expect(pdf!.y).toBeGreaterThan(settings!.y)
  })
}

test('the login page shows the logo only when the server provides one', async ({ page }) => {
  let logo = false
  await page.route('**/api/v1/**', route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/v1/auth/branding/logo') return logo ? route.fulfill({ body: pixel, headers: { 'content-type': 'image/png' } }) : route.fulfill({ status: 204 })
    return route.fulfill({ json: { data: path.endsWith('setup/status') ? { is_completed: true, has_setup_token: false } : [], error: null } })
  })
  await page.goto('/login')
  await expect(page.getByText('CD', { exact: true })).toBeVisible()
  logo = true
  await page.reload()
  await expect(page.getByRole('img', { name: 'Firmenlogo' })).toBeVisible()
  await expect(page.getByText('CD', { exact: true })).toHaveCount(0)
})
