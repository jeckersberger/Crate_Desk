import { pick } from './picker.fixture'
import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '@playwright/test'
import { mockApi, type Reply } from './platform.fixture'
import { datevSettings, day, expense, finance, id, ids, invoice, item, quote, token } from './finance.fixture'

const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name, exact: typeof name === 'string' })
const dialog = (page: Page) => page.getByRole('dialog')
const confirm = (page: Page, name: string) => dialog(page).getByRole('button', { name, exact: true }).click()
const pdf = { name: 'beleg.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4 Test') }

test.describe('Rechnungen', () => {
  test('Entwurf schreiben, abschließen, bezahlen: Cent, Steuer je Satz und Neuladen stimmen', async ({ page }) => {
    const { writes } = await finance(page, '/invoices/new')
    await pick(page, 'Kunde aus Kontakten', 'Muster GmbH')
    await expect(page.locator('#customer_name')).toHaveValue('Muster GmbH')
    await expect(page.locator('#customer_vat_id')).toHaveValue('DE123456789')
    await page.locator('#line-1-description').fill('Tonanlage')
    await page.locator('#line-1-quantity').fill('3')
    await page.locator('#line-1-price').fill('1.234,56')
    await page.locator('#line-1-discount').fill('12,5')
    await button(page, '+ Position hinzufügen').click()
    await page.locator('#line-2-description').fill('Buch')
    await page.locator('#line-2-price').fill('10,99')
    await page.locator('#line-2-vat').fill('7')
    // 3 × 1.234,56 − 12,5 % = 3.240,72; 19 % = 615,74; 7 % auf 10,99 = 0,77
    await expect(page.getByText('3.868,22 €').first()).toBeVisible()
    await button(page, 'Entwurf speichern').click()
    await expect(page.getByRole('heading', { name: 'Entwurf ohne Nummer' })).toBeVisible()
    expect(writes).toHaveLength(1)
    expect(writes[0]).toMatchObject({ method: 'POST', path: '/invoices' })
    const plain = { section: 'other', category: '', contents: '', duration: 0, duration_unit: '', duration_rate: 0 }
    expect(writes[0].body).toEqual({
      customer_id: ids.customer, customer_name: 'Muster GmbH', customer_email: 'kunde@example.invalid', customer_address: '', customer_vat_id: 'DE123456789',
      cash_discount_pct: 0, cash_discount_days: 0, language: 'de', customer_street: 'Beispielweg 1', customer_address_extra: '', customer_zip: '12345', customer_city: 'Musterstadt', customer_country: 'DE', e_invoice_format: 'zugferd', leitweg_id: '', customer_reference: '',
      purchase_order_number: '', payment_means_code: '58', customer_electronic_address: '', customer_electronic_address_scheme: '', tax_exemption_category: '', tax_exemption_reason: '',
      project_id: null, vat_rate: 1900, kleinunternehmer: false, discount_pct: 0, notes: '', invoice_type: 'invoice', invoice_date: day(), due_date: day(21), performance_date: '', is_reverse_charge: false,
      items: [
        { description: 'Tonanlage', quantity: 3, unit: 'Stück', unit_price: 123_456, vat_rate: 1900, discount_pct: 1250, position: 1, equipment_id: null, ...plain },
        { description: 'Buch', quantity: 1, unit: 'Stück', unit_price: 1_099, vat_rate: 700, discount_pct: 0, position: 2, equipment_id: null, ...plain },
      ],
    })

    await button(page, 'Abschließen').click()
    await confirm(page, 'Verbindlich abschließen')
    await expect(page.getByRole('heading', { name: 'RE-2026-00007' })).toBeVisible()
    await expect(button(page, 'Bearbeiten')).toHaveCount(0)
    await expect(button(page, 'Löschen')).toHaveCount(0)

    await button(page, 'Zahlung erfassen').click()
    await expect(page.locator('#payment-amount')).toHaveValue('119,00')
    await page.locator('#payment-amount').fill('19,01')
    await page.locator('#payment-reference').fill('Anzahlung')
    await confirm(page, 'Zahlung speichern')
    await expect(page.getByText('Zahlung über 19,01 € erfasst')).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ path: `/invoices/${ids.created}/payments`, body: { amount: 1_901, payment_date: day(), payment_method: 'bank_transfer', reference: 'Anzahlung' } })
    await page.reload()
    await expect(page.getByRole('region', { name: 'Zahlungen' }).getByText('19,01 €').first()).toBeVisible()
    await expect(page.getByText('99,99 €').first()).toBeVisible()

    await button(page, 'Zahlung stornieren').click()
    // Das Fenster liegt über der ganzen Seite und wird nicht von der Karte beschnitten.
    expect((await page.locator('.modal-backdrop').boundingBox())?.width).toBe(page.viewportSize()!.width)
    await page.locator('#payment-reversal-reason').fill('Falsche Rechnung')
    await confirm(page, 'Zahlung endgültig stornieren')
    await expect(page.getByText('Zahlung storniert', { exact: true })).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ method: 'POST', body: { reason: 'Falsche Rechnung' } })
    await expect(page.getByRole('region', { name: 'Zahlungen' }).getByText('-19,01 €')).toBeVisible()
    await expect(button(page, 'Zahlung stornieren')).toHaveCount(0)
    await expect(button(page, 'Zahlung erfassen')).toBeVisible()
  })

  test('ungültige Eingaben werden vor dem Senden erklärt', async ({ page }) => {
    const { writes } = await finance(page, '/invoices/new')
    await page.locator('#customer_name').fill('Kunde')
    await page.locator('#line-1-description').fill('Licht')
    await page.locator('#line-1-price').fill('-5')
    await button(page, 'Entwurf speichern').click()
    await expect(page.getByText(/gültigen Einzelpreis/)).toBeVisible()
    await page.locator('#line-1-price').fill('5')
    for (const wrong of ['0', '1,2345', 'zwei']) {
      await page.locator('#line-1-quantity').fill(wrong)
      await button(page, 'Entwurf speichern').click()
      await expect(page.getByText(/Menge größer als 0/)).toBeVisible()
      await expect(page.getByText('Netto —')).toBeVisible()
    }
    expect(writes).toHaveLength(0)
  })

  test('Entwurf ändern behält Positionen; nur Administratoren löschen', async ({ page }) => {
    const { writes } = await finance(page, `/invoices/${ids.invoice}`, { invoices: [invoice({ status: 'draft', invoice_number: '', finalized_at: undefined })] })
    await button(page, 'Bearbeiten').click()
    await expect(page.locator('#line-1-price')).toHaveValue('50,00')
    await page.locator('#customer_name').fill('Neuer Name')
    await button(page, 'Entwurf speichern').click()
    await expect(page.getByText('Rechnungsentwurf gespeichert')).toBeVisible()
    expect(writes[0]).toMatchObject({ method: 'PUT', path: `/invoices/${ids.invoice}`, body: { customer_name: 'Neuer Name', customer_id: '00000000-0000-0000-0000-000000000000', items: [{ description: 'Tonanlage', quantity: 2, unit_price: 5_000 }] } })
    await button(page, 'Löschen').click()
    await confirm(page, 'Entwurf löschen')
    await expect(page.getByText('Noch keine Rechnungen')).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ method: 'DELETE', path: `/invoices/${ids.invoice}` })
  })

  test('Verwaltung darf Entwürfe nicht löschen, Lesende sehen keine Finanzdaten', async ({ page, context }) => {
    const drafts = { invoices: [invoice({ status: 'draft', invoice_number: '', finalized_at: undefined })] }
    await finance(page, `/invoices/${ids.invoice}`, drafts, 'manager')
    await expect(button(page, 'Bearbeiten')).toBeVisible()
    await expect(button(page, 'Löschen')).toHaveCount(0)
    const reader = await context.newPage()
    await finance(reader, `/invoices/${ids.invoice}`, { invoices: [invoice()] }, 'viewer')
    await expect(reader.getByText('Kein Zugriff')).toBeVisible()
    await expect(reader.getByText('RE-2026-00001')).toHaveCount(0)
    await expect(reader.getByRole('link', { name: 'Rechnungen' })).toHaveCount(0)
  })

  test('Storno verlangt einen Grund und öffnet die Stornorechnung', async ({ page }) => {
    const { writes } = await finance(page, `/invoices/${ids.invoice}`, { invoices: [invoice()] })
    await button(page, 'Stornieren').click()
    await expect(dialog(page).getByRole('button', { name: 'Endgültig stornieren' })).toBeVisible()
    await confirm(page, 'Endgültig stornieren')
    await expect(dialog(page).getByText('Bitte den Grund angeben.')).toBeVisible()
    expect(writes).toHaveLength(0)
    await page.locator('#reversal-reason').fill('Falscher Empfänger')
    await confirm(page, 'Endgültig stornieren')
    await expect(page.getByText('Stornorechnung ST-2026-00001 erstellt')).toBeVisible()
    expect(writes[0]).toMatchObject({ method: 'POST', path: `/invoices/${ids.invoice}/reversal`, body: { reason: 'Falscher Empfänger' } })
  })

  test('Rechnung aus einem Projekt übernimmt Kunde, Mietdauer und berechneten Preis', async ({ page }) => {
    const { writes } = await finance(page, `/invoices/new?project=${ids.project}`)
    await expect(page.locator('#customer_name')).toHaveValue('Muster GmbH')
    await expect(page.locator('#line-1-description')).toHaveValue('Lautsprecher, Miete 01.05.2026 bis 03.05.2026')
    await expect(page.locator('#line-1-quantity')).toHaveValue('2')
    await expect(page.locator('#line-1-price')).toHaveValue('45,50')
    await expect(page.locator('#line-1-duration')).toHaveValue('3')
    const overflow = await page.locator('.finance-line').first().evaluate(line => line.scrollWidth - line.clientWidth)
    expect(overflow, 'Positionszeile wird nicht abgeschnitten').toBeLessThanOrEqual(1)
    await button(page, 'Entwurf speichern').click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].body).toMatchObject({ project_id: ids.project, items: [{ quantity: 2, unit: 'Stück', unit_price: 13_650, duration: 3, duration_rate: 4_550, discount_pct: 0 }] })
  })

  test('Liste zeigt überfällig, filtert beim Dienst', async ({ page }) => {
    const { reads } = await finance(page, '/invoices', { invoices: [invoice()] })
    await expect(page.getByRole('row', { name: /RE-2026-00001/ })).toContainText('Überfällig')
    await expect(page.getByRole('row', { name: /RE-2026-00001/ })).toContainText('Muster GmbH')
    await page.locator('#invoice-status').selectOption('overdue')
    await expect.poll(() => reads.some(read => read.startsWith('/invoices?') && read.includes('status=overdue'))).toBe(true)
  })

  test('DATEV verlangt zuerst die Angaben der Steuerberatung und exportiert dann', async ({ page }) => {
    const { reads, writes } = await finance(page, '/invoices', { datev: datevSettings({ configured: false, consultant_number: 0, client_number: 0, next_account: 10_001 }) })
    await button(page, 'DATEV-Export').click()
    await expect(dialog(page)).toContainText('Berater- und Mandantennummer benötigt')
    await expect(button(page, 'Datei herunterladen')).toHaveCount(0)
    await page.locator('#datev-consultant').fill('29098')
    await button(page, 'Einstellungen speichern').click()
    await expect(dialog(page).getByRole('alert')).toContainText('Mandantennummer')
    expect(writes).toHaveLength(0)
    await page.locator('#datev-client').fill('55003')
    await page.locator('#datev-chart').selectOption('skr04')
    await page.locator('#datev-length').selectOption('6')
    await expect(page.locator('#datev-collective')).toHaveValue('1000000')
    await button(page, 'Einstellungen speichern').click()
    await expect(page.getByText('DATEV-Einstellungen gespeichert')).toBeVisible()
    expect(writes).toHaveLength(1)
    expect(writes[0].body).toEqual({ consultant_number: 29098, client_number: 55003, fiscal_year_start_month: 1, account_length: 6, chart_of_accounts: 'skr04', collective_account: 1_000_000 })

    await expect(dialog(page)).toContainText('Berater 29098, Mandant 55003, SKR04')
    await page.locator('#datev-from').fill('2025-12-31')
    await page.locator('#datev-to').fill('2026-01-01')
    await expect(dialog(page).getByRole('alert')).toContainText('Wirtschaftsjahr')
    await expect(button(page, 'Datei herunterladen')).toBeDisabled()
    await page.locator('#datev-from').fill('2026-01-01')
    await page.locator('#datev-to').fill('2026-03-31')
    const download = page.waitForEvent('download')
    await button(page, 'Datei herunterladen').click()
    expect((await download).suggestedFilename()).toBe('EXTF_Buchungsstapel.csv')
    expect(reads).toContain('/invoices/datev-export?from=2026-01-01&to=2026-03-31')
    await expect(dialog(page).getByRole('alert')).toContainText('2 Buchungen haben kein eindeutiges Erlöskonto')
  })

  test('Debitorennummern lassen sich übernehmen; doppelte lehnt der Dienst verständlich ab', async ({ page }) => {
    const { writes } = await finance(page, '/invoices', { debtors: [{ customer_id: ids.customer, customer_name: 'Muster GmbH', account_number: 10_001 }, { customer_id: id('9'), customer_name: 'Zweite GmbH', account_number: null }] })
    await button(page, 'DATEV-Export').click()
    await page.getByRole('tab', { name: 'Debitorennummern' }).click()
    const row = page.getByRole('row', { name: /Zweite GmbH/ }), field = page.getByLabel('Debitorennummer Zweite GmbH')
    await expect(row.getByRole('button', { name: 'Speichern' })).toBeDisabled()
    await field.fill('70000')
    await row.getByRole('button', { name: 'Speichern' }).click()
    await expect(row.getByRole('alert')).toContainText('10000 bis 69999')
    expect(writes).toHaveLength(0)
    await field.fill('10001')
    await row.getByRole('button', { name: 'Speichern' }).click()
    await expect(page.getByText('gehört bereits zu „Muster GmbH“')).toBeVisible()
    await field.fill('12000')
    await row.getByRole('button', { name: 'Speichern' }).click()
    await expect(page.getByText('Debitorennummer 12000 gespeichert')).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ method: 'PUT', path: `/invoices/datev/debtors/${id('9')}`, body: { account_number: 12_000 } })
    await expect(field).toHaveValue('12000')
    await page.locator('#debtor-search').fill('muster')
    await expect(row).toHaveCount(0)
    if (process.env.DATEV_SHOT) await page.screenshot({ path: `${process.env.DATEV_SHOT}-debtors.png` })
    await page.getByRole('tab', { name: 'Einstellungen' }).click()
    if (process.env.DATEV_SHOT) await page.screenshot({ path: `${process.env.DATEV_SHOT}-settings.png` })
  })

  test('Mitarbeitende erreichen keine Finanzseite und fragen keine Finanzdaten ab', async ({ page }) => {
    const asked: string[] = []
    page.on('request', request => { if (/\/api\/v1\/(invoices|quotes|expenses|banking|reporting)/.test(request.url())) asked.push(request.url()) })
    await finance(page, '/invoices', { invoices: [invoice()] }, 'user')
    for (const path of ['/invoices', '/quotes', '/expenses', '/banking']) {
      await page.goto(path)
      await expect(page.getByText('Kein Zugriff'), path).toBeVisible()
    }
    expect(asked).toEqual([])
  })

  test('Fehler des Dienstes erscheinen und lassen sich wiederholen', async ({ page }) => {
    let broken = true
    const refuse = (method: string, path: string): Reply | undefined => broken && path === '/invoices' && method === 'GET' ? { status: 500, error: { code: 'INTERNAL', message: 'x' } } : undefined
    await finance(page, '/invoices', { invoices: [invoice()] }, 'admin', refuse)
    await expect(page.getByText('Rechnungen konnten nicht geladen werden')).toBeVisible({ timeout: 15_000 })
    broken = false
    await button(page, /Erneut/).click()
    await expect(page.getByRole('row', { name: /RE-2026-00001/ })).toBeVisible()
  })
})

test.describe('Mahnungen und Bank', () => {
  test('Mahnlauf, Versand und Einstellungen sprechen den Dienst richtig an', async ({ page }) => {
    const { writes } = await finance(page, '/invoices/dunning', { invoices: [invoice()] })
    await button(page, 'Mahnlauf starten').click()
    await confirm(page, 'Mahnlauf starten')
    await expect(page.getByText('Mahnlauf beendet, 1 Mahnung erstellt')).toBeVisible()
    await page.getByRole('region', { name: 'Vorgemerkte Mahnungen' }).getByRole('button', { name: 'Als versendet vermerken' }).click()
    await expect(page.getByText('Mahnung als versendet vermerkt')).toBeVisible()
    await button(page, 'Einstellungen').click()
    await dialog(page).getByLabel('Gebühr 1. Mahnung (€)').fill('7,50')
    await confirm(page, 'Speichern')
    await expect(page.getByText('Mahneinstellungen gespeichert')).toBeVisible()
    expect(writes.map(write => `${write.method} ${write.path}`)).toEqual(['POST /dunning/check', `POST /dunning/entries/${ids.entry}/send`, 'PUT /dunning/config'])
    expect(writes[1].body).toEqual({ delivery: 'manual' })
    expect(writes[2].body).toEqual({ reminder_days: 7, dunning1_days: 14, dunning2_days: 28, reminder_fee: 0, dunning1_fee: 750, dunning2_fee: 1000, auto_send: false })
  })

  test('einzelne Rechnung mahnen', async ({ page }) => {
    const { writes } = await finance(page, '/invoices/dunning', { invoices: [invoice()] })
    await button(page, 'Mahnen').click()
    await page.locator('#dunning-notes').fill('Bitte melden')
    await button(page, 'An kunde@example.invalid senden').click()
    await expect(page.getByText('Zahlungserinnerung per E-Mail gesendet')).toBeVisible()
    expect(writes[0]).toMatchObject({ path: '/dunning/send-reminder', body: { invoice_id: ids.invoice, notes: 'Bitte melden', delivery: 'email' } })
  })

  test('Kontoauszug einlesen, zuordnen und mit Überzahlung verbuchen', async ({ page }) => {
    const { writes } = await finance(page, '/banking', { invoices: [invoice()] })
    const csv = 'Buchungstag;Betrag\n01.03.2026;119,00\n'
    await page.getByLabel('Kontoauszug auswählen').setInputFiles({ name: 'konto.csv', mimeType: 'text/csv', buffer: Buffer.from(csv) })
    await expect(page.getByRole('region', { name: 'Ergebnis des Imports' })).toContainText('Betrag fehlt')
    expect(writes[0]).toMatchObject({ method: 'POST', path: '/banking/import', raw: csv })
    await expect(page.getByRole('region', { name: 'Ergebnis des Imports' })).toContainText('Doppelt?')
    await button(page, 'Trotzdem übernehmen').click()
    await expect(page.getByText('Doppelt?')).toHaveCount(0)
    expect(writes[1]).toMatchObject({ method: 'POST', path: '/banking/import', raw: csv })
    await button(page, 'Automatisch zuordnen').click()
    await expect(page.getByText('1 Vorschlag gefunden, bitte prüfen und verbuchen')).toBeVisible()
    await button(page, 'Verbuchen').click()
    await expect(page.locator('#match-invoice')).toHaveValue(ids.invoice)
    await confirm(page, 'Zahlung verbuchen')
    await expect(page.getByText(/1,00\s€/).first()).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ path: '/banking/confirm-match', body: { transaction_id: ids.transaction, invoice_id: ids.invoice } })
    await page.getByRole('tab', { name: 'Verbucht' }).click()
    await expect(page.getByRole('row', { name: /Muster GmbH/ })).toBeVisible()
  })
})

test.describe('Angebote', () => {
  test('Angebot schreiben, Kundenlink erzeugen und zurückziehen', async ({ page }) => {
    const { writes } = await finance(page, '/quotes/new')
    await page.locator('#customer_name').fill('Kunde')
    await page.getByLabel('Betreff').fill('Stadtfest')
    await page.locator('#line-1-description').fill('Licht')
    await page.locator('#line-1-price').fill('99,99')
    await button(page, 'Angebot speichern').click()
    await expect(page.getByRole('heading', { name: 'AN-2026-00001' })).toBeVisible()
    expect(writes[0]).toMatchObject({ method: 'POST', path: '/quotes', body: { customer_id: null, project_id: null, subject: 'Stadtfest', quote_date: day(), payment_terms_days: 21, items: [{ unit_price: 9_999, quantity: 1, vat_rate: 1900 }] } })
    await button(page, 'Link erstellen').click()
    await expect(page.getByText(`/portal/quote/${token}`)).toBeVisible()
    await button(page, 'Link zurückziehen').click()
    await expect(button(page, 'Link erstellen')).toBeVisible()
    expect(writes.slice(1).map(write => `${write.method} ${write.path}`)).toEqual([`POST /quotes/${ids.created}/share`, `DELETE /quotes/${ids.created}/share`])
  })

  test('angenommenes Angebot wird genau einmal zur Rechnung', async ({ page }) => {
    const { writes } = await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ status: 'accepted', customer_response: 'accepted', customer_response_message: 'Passt', customer_response_at: '2026-03-10T09:00:00Z' })] })
    await expect(page.getByText('Passt')).toBeVisible()
    await button(page, 'In Rechnung umwandeln').click()
    await confirm(page, 'Rechnungsentwurf anlegen')
    await expect(page).toHaveURL(`/invoices/${ids.created}`)
    expect(writes).toHaveLength(1)
    expect(writes[0].body).toEqual({ performance_date: '' })
    await page.goto(`/quotes/${ids.quote}`)
    await expect(page.getByRole('heading', { name: 'AN-2026-00001' })).toBeVisible()
    await expect(button(page, 'In Rechnung umwandeln')).toHaveCount(0)
  })

  test('Umwandlung schlägt das Projektende als Leistungsdatum vor und lässt es ändern', async ({ page }) => {
    const { writes } = await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ status: 'accepted', project_id: ids.project })] })
    await button(page, 'In Rechnung umwandeln').click()
    const day = page.getByRole('dialog').getByLabel('Leistungsdatum')
    await expect(day).toHaveValue('2026-05-03')
    await day.fill('2026-05-02')
    await confirm(page, 'Rechnungsentwurf anlegen')
    await expect(page).toHaveURL(`/invoices/${ids.created}`)
    expect(writes[0].body).toEqual({ performance_date: '2026-05-02' })
  })

  test('angenommenes Angebot wird zum Projekt: Gerät vorgeschlagen, Rest als Notiz, danach verknüpft', async ({ page }) => {
    let attempts = 0
    const { writes } = await finance(page, `/quotes/${ids.quote}`, {
      quotes: [quote({ status: 'accepted', customer_id: ids.customer })],
      items: [item({ description: '3 × Tonanlage, Miete', quantity: 9 }), item({ id: id('9'), description: 'Anfahrt', quantity: 1, unit: 'Pauschale', position: 2 })],
    }, 'manager', (method, path) => {
      if (path === '/equipment') return { data: [{ id: ids.device, name: 'Tonanlage', sku: 'TA-1', quantity_total: 4 }], meta: { page: 1, per_page: 25, total: 1 } }
      if (method !== 'POST' || path !== '/projects/from-quote') return undefined
      if (++attempts === 1) return { status: 503, error: { code: 'UNAVAILABLE', message: 'Der Bestand ist gerade nicht erreichbar.' } }
      return { data: {
        project: { id: ids.project, name: 'Stadtfest', start_date: '2026-05-01', end_date: '2026-05-03' }, created: true, reservations: [{ reservation_id: id('1'), equipment_id: ids.device, quantity: 3 }],
        shortages: [], packlists: [], unmatched_positions: [{ description: 'Anfahrt', quantity: 1, unit: 'Pauschale' }],
      }, status: 201 }
    })
    await button(page, 'Projekt anlegen').click()
    await expect(page.locator('#quote-project-name')).toHaveValue('Stadtfest')
    await expect(page.locator('#quote-project-pieces-0')).toHaveValue('3')
    await expect(page.locator('#quote-project-pieces-1')).toHaveCount(0)
    await confirm(page, 'Projekt anlegen')
    await expect(dialog(page).getByRole('alert')).toContainText('Beginn und Ende')
    await page.locator('#quote-project-start').fill('2026-05-01')
    await page.locator('#quote-project-end').fill('2026-05-03')
    await confirm(page, 'Projekt anlegen')
    await expect(dialog(page).getByRole('alert')).toContainText('nicht erreichbar')
    const sent = page.waitForRequest(request => request.url().endsWith('/projects/from-quote'))
    await confirm(page, 'Projekt anlegen')
    expect((await sent).postDataJSON()).toMatchObject({
      quote_id: ids.quote, quote_number: 'AN-2026-00001', customer_id: ids.customer, name: 'Stadtfest', start_date: '2026-05-01', end_date: '2026-05-03',
      positions: [{ equipment_id: ids.device, quantity: 3 }, { description: 'Anfahrt', quantity: 1, unit: 'Pauschale' }],
    })
    await expect(dialog(page).getByText('1 Pauschale Anfahrt')).toBeVisible()
    expect(writes).toEqual([expect.objectContaining({ method: 'PATCH', path: `/quotes/${ids.quote}/project`, body: { project_id: ids.project } })])
    await button(page, 'Projekt öffnen').click()
    await expect(page).toHaveURL(`/projects/${ids.project}`)
    await page.goto(`/quotes/${ids.quote}`)
    await expect(page.getByRole('link', { name: 'Projekt öffnen' })).toBeVisible()
    await expect(button(page, 'Projekt anlegen')).toHaveCount(0)
  })

  test('Artikel aus dem Webshop bleiben beim Bearbeiten erhalten und werden im Projekt automatisch zugeteilt', async ({ page }) => {
    const article = { kind: 'type', id: id('7') }, heads = item({ description: 'Movinghead, Miete 01.05.2026 bis 03.05.2026', quantity: 4, equipment_id: null, article })
    const { writes } = await finance(page, `/quotes/${ids.quote}/edit`, { quotes: [quote({ status: 'draft' })], items: [heads] })
    await expect(page.getByLabel('Menge')).toHaveValue('4')
    await page.getByLabel('Menge').fill('3')
    await button(page, /speichern/i).first().click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].body).toMatchObject({ items: [{ quantity: 3, article }] })

    await page.unrouteAll()
    await finance(page, `/quotes/${ids.quote}`, { quotes: [quote({ status: 'accepted' })], items: [heads] })
    await button(page, 'Projekt anlegen').click()
    await expect(dialog(page).getByText('Gerätetyp: Freie Geräte werden beim Anlegen automatisch zugeteilt.')).toBeVisible()
    const sent = page.waitForRequest(request => request.url().endsWith('/projects/from-quote'))
    await confirm(page, 'Projekt anlegen')
    expect((await sent).postDataJSON().positions).toEqual([{ description: heads.description, article, quantity: 4, unit: 'Stück' }])
  })

  test('Projekt aus Angebot nimmt verknüpfte Geräte und den Mietzeitraum der Positionen', async ({ page }) => {
    const searches: string[] = []
    page.on('request', request => { const url = new URL(request.url()); if (url.pathname === '/api/v1/equipment') searches.push(url.searchParams.get('search') ?? '') })
    await finance(page, `/quotes/${ids.quote}`, {
      quotes: [quote({ status: 'accepted' })],
      items: [
        item({ description: 'Umbenanntes Gerät, Miete 02.05.2026 bis 05.05.2026', quantity: 4, unit: 'Stück', equipment_id: ids.device }),
        item({ id: id('9'), description: 'Funkgerät, Miete 30.04.2026 bis 03.05.2026', quantity: 2, unit: 'Stück', position: 2 }),
      ],
    }, 'manager', (_method, path) => path === '/equipment' ? { data: [], meta: { page: 1, per_page: 25, total: 0 } } : undefined)
    await button(page, 'Projekt anlegen').click()
    await expect(page.locator('#quote-project-pieces-0')).toHaveValue('4')
    await expect(page.getByLabel('Gerät für Position 1')).toHaveValue(ids.device)
    await expect(page.locator('#quote-project-pieces-1')).toHaveCount(0)
    await expect(page.locator('#quote-project-start')).toHaveValue('2026-04-30')
    await expect(page.locator('#quote-project-end')).toHaveValue('2026-05-05')
    await page.locator('#quote-project-end').fill('2026-05-06')
    await expect(page.locator('#quote-project-end')).toHaveValue('2026-05-06')
    expect(searches).toContain('Funkgerät')
    expect(searches).not.toContain('Umbenanntes Gerät')
  })

  const publicQuote = (values = {}) => ({
    quote: { quote_number: 'AN-2026-00001', status: 'sent', customer_name: 'Muster GmbH', subject: 'Stadtfest', intro_text: '', outro_text: '', quote_date: day(-1), valid_until: day(20), kleinunternehmer: false, payment_terms_days: 14, discount_pct: 0,
      total_net: 10_000, total_vat: 1_900, total_gross: 11_900, vat_groups: [{ rate: 1900, net: 10_000, vat: 1_900 }], customer_response: '', responded_at: null, can_respond: true, ...values },
    items: [{ position: 1, description: 'Tonanlage', quantity: 2, unit: 'Tage', unit_price: 5_000, vat_rate: 1900, discount_pct: 0, total_net: 10_000 }],
    company: { name: 'Verleih', street: 'Lagerweg 2', zip: '12345', city: 'Musterstadt', phone: '', email: '' },
  })

  test('Kunde sieht das Angebot ohne Anmeldung und nimmt es verbindlich an', async ({ page }) => {
    const calls: { method: string; path: string; body: unknown; auth?: string }[] = []
    let answered = false
    await mockApi(page, (request, url) => {
      if (!url.pathname.startsWith('/api/v1/public/quotes/')) return undefined
      calls.push({ method: request.method(), path: url.pathname, body: request.postDataJSON(), auth: request.headers().authorization })
      if (request.method() === 'POST') answered = true
      return { data: publicQuote(answered ? { status: 'accepted', customer_response: 'accepted', responded_at: '2026-03-10T09:00:00Z', can_respond: false } : {}) }
    })
    await page.goto(`/portal/quote/${token}`)
    await expect(page.getByText('Gesamt: 119,00 €')).toBeVisible()
    await page.getByLabel('Nachricht (freiwillig)').fill('Bis bald')
    await button(page, 'Angebot annehmen').click()
    expect(calls.filter(call => call.method === 'POST')).toHaveLength(0)
    await button(page, 'Ja, verbindlich annehmen').click()
    await expect(page.getByText('Vielen Dank! Dieses Angebot wurde angenommen.')).toBeVisible()
    expect(calls.at(-1)).toMatchObject({ method: 'POST', path: `/api/v1/public/quotes/${token}/respond`, body: { response: 'accepted', message: 'Bis bald' } })
    expect(calls.every(call => call.auth === undefined)).toBe(true)
    await page.reload()
    await expect(page.getByText('Vielen Dank! Dieses Angebot wurde angenommen.')).toBeVisible()
    await expect(button(page, 'Angebot annehmen')).toHaveCount(0)
  })

  test('abgelaufene, unbekannte und gesperrte Links werden erklärt', async ({ page }) => {
    let reply: Reply = { data: publicQuote({ status: 'expired', can_respond: false }) }
    await mockApi(page, (_request, url) => url.pathname.startsWith('/api/v1/public/') ? reply : undefined)
    await page.goto(`/portal/quote/${token}`)
    await expect(page.getByText(/leider abgelaufen/)).toBeVisible()
    await expect(button(page, 'Angebot annehmen')).toHaveCount(0)
    for (const status of [404, 429]) {
      reply = { status, error: { code: 'X', message: 'x' } }
      await page.reload()
      await expect(page.getByRole('alert')).toBeVisible()
      await expect(page.getByText('Tonanlage')).toHaveCount(0)
    }
  })
})

test.describe('Ausgaben und Auswertungen', () => {
  test('Ausgabe mit Beleg erfassen, herunterladen, freigeben und stornieren', async ({ page }) => {
    const { writes } = await finance(page, '/expenses')
    await button(page, '+ Neue Ausgabe').click()
    await page.locator('#expense-description').fill('Mikrofonkabel')
    await page.locator('#expense-amount').fill('119,00')
    await dialog(page).getByLabel('Belegdatei').setInputFiles(pdf)
    await confirm(page, 'Ausgabe speichern')
    await expect(page.getByText('Ausgabe gespeichert')).toBeVisible()
    expect(writes[0]).toMatchObject({ method: 'POST', path: '/expenses', body: { description: 'Mikrofonkabel', amount: 11_900, vat_rate: 1900, tip_amount: 0, project_id: '', category_id: '', expense_date: day(), expense_type: 'invoice' } })
    expect(writes[1].path).toBe(`/expenses/${ids.expense}/receipts`)
    expect(writes[1].raw).toMatch(/name="file"; filename="beleg\.pdf"[\s\S]*%PDF-1\.4 Test/)
    await page.goto(`/expenses?id=${ids.expense}`)
    const download = page.waitForEvent('download')
    await button(page, 'Herunterladen').click()
    expect(await readFile((await (await download).path())!, 'utf8')).toBe('%PDF-1.4')
    await button(page, 'Freigeben').click()
    await confirm(page, 'Verbindlich freigeben')
    await expect(page.getByText('Ausgabe freigegeben')).toBeVisible()
    for (const name of ['Bearbeiten', 'Löschen', 'Erneut prüfen']) await expect(button(page, name)).toHaveCount(0)
    await button(page, 'Stornieren').click()
    await expect(dialog(page).getByRole('button', { name: 'Endgültig stornieren' })).toBeDisabled()
    await page.locator('#cancel-reason').fill('Falscher Betrag')
    await confirm(page, 'Endgültig stornieren')
    await expect(page.getByText('Ausgabe storniert')).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ method: 'PATCH', path: `/expenses/${ids.expense}/cancel`, body: { reason: 'Falscher Betrag' } })
    await expect(page.getByText(/Storniert am .*: Falscher Betrag/)).toBeVisible()
    for (const name of ['Bearbeiten', 'Löschen', 'Stornieren', 'Freigeben']) await expect(button(page, name)).toHaveCount(0)
  })

  test('Ausgabe bearbeiten und mit Grund ablehnen', async ({ page }) => {
    const { writes } = await finance(page, `/expenses?id=${ids.expense}`, { expenses: [expense()] })
    await button(page, 'Bearbeiten').click()
    await expect(page.locator('#expense-amount')).toHaveValue('119,00')
    await page.locator('#expense-amount').fill('107')
    await page.locator('#expense-vat').fill('7')
    await confirm(page, 'Ausgabe speichern')
    await expect(page.getByText('Ausgabe gespeichert')).toBeVisible()
    expect(writes[0]).toMatchObject({ method: 'PUT', path: `/expenses/${ids.expense}`, body: { amount: 10_700, vat_rate: 700, vendor: 'Kabelhandel' } })
    await button(page, 'Ablehnen').click()
    await page.locator('#reject-reason').fill('Privat')
    await confirm(page, 'Ablehnen')
    await expect(page.getByText('Ausgabe abgelehnt')).toBeVisible()
    expect(writes[1]).toMatchObject({ method: 'PATCH', path: `/expenses/${ids.expense}/reject`, body: { reason: 'Privat' } })
  })

  test('Kategorien anlegen und Standardkategorien ergänzen', async ({ page }) => {
    const { writes } = await finance(page, '/expenses')
    await page.getByRole('tab', { name: 'Kategorien' }).click()
    await button(page, 'Standardkategorien ergänzen').click()
    await expect(page.getByRole('cell', { name: 'Miete' })).toBeVisible()
    await button(page, '+ Neue Kategorie').click()
    await dialog(page).getByLabel('Name *').fill('Transport')
    await dialog(page).getByLabel('Buchungskonto').fill('4500')
    await confirm(page, 'Kategorie speichern')
    await expect(page.getByRole('cell', { name: 'Transport' })).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ method: 'POST', path: '/expense-categories', body: { name: 'Transport', code: '4500', description: '', is_active: true } })
  })

  test('Auswertungen zeigen echte Kennzahlen und rechnen auf Wunsch neu', async ({ page }) => {
    const { writes } = await finance(page, '/reports')
    await expect(page.getByRole('group', { name: 'Kennzahlen' })).toContainText('40')
    await button(page, 'Neu berechnen').click()
    await expect.poll(() => writes.map(write => write.path)).toEqual(['/reporting/kpis/refresh'])
    await expect(page.getByRole('group', { name: 'Umsatz und Ausgaben' })).toContainText('100,00 €')
  })

  test('Projekt-Finanzen rechnen aus Reservierungen und führen zur Rechnung', async ({ page }) => {
    await finance(page, `/projects/${ids.project}?tab=finance`, { invoices: [invoice({ project_id: ids.project })], quotes: [quote({ project_id: ids.project })], expenses: [expense({ project_id: ids.project })] })
    await expect(page.getByText('273,00 €').first()).toBeVisible()
    for (const name of ['Angebote', 'Rechnungen', 'Ausgaben']) await expect(page.getByRole('region', { name, exact: true }).getByRole('link').first()).toBeVisible()
    await button(page, 'Rechnung erstellen').click()
    await expect(page.locator('#line-1-price')).toHaveValue('45,50')
  })

  test('direkt zugewiesene Geräte zählen im Mietpreis mit, bestätigte Reservierungen nur einmal', async ({ page }) => {
    const row = { project_id: ids.project, equipment_id: ids.device, checked_out: 0, returned: 0, returned_damaged: 0, outstanding: 0, status: 'planned', allocated_from: '2026-04-30T22:00:00Z', allocated_until: '2026-05-03T22:00:00Z' }
    await finance(page, `/projects/${ids.project}?tab=finance`, {}, 'admin', (method, path) => method === 'GET' && path === `/projects/${ids.project}/equipment` ? { data: [
      { ...row, id: id('1'), quantity: 2, source_kind: 'reservation' }, { ...row, id: id('2'), quantity: 1, source_kind: 'manual' }, { ...row, id: id('3'), quantity: 5, source_kind: 'manual', status: 'released' },
    ] } : undefined)
    // (2 reserviert + 1 zugewiesen) × 3 Tage × 45,50 €
    await expect(page.getByText('409,50 €').first()).toBeVisible()
  })

  test('alle Finanzseiten passen auf ein Handy', async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await finance(page, '/invoices', { invoices: [invoice()], quotes: [quote()], expenses: [expense()], items: [item()] })
    for (const path of ['/invoices', `/invoices/${ids.invoice}`, '/invoices/new', '/invoices/dunning', '/quotes', `/quotes/${ids.quote}`, '/banking', '/expenses', '/reports']) {
      await page.goto(path)
      await expect(page.getByRole('heading', { level: 1 }).first()).toBeVisible()
      await expect(page.getByText('Daten werden geladen…')).toHaveCount(0)
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), path).toBeLessThanOrEqual(1)
    }
  })
})
