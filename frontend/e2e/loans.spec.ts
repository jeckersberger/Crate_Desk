import { test, expect, type Page } from '@playwright/test'
import { customer, equipment, equipmentRow, now, project } from './core.fixture'
import { borrowed, device, from, line, loan, loanId, loanWorld, loanedEquipment, north, south, spot, terms, until } from './loans.fixture'
import { pick } from './picker.fixture'

const dialog = (page: Page, name: string) => page.getByRole('dialog', { name })
const shortage = { equipment_id: equipment, equipment_name: 'LED Scheinwerfer', capacity: 4, required: 7, missing: 3, from, to: until, projects: [{ project_id: project, confirmed: 2, open: 5 }] }
const found = (partner_id: string, partner_name: string, items: unknown[], error = '') => ({ partner_id, partner_name, items, total: items.length, error })
const outLoan = (over = {}) => loan({ role: 'borrower', status: 'out', wish: null, project_id: project, project_name: 'Stadtfest', devices: [device({ out: 1 })], ...over })

test('Verleiher: neue Anfrage prüfen, Partner als Kunden wählen und zusagen', async ({ page }) => {
  const state = await loanWorld(page, { loans: [loan()], customerId: null, step: () => ({ status: 'confirmed', wish: null, project_id: project, project_name: 'Verleih an Lichtverleih Süd', devices: [device()] }) })
  await page.goto('/federation?bereich=lending')
  await expect(page.locator('.module-stats')).toContainText('Zu beantworten1')
  await page.getByRole('button', { name: '4 × LED-Spot öffnen' }).click()
  const detail = dialog(page, 'Verleih an Lichtverleih Süd')
  await expect(detail.getByText('01.05.2027, 08:00 Uhr – 03.05.2027, 18:00 Uhr')).toBeVisible()
  await expect(detail.getByRole('row', { name: /LED-Spot/ })).toContainText('nur 3')
  await expect(detail.getByText('Zusammen 180,00 € netto für den ganzen Zeitraum')).toBeVisible()
  const confirm = detail.getByRole('button', { name: 'Zusagen' })
  await expect(confirm).toBeDisabled()
  await detail.getByRole('button', { name: 'Lichtverleih Süd GmbH' }).click()
  await detail.getByLabel('Nachricht an den Partner (freiwillig)').fill('Abholung ab 8 Uhr')
  await confirm.click()
  await expect(detail.getByText('Zugesagt').first()).toBeVisible()
  await expect(detail.getByRole('link', { name: 'Projekt „Verleih an Lichtverleih Süd“' })).toHaveAttribute('href', `/projects/${project}?tab=equipment`)
  expect(state.writes).toMatchObject([{ path: `/api/v1/federation-loans/${loanId}/confirm`, body: { revision: 1, note: 'Abholung ab 8 Uhr', customer_id: customer } }])
})

test('Verleiher: ohne Preis geht erst ein Vorschlag hinaus, höchstens in angefragter Menge', async ({ page }) => {
  const open = terms({ lines: [line({ price: null, seen: null })] })
  const state = await loanWorld(page, { loans: [loan({ terms: open, wish: open })], step: (_, body) => ({ proposal: body.terms, answer: body.note }) })
  await page.goto(`/federation?bereich=lending&leihe=${loanId}`)
  const detail = dialog(page, 'Verleih an Lichtverleih Süd')
  await expect(detail.getByRole('button', { name: 'Zusagen' })).toHaveCount(0)
  await detail.getByRole('button', { name: 'Preis nennen oder ändern' }).click()
  const item = detail.getByRole('group', { name: 'LED-Spot' })
  await item.getByLabel('Menge').fill('5')
  await item.getByLabel('Preis je Stück netto (€)').fill('45,00')
  await detail.getByRole('button', { name: 'Vorschlag senden' }).click()
  await expect(detail.getByRole('alert')).toHaveText('„LED-Spot“ wurde nur 4-mal angefragt. Mehr lässt sich nicht vorschlagen.')
  await item.getByLabel('Menge').fill('3')
  await detail.getByRole('button', { name: 'Vorschlag senden' }).click()
  await expect(detail.getByRole('region', { name: 'Ihr Vorschlag' })).toContainText('bisher 4')
  await expect(detail.getByText('Wartet auf Antwort')).toBeVisible()
  expect(state.writes.at(-1)).toMatchObject({ path: `/api/v1/federation-loans/${loanId}/propose`, body: { terms: { from, until, lines: [{ id: spot, quantity: 3, price: 4500 }] } } })
})

test('Verleiher: eine Ablehnung des Dienstes bleibt sichtbar und gilt nicht als Zusage', async ({ page }) => {
  await loanWorld(page, { loans: [loan()], step: () => 'Im Zeitraum sind nur 3 LED-Spot frei.' })
  await page.goto(`/federation?leihe=${loanId}`)
  const detail = dialog(page, 'Verleih an Lichtverleih Süd')
  await detail.getByRole('button', { name: 'Zusagen' }).click()
  await expect(detail.getByRole('alert')).toHaveText('Im Zeitraum sind nur 3 LED-Spot frei.')
  await expect(detail.getByText('Neue Anfrage')).toBeVisible()
})

test('Freigaben: einschalten, Gerätetyp mit festem Preis freigeben und mit den Augen des Partners sehen', async ({ page }) => {
  const state = await loanWorld(page, { role: 'admin', other: ({ path, query }, reply) => path === '/api/v1/equipment-shop' ? reply.page([{ kind: query.get('kind'), id: spot, name: 'LED-Spot', category: 'Licht', visible: false, description: '', day_price: null, photos: 0 }]) : undefined })
  await page.goto('/federation?bereich=sharing')
  const toggle = page.getByRole('switch', { name: 'Geräte für Partner freigeben' })
  await expect(toggle).not.toBeChecked()
  await expect(page.getByText('Ausgeschaltet: Kein Partner sieht etwas von Ihrem Bestand.', { exact: false })).toBeVisible()
  await toggle.click()
  await expect(toggle).toBeChecked()
  await page.getByRole('button', { name: 'Freigabe hinzufügen' }).click()
  const form = dialog(page, 'Freigabe hinzufügen')
  await form.getByLabel('Art').selectOption('type')
  await pick(form, 'Gerätetyp', 'LED-Spot')
  await form.getByLabel('Für wen?').selectOption({ label: 'Nur Lichtverleih Süd' })
  await form.getByLabel('Fester Tagespreis netto je Stück (€)').fill('12,50')
  await form.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('row', { name: /LED-Spot.*Nur Lichtverleih Süd.*Freigegeben.*12,50/ })).toBeVisible()
  await page.getByRole('button', { name: 'Das sieht Lichtverleih Süd' }).click()
  await expect(dialog(page, 'Das sieht Lichtverleih Süd').getByRole('row', { name: /LED-Spot 1 von 1 Stück/ })).toBeVisible()
  expect(state.writes.slice(0, 2).map(write => write.body)).toEqual([{ enabled: true }, { partner_id: south, kind: 'type', ref_id: spot, label: 'LED-Spot', excluded: false, day_price: 1250 }])
})

test('Leihender: aus dem Projekt suchen, bei zwei Partnern sammeln und getrennt anfragen', async ({ page }) => {
  const state = await loanWorld(page, { search: body => [
    found(south, 'Lichtverleih Süd', [{ ...line(), quantity: body.quantity, available: 2, contents: [{ name: 'Netzkabel', quantity: 1 }] }]),
    found(north, 'Tonverleih Nord', [{ ...line({ id: equipment, kind: 'device', name: 'Spot 200', price: null }), quantity: body.quantity, available: body.quantity, contents: [] }]),
    found('cccccccc-cccc-4ccc-8ccc-cccccccccccc', 'Bühnenbau Ost', [], 'Der Partner antwortet nicht.'),
  ] })
  await page.goto(`/projects/${project}?tab=equipment`)
  await page.getByRole('region', { name: 'Zumietungen' }).getByRole('button', { name: 'Beim Partner suchen' }).click()
  const search = dialog(page, 'Beim Partner suchen')
  await expect(search.getByLabel('Von *')).toHaveValue('2027-05-01')
  await search.getByLabel('Was suchen Sie?').fill('Spot')
  await search.getByLabel('Menge').fill('3')
  await search.getByRole('button', { name: 'Suchen', exact: true }).click()
  await expect(search.getByRole('status')).toContainText('Bühnenbau Ost: Der Partner antwortet nicht.')
  await expect(search.getByRole('region', { name: 'Lichtverleih Süd' })).toContainText('Nur 2 von 3 Stück frei')
  await search.getByRole('button', { name: 'LED-Spot auswählen' }).click()
  await search.getByRole('button', { name: 'Spot 200 auswählen' }).click()
  await search.getByRole('button', { name: '2 Anfragen senden' }).click()
  await expect(search.getByText('Anfrage ist verschickt.')).toHaveCount(2)
  await search.getByRole('button', { name: 'Fertig' }).click()
  await expect(page.getByRole('region', { name: 'Zumietungen' }).getByRole('row', { name: /2 × LED-Spot.*Lichtverleih Süd.*Angefragt/ })).toBeVisible()
  const [asked, ...sent] = state.writes
  expect(asked.body).toEqual({ from, until, search: 'Spot', quantity: 3, page: 1, partners: [] })
  expect(sent.map(write => write.body)).toMatchObject([
    { partner_id: south, project_id: project, terms: { from, until, lines: [{ kind: 'type', id: spot, quantity: 2, price: 4500 }] } },
    { partner_id: north, project_id: project, terms: { lines: [{ kind: 'device', id: equipment, quantity: 3, price: null }] } },
  ])
})

test('Leihender: ein Engpass füllt die Suche mit Gerät, Menge, Projekt und genauer Zeit vor', async ({ page }) => {
  await loanWorld(page, { other: ({ path }, reply) => path === '/api/v1/equipment/shortages' ? reply.ok([shortage]) : undefined })
  await page.goto('/shortages')
  await page.getByRole('row', { name: /LED Scheinwerfer/ }).getByRole('button', { name: /Partner/ }).click()
  const search = dialog(page, 'Beim Partner suchen')
  await expect(search.getByLabel('Was suchen Sie?')).toHaveValue('LED Scheinwerfer')
  await expect(search.getByLabel('Menge')).toHaveValue('3')
  await expect(search.getByLabel('Uhrzeit für den Beginn', { exact: true })).toHaveValue('08:00')
  await expect(search.getByRole('combobox', { name: 'Für welches Projekt? *' })).toHaveValue('Stadtfest')
})

test('Leihender: Vorschlag annehmen und später eine Verlängerung mit neuem Preis anfragen', async ({ page }) => {
  const offered = loan({ role: 'borrower', project_id: project, project_name: 'Stadtfest', proposal: terms({ lines: [line({ quantity: 3 })] }) })
  const state = await loanWorld(page, { loans: [offered], step: (action, body) => action === 'agree' ? { wish: offered.proposal, proposal: null, pending: 'agree' } : { wish: body.terms, pending: 'change' } })
  await page.goto('/federation')
  await page.getByLabel('Status').selectOption('waiting')
  await page.getByRole('button', { name: '4 × LED-Spot öffnen' }).click()
  const detail = dialog(page, 'Leihe von Lichtverleih Süd')
  await detail.getByRole('button', { name: 'Vorschlag annehmen' }).click()
  await expect(detail.getByText('Die Antwort des Partners steht noch aus.', { exact: false })).toBeVisible()
  await detail.getByRole('button', { name: 'Zeitraum oder Menge ändern' }).click()
  await detail.getByLabel('Bis *').fill('2027-05-04')
  await detail.getByRole('button', { name: 'Preis prüfen' }).click()
  await expect(detail.getByRole('region', { name: 'So wird angefragt' })).toContainText('50,00 €')
  await detail.getByRole('button', { name: 'Änderung anfragen' }).click()
  await expect.poll(() => state.writes.at(-1)).toMatchObject({ path: `/api/v1/federation-loans/${loanId}/change`, body: { terms: { until: '2027-05-04T16:00:00Z', lines: [{ quantity: 3, price: 5000 }] } } })
})

test('Lager meldet zurückgebracht, sieht aber keine Preise und nichts zum Zusagen', async ({ page }) => {
  const hidden = terms({ lines: [line({ price: null, seen: null })] })
  const state = await loanWorld(page, { role: 'user', loans: [outLoan({ terms: hidden })], step: () => ({ brought_back_at: now }) })
  await page.goto('/federation')
  await expect(page.getByRole('tab', { name: 'Freigaben' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Beim Partner suchen' })).toHaveCount(0)
  await expect(page.getByRole('columnheader', { name: 'Preis netto' })).toHaveCount(0)
  await page.getByRole('button', { name: '4 × LED-Spot öffnen' }).click()
  const detail = dialog(page, 'Leihe von Lichtverleih Süd')
  await expect(detail.getByRole('button', { name: 'Zeitraum oder Menge ändern' })).toHaveCount(0)
  await detail.getByRole('button', { name: 'Geräte zurückgebracht' }).click()
  await expect(detail.getByText('Der Verleiher bucht die Rücknahme.', { exact: false })).toBeVisible()
  expect(state.writes).toHaveLength(1)
})

test('Startseite erinnert erst kurz vor der Rückgabe an den Partner', async ({ page }) => {
  await loanWorld(page, { loans: [outLoan()] })
  const notice = page.getByRole('region', { name: 'Rückgabe an Partner' })
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Übersicht' })).toBeVisible()
  await expect(notice).toHaveCount(0)
  await page.clock.setFixedTime(new Date('2027-05-02T10:00:00Z'))
  await page.reload()
  await expect(notice).toContainText('Bald an Partner zurückgeben')
  await page.clock.setFixedTime(new Date('2027-05-04T10:00:00Z'))
  await page.reload()
  await expect(notice).toContainText('4 × LED-Spot an Lichtverleih Süd, überfällig seit 03.05.2027, 18:00 Uhr')
  await notice.getByRole('link', { name: '4 × LED-Spot' }).click()
  await expect(dialog(page, 'Leihe von Lichtverleih Süd')).toBeVisible()
})

test('Leihgeräte sind in Liste und Karte gekennzeichnet und nicht zu ändern', async ({ page }) => {
  await loanWorld(page, { other: ({ path }, reply) => {
    if (path === '/api/v1/equipment') return reply.route.fulfill({ json: { data: [loanedEquipment(), equipmentRow()], error: null, meta: { page: 1, per_page: 20, total: 2 } } })
    return path === `/api/v1/equipment/${borrowed}` ? reply.ok(loanedEquipment()) : undefined
  } })
  await page.goto('/equipment')
  await expect(page.getByRole('row', { name: /LED-Spot 1/ })).toContainText('Leihgerät von Lichtverleih Süd')
  await expect(page.getByRole('button', { name: 'LED Scheinwerfer löschen' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'LED-Spot 1 löschen' })).toHaveCount(0)
  await page.getByRole('link', { name: 'LED-Spot 1' }).click()
  await expect(page.getByRole('heading', { name: 'Leihgerät von Lichtverleih Süd' })).toBeVisible()
  await expect(page.getByText('LED-01')).toBeVisible()
  for (const name of ['Bearbeiten', 'Löschen']) await expect(page.getByRole('button', { name })).toHaveCount(0)
  await expect(page.getByText('Preisgestaltung')).toHaveCount(0)
})

test('ein Code, der zu zwei Geräten gehört, wird mit großen Tasten zur Auswahl gestellt', async ({ page }) => {
  await loanWorld(page, { other: ({ path }, reply) => {
    if (path === '/api/v1/scan/resolve/LED-01') return reply.route.fulfill({ status: 409, json: { data: null, error: { code: 'SCAN_AMBIGUOUS', message: 'Dieser Code gehört zu mehreren Geräten.', details: { candidates: [
      { id: equipment, name: 'LED Scheinwerfer', origin: 'Eigenes Gerät', loan: false }, { id: borrowed, name: 'LED-Spot 1', origin: 'Leihgerät von Lichtverleih Süd', loan: true }] } } } })
    return path === `/api/v1/equipment/${equipment}` ? reply.ok(equipmentRow()) : undefined
  } })
  const scan = async () => { await page.getByLabel('Artikelkennung', { exact: true }).fill('LED-01'); await page.getByRole('button', { name: 'Artikel erkennen' }).click() }
  await page.goto('/warehouse/bookings')
  await scan()
  const choice = dialog(page, 'Welches Gerät ist es?')
  await expect(choice.getByRole('button', { name: /LED-Spot 1.*Leihgerät von Lichtverleih Süd/ })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('alert')).toContainText('Es wurde kein Gerät ausgewählt.')
  await scan()
  await choice.getByRole('button', { name: /LED Scheinwerfer/ }).click()
  await expect(page).toHaveURL(new RegExp(`equipment=${equipment}`))
})

test('die englische Oberfläche zeigt Anfrage, Leihgerät und Freigaben auf Englisch', async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem('cratedesk_language', 'en'))
  await loanWorld(page, { loans: [outLoan({ terms: terms({ until: '2027-04-01T08:00:00Z' }), brought_back_at: from })], enabled: true, other: ({ path }, reply) => path === `/api/v1/equipment/${borrowed}` ? reply.ok(loanedEquipment()) : undefined })
  await page.goto(`/federation?leihe=${loanId}`)
  const detail = dialog(page, 'Loan from Lichtverleih Süd')
  await expect(detail.getByText('You have reported: brought back on')).toBeVisible()
  await expect(detail.getByRole('link', { name: 'Project “Stadtfest”' })).toBeVisible()
  const shots = process.env.LOAN_SHOTS
  if (shots) await page.screenshot({ path: `${shots}/englisch-leihe.png` })
  await page.goto(`/equipment/${borrowed}`)
  await expect(page.getByRole('heading', { name: 'Device on loan from Lichtverleih Süd' })).toBeVisible()
  await page.goto('/federation?bereich=sharing')
  await expect(page.getByRole('button', { name: 'What Lichtverleih Süd sees' })).toBeVisible()
  if (shots) await page.screenshot({ path: `${shots}/englisch-freigaben.png` })
})

// Sichtprüfung: mit LOAN_SHOTS=<ordner> entstehen Bilder jeder Ansicht.
for (const scheme of ['dark', 'light'] as const) test(`alle Ansichten passen auf 375 px, ${scheme}`, async ({ page }) => {
  test.slow()
  await page.setViewportSize({ width: 375, height: 812 })
  await page.addInitScript(dark => localStorage.setItem('theme-storage', JSON.stringify({ version: 0, state: { isDarkMode: dark, hasExplicitChoice: true } })), scheme === 'dark')
  const [second, third, fourth] = [1, 2, 3].map(n => `9999999${n}-9999-4999-8999-999999999999`)
  await loanWorld(page, {
    loans: [
      loan(), loan({ id: second, partner_name: 'Tonverleih Nord', status: 'confirmed', project_id: project, project_name: 'Verleih an Tonverleih Nord', wish: terms({ until: '2027-05-04T16:00:00Z', lines: [line({ quantity: 5 }), line({ id: equipment, name: 'Traverse 3 m mit einem recht langen Namen', quantity: 12 })] }), devices: [device()] }),
      outLoan({ id: third, terms: terms({ until: '2027-04-01T08:00:00Z' }), notes: ['„LED-Spot 2“ passt nicht mehr ins Projekt.'] }),
      loan({ id: fourth, role: 'borrower', project_id: project, project_name: 'Stadtfest', undelivered: true, proposal: terms({ lines: [line({ quantity: 3 })] }), answer: 'Einer ist leider in Reparatur.' }),
    ],
    shares: [{ id: second, partner_id: null, kind: 'category', ref_id: spot, label: 'Licht', excluded: false, day_price: null }, { id: third, partner_id: south, kind: 'device', ref_id: equipment, label: 'Lichtpult', excluded: true, day_price: null }],
    enabled: true,
    search: body => [found(south, 'Lichtverleih Süd', [{ ...line(), quantity: body.quantity, available: 2, contents: [{ name: 'Netzkabel', quantity: 1 }] }]), found(north, 'Tonverleih Nord', [], 'Der Partner antwortet nicht.')],
    other: ({ path }, reply) => {
      if (path === '/api/v1/equipment/shortages') return reply.ok([shortage])
      if (path === '/api/v1/equipment') return reply.route.fulfill({ json: { data: [loanedEquipment(), equipmentRow()], error: null, meta: { page: 1, per_page: 20, total: 2 } } })
      if (path === `/api/v1/equipment/${borrowed}`) return reply.ok(loanedEquipment())
      if (path === '/api/v1/scan/resolve/LED-01') return reply.route.fulfill({ status: 409, json: { data: null, error: { code: 'SCAN_AMBIGUOUS', message: '', details: { candidates: [{ id: equipment, name: 'LED Scheinwerfer', origin: 'Eigenes Gerät', loan: false }, { id: borrowed, name: 'LED-Spot 1', origin: 'Leihgerät von Lichtverleih Süd', loan: true }] } } } })
    },
  })
  const views: [string, string, (() => Promise<unknown>)?][] = [
    ['zumietungen', '/federation'], ['verleih', '/federation?bereich=lending'], ['freigaben', '/federation?bereich=sharing'],
    ['anfrage', `/federation?bereich=lending&leihe=${loanId}`], ['aenderung', `/federation?bereich=lending&leihe=${second}`], ['ueberfaellig', `/federation?leihe=${third}`], ['vorschlag', `/federation?leihe=${fourth}`],
    ['suche', '/federation', async () => {
      await page.getByRole('button', { name: 'Beim Partner suchen' }).click()
      const search = dialog(page, 'Beim Partner suchen')
      await pick(search, 'Für welches Projekt? *', 'Stadtfest')
      await search.getByLabel('Menge').fill('3')
      await search.getByRole('button', { name: 'Suchen', exact: true }).click()
      await search.getByRole('button', { name: 'LED-Spot auswählen' }).click()
    }],
    ['projekt', `/projects/${project}?tab=equipment`], ['engpass', '/shortages'], ['geraete', '/equipment'], ['leihgeraet', `/equipment/${borrowed}`], ['startseite', '/'], ['rueckgaben', '/reports?report=returns'],
    ['auswahl', '/warehouse/bookings', async () => { await page.getByLabel('Artikelkennung', { exact: true }).fill('LED-01'); await page.getByRole('button', { name: 'Artikel erkennen' }).click(); await expect(dialog(page, 'Welches Gerät ist es?')).toBeVisible() }],
  ]
  const shots = process.env.LOAN_SHOTS
  for (const [name, path, prepare] of views) {
    await page.goto(path)
    await expect(page.getByRole('heading').first()).toBeVisible({ timeout: 20_000 })
    if (path.includes('leihe=')) await expect(page.getByRole('dialog').getByRole('list', { name: 'Verlauf' })).toBeVisible()
    await prepare?.()
    await expect(page.getByText(/wird geladen|werden geladen/)).toHaveCount(0)
    expect(await page.evaluate(() => [...document.querySelectorAll<HTMLElement>('main section, main input, main select, main button, main article, [role=dialog] button, [role=dialog] input, [role=dialog] section')]
      .filter(node => !node.closest('table, .module-tabs, .tab, [role=tablist]') && node.getBoundingClientRect().right > window.innerWidth + 1).map(node => node.outerHTML.slice(0, 120))), name).toEqual([])
    if (!shots) continue
    await page.screenshot({ path: `${shots}/${name}-375-${scheme}.png`, fullPage: true })
    await page.setViewportSize({ width: 1440, height: 900 })
    await page.screenshot({ path: `${shots}/${name}-1440-${scheme}.png` })
    await page.setViewportSize({ width: 375, height: 812 })
  }
})
