import { expect, test, type Page } from '@playwright/test'
import { mockApi, signIn, type Reply, type Role } from './platform.fixture'

type Row = Record<string, unknown>
const uid = (n: number) => `cccccccc-cccc-4ccc-8ccc-${String(n).padStart(12, '0')}`
const [first, second, type, device, set, customer, quoteId, projectId, photo] = [1, 2, 10, 11, 12, 20, 30, 40, 50].map(uid)

const order = (over: Row = {}): Row => ({
  id: first, number: 'WS-2027-0001', status: 'open', mode: 'request', name: 'Erika Muster', company: 'Festverein', email: 'erika@example.test', phone: '0170 1234567', street: 'Festplatz 2', zip: '54321', city: 'Festdorf', country: 'DE',
  fulfilment: 'delivery', delivery_street: 'Halle 3', delivery_zip: '54321', delivery_city: 'Festdorf', remark: 'Bitte vor 9 Uhr.', starts_at: '2027-05-06T22:00:00Z', ends_at: '2027-05-08T22:00:00Z', days: 2, prices_shown: true,
  kleinunternehmer: false, vat_rate: 1900, total_net: 40000, total_vat: 7600, total_gross: 47600, delivery_net: null, delivery_km: null, terms_text: 'Pfleglich behandeln.', terms_accepted_at: '2027-01-01T10:00:00Z', message: '', internal_note: '', customer_id: null, quote_id: null, quote_number: '', project_id: null,
  created_at: '2027-01-01T10:00:00Z', closed_at: null, anonymized_at: null, ...over,
})
const items = [{ kind: 'type', id: type, quantity: 4, name: 'Movinghead Spot 250', unit: 'Stück', unit_price_net: 10000, included: [{ name: 'Netzkabel 5 m', unit: 'Stück', quantity: 1 }] }]
const detail = (over: Row = {}): Row => ({ ...order(), items, stock: [{ quantity: 4, available: 4, missing: [], gone: false }], stock_error: '', matches: [{ id: customer, company_name: 'Festverein e. V.', customer_number: 'K-0007', zip: '54321', city: 'Festdorf' }], ...over })
const pricing = { mode: 'request', flat_net: 0, zones: [], base_net: 0, per_km_net: 0, max_km: 0, free_from_net: 0 }
const setup = (over: Row = {}): Row => ({ delivery_pricing: pricing, enabled: false, mode: 'request', show_prices: true, pickup: true, delivery: false, greeting: '', terms: '', lead_hours: 24, max_days: 90, retention_days: 180, obstacle: '', ...over })

interface Options { role?: Role; order?: Row; setup?: Row; modules?: string[]; accept?: (body: Row, tries: number) => Reply & { details?: unknown } }

async function webshop(page: Page, path: string, options: Options = {}) {
  let current = options.order ?? detail(), settings = options.setup ?? setup(), tries = 0
  let offer: Row[] = [
    { kind: 'type', id: type, name: 'Movinghead Spot 250', description: 'Heller Scheinwerfer.', category_id: null, photo_type_ids: [type], category: 'Licht', visible: true, day_price_net: 5000 },
    { kind: 'device', id: device, name: 'Nebelmaschine', description: '', category_id: null, photo_type_ids: [], category: 'Effekte', visible: false, day_price_net: null },
    { kind: 'set', id: set, name: 'Partyset klein', description: '', category_id: null, photo_type_ids: [type], category: '', visible: false, day_price_net: 8000 },
  ]
  let photos: Row[] = [{ id: photo, position: 0, shop_visible: false, width: 800, height: 600, created_at: '2027-01-01T10:00:00Z' }]
  const calls: { path: string; body: Row }[] = [], reads: URL[] = []
  const picture = await page.screenshot({ type: 'jpeg', clip: { x: 0, y: 0, width: 80, height: 60 } })
  await signIn(page, options.role ?? 'admin')
  await mockApi(page, async (request, url, route) => {
    const path = url.pathname.replace('/api/v1', ''), method = request.method()
    const body = method === 'GET' ? {} : (() => { try { return request.postDataJSON() as Row } catch { return {} } })()
    if (method === 'GET') reads.push(url); else calls.push({ path: `${method} ${path}`, body })
    if (path === '/config/modules.enabled') return { data: { key: 'modules.enabled', value: options.modules ?? ['warehouse', 'projects', 'webshop'] } }
    if (path === '/shop/settings') { if (method === 'PUT') settings = { ...settings, ...body }; return { data: settings } }
    if (path === '/transport-orders/route-settings') return { data: { configured: false } }
    if (path === '/shop/orders') {
      const status = url.searchParams.get('status'), rows = [order({ status: current.status }), order({ id: second, number: 'WS-2027-0002', status: 'rejected', company: '', name: 'Max Beispiel', total_gross: 0 })]
      const found = rows.filter(row => !status || row.status === status || status === 'open' && ['quoted', 'confirming'].includes(String(row.status)))
      return { data: found, meta: { page: 1, per_page: 25, total: found.length } }
    }
    if (path === `/shop/orders/${first}`) return { data: current }
    if (path.endsWith('/note')) { current = { ...current, internal_note: body.note }; return { data: { saved: true } } }
    if (path.endsWith('/reject')) return { data: current = { ...current, status: 'rejected', message: body.message, closed_at: '2027-01-02T10:00:00Z' } }
    if (path === `/shop/orders/${first}/accept`) {
      const special = options.accept?.(body, ++tries)
      if (special?.error) { await route.fulfill({ status: special.status, json: { data: null, error: { ...special.error, details: special.details } } }); return 'handled' }
      current = { ...current, customer_id: customer, quote_id: quoteId, quote_number: 'AN-2027-0005', status: body.action === 'quote' ? 'quoted' : 'confirmed', ...(body.action === 'confirm' ? { project_id: projectId, message: body.message, closed_at: '2027-01-02T10:00:00Z' } : {}) }
      return special ?? { data: { order: current, shortages: [] } }
    }
    if (path === '/customers') return { data: [{ id: uid(21), company_name: 'Anderer Kunde GmbH', email: '', phone: '' }], meta: { page: 1, per_page: 50, total: 1 } }
    if (path === '/equipment-shop') {
      const text = (url.searchParams.get('search') ?? '').toLowerCase(), visible = url.searchParams.get('visible')
      const found = offer.filter(row => String(row.name).toLowerCase().includes(text) && (!url.searchParams.get('kind') || row.kind === url.searchParams.get('kind')) && (!visible || String(row.visible) === visible))
      return { data: found, meta: { page: 1, per_page: 50, total: found.length } }
    }
    if (path === '/equipment-shop/changes') {
      const ids = (body.items as Row[]).map(item => item.id)
      offer = offer.map(row => ids.includes(row.id) ? { ...row, visible: body.visible ?? row.visible, description: body.description ?? row.description } : row)
      await route.fulfill({ status: 204 }); return 'handled'
    }
    if (path === `/photos/${photo}/thumbnail`) { await route.fulfill({ body: picture, contentType: 'image/jpeg' }); return 'handled' }
    if (path === '/photos/shop') return { data: photos.filter(row => row.shop_visible).map(row => ({ reference_type: 'equipment_type', reference_id: type, id: row.id, width: 800, height: 600 })) }
    if (path === '/photos' && url.searchParams.get('reference_id') === type) return { data: photos }
    if (path === `/photos/${photo}/shop` || path === `/photos/${photo}` && method !== 'GET') { photos = photos.map(row => ({ ...row, ...body })); return { data: photos[0] } }
    return undefined
  })
  await page.goto(path)
  return { calls, reads, posts: () => calls.filter(call => !/refresh|presence/.test(call.path)) }
}

test('Liste: offene Bestellungen zuerst, Filter und Seitenleiste', async ({ page }) => {
  const { reads } = await webshop(page, '/webshop')
  await expect(page.getByRole('row', { name: /WS-2027-0001/ })).toContainText('476,00 €')
  await expect(page.getByRole('row', { name: /WS-2027-0002/ })).toHaveCount(0)
  expect(reads.find(url => url.pathname.endsWith('/shop/orders'))!.searchParams.get('status')).toBe('open')
  await page.getByLabel('Stand').selectOption('rejected')
  await expect(page.getByRole('row', { name: /WS-2027-0002/ })).toContainText('Preis offen')
  await expect(page).toHaveURL(/stand=rejected/)
  await page.goBack()
  await page.getByRole('link', { name: /WS-2027-0001/ }).click()
  await expect(page.getByRole('heading', { name: /Anfrage WS-2027-0001/ })).toBeVisible()
})

test('nur Administratoren und Manager; ohne Modul kein Menüpunkt', async ({ page }) => {
  await webshop(page, '/webshop', { role: 'user' })
  await expect(page.getByText(/Den Webshop/)).toBeVisible()
  await expect(page.getByRole('row')).toHaveCount(0)
  await page.unrouteAll()
  await webshop(page, '/', { modules: ['warehouse', 'projects'] })
  await expect(page.getByRole('link', { name: 'Projekte' }).first()).toBeVisible()
  await expect(page.getByRole('link', { name: 'Webshop' })).toHaveCount(0)
})

test('Angebot erstellen: der Kunde wird vorgeschlagen, aber nicht von selbst gewählt', async ({ page }) => {
  const { posts } = await webshop(page, `/webshop/bestellungen/${first}`)
  await expect(page.getByText('alles frei')).toBeVisible()
  await expect(page.getByText('Halle 3, 54321 Festdorf')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Angebot erstellen' })).toBeDisabled()
  await page.getByRole('radio', { name: /Festverein e\. V\./ }).check()
  await page.getByRole('button', { name: 'Angebot erstellen' }).click()
  await expect(page.getByRole('link', { name: 'Angebot AN-2027-0005 öffnen' })).toHaveAttribute('href', `/quotes/${quoteId}`)
  expect(posts()).toEqual([{ path: `POST /shop/orders/${first}/accept`, body: { action: 'quote', customer_id: customer, message: '' } }])
  await expect(page.getByRole('button', { name: 'Angebot erstellen' })).toHaveCount(0)
  await page.getByLabel(/Nachricht zur Bestätigung/).fill('Bis bald!')
  await page.getByRole('button', { name: 'Direkt bestätigen' }).click()
  await expect(page.getByRole('link', { name: 'Projekt öffnen' })).toHaveAttribute('href', `/projects/${projectId}`)
  expect(posts()[1].body).toEqual({ action: 'confirm', message: 'Bis bald!' })
  await expect(page.getByRole('button', { name: 'Ablehnen' })).toHaveCount(0)
})

test('Fehlmenge wird genannt; trotzdem bestätigen geht nur ausdrücklich', async ({ page }) => {
  const { posts } = await webshop(page, `/webshop/bestellungen/${first}`, {
    order: detail({ stock: [{ quantity: 4, available: 3, missing: [{ name: 'Movinghead Spot 250', unit: 'Stück', quantity: 1 }], gone: false }], matches: [] }),
    accept: (body, tries) => tries === 1 ? { status: 409, error: { code: 'SHOP_SHORTAGE', message: 'Nicht alles ist im gewünschten Zeitraum frei.' }, details: [{ name: 'Movinghead Spot 250', missing: 1 }] }
      : { data: { order: detail({ status: 'confirmed', customer_id: customer, quote_id: quoteId, quote_number: 'AN-2027-0005', project_id: projectId }), shortages: [{ name: 'Movinghead Spot 250', missing: 1, message: 'Im Zeitraum sind nur 3 frei.' }] } },
  })
  await expect(page.getByText('3 von 4')).toBeVisible()
  await page.getByRole('radio', { name: /Neuen Kunden anlegen/ }).check()
  await page.getByRole('button', { name: 'Direkt bestätigen' }).click()
  const alert = page.getByRole('alert').filter({ hasText: 'Im gewünschten Zeitraum fehlt:' })
  await expect(alert).toContainText('1 × Movinghead Spot 250')
  await alert.getByRole('button', { name: 'Trotzdem bestätigen' }).click()
  await expect(page.getByRole('alert')).toContainText('Im Zeitraum sind nur 3 frei.')
  expect(posts().map(call => call.body)).toEqual([{ action: 'confirm', new_customer: true, message: '' }, { action: 'confirm', allow_shortage: true, new_customer: true, message: '' }])
})

test('ohne Preis bleibt nur das Angebot; ein anderer Kunde lässt sich suchen', async ({ page }) => {
  const { posts } = await webshop(page, `/webshop/bestellungen/${first}`, { order: detail({ items: [{ ...items[0], unit_price_net: null }], total_net: 0, total_vat: 0, total_gross: 0 }) })
  await page.getByRole('radio', { name: /Anderer Kunde/ }).check()
  await page.getByRole('combobox', { name: 'Kunde' }).fill('Anderer')
  await page.getByRole('option', { name: /Anderer Kunde GmbH/ }).click()
  await expect(page.getByRole('button', { name: 'Direkt bestätigen' })).toBeDisabled()
  await page.getByRole('button', { name: 'Angebot erstellen' }).click()
  await expect(page.getByRole('link', { name: /AN-2027-0005/ })).toBeVisible()
  expect(posts()[0].body).toMatchObject({ customer_id: uid(21) })
})

test('Ablehnen mit Nachricht und interne Notiz', async ({ page }) => {
  const { posts } = await webshop(page, `/webshop/bestellungen/${first}`, { order: detail({ quote_id: quoteId, quote_number: 'AN-2027-0005', status: 'quoted', customer_id: customer }) })
  await page.getByLabel('Nur für Ihre Firma sichtbar').fill('Hat angerufen.')
  await page.getByRole('button', { name: 'Notiz speichern' }).click()
  await expect(page.getByRole('button', { name: 'Notiz speichern' })).toBeDisabled()
  await page.getByRole('button', { name: 'Ablehnen' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel(/Nachricht an den Kunden/).fill('Leider ausgebucht.')
  await dialog.getByRole('button', { name: 'Ablehnen' }).click()
  await expect(page.getByText('Leider ausgebucht.')).toBeVisible()
  await expect(page.getByText(/noch das Angebot AN-2027-0005/)).toBeVisible()
  expect(posts().map(call => call.body)).toEqual([{ note: 'Hat angerufen.' }, { message: 'Leider ausgebucht.' }])
})

test('Übersicht: einzeln und gesammelt in den Shop stellen, Text und Fotos pflegen', async ({ page }) => {
  const { posts } = await webshop(page, '/webshop/angebot')
  const row = (name: string) => page.getByRole('listitem').filter({ hasText: name })
  await expect(row('Movinghead')).toContainText('Gerätetyp · Licht · 50,00 € netto am Tag')
  await expect(row('Movinghead')).toContainText('kein Foto · mit Text')
  await page.getByRole('switch', { name: 'Nebelmaschine im Shop zeigen' }).click()
  await expect(page.getByRole('switch', { name: 'Nebelmaschine im Shop zeigen' })).toBeChecked()
  await expect(page.getByRole('switch', { name: 'Nebelmaschine im Shop zeigen' })).toBeEnabled()
  await page.getByLabel('Alle auf dieser Seite').check()
  await page.getByRole('button', { name: 'Aus dem Shop nehmen' }).click()
  await expect(page.getByRole('switch', { checked: true })).toHaveCount(0)
  expect(posts().map(call => call.body)).toEqual([
    { items: [{ kind: 'device', id: device }], visible: true },
    { items: [{ kind: 'type', id: type }, { kind: 'device', id: device }, { kind: 'set', id: set }], visible: false },
  ])
  await page.getByRole('button', { name: 'Text und Fotos von Movinghead Spot 250' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('checkbox', { name: 'Im Webshop' }).click()
  await expect(dialog.getByRole('checkbox', { name: 'Im Webshop' })).toBeChecked()
  await expect(dialog.getByRole('checkbox', { name: 'Im Webshop' })).toBeEnabled()
  await dialog.getByLabel('Text für den Webshop').fill('Neuer Text')
  await dialog.getByRole('button', { name: 'Text speichern' }).click()
  await expect(row('Movinghead')).toContainText('1 Foto · mit Text')
  expect(posts().at(-1)!.body).toEqual({ items: [{ kind: 'type', id: type }], description: 'Neuer Text' })
  await page.getByRole('button', { name: 'Text und Fotos von Partyset klein' }).click()
  await expect(page.getByRole('dialog')).toContainText('Ein Set zeigt die freigegebenen Fotos seiner Gerätetypen.')
  await page.keyboard.press('Escape')
  await page.getByLabel('Art', { exact: true }).selectOption('set')
  await expect(row('Movinghead')).toHaveCount(0)
})

test('Einstellungen: Hindernis, unpassende Angaben, speichern', async ({ page }) => {
  const { posts } = await webshop(page, '/webshop/einstellungen', { setup: setup({ obstacle: 'Bitte zuerst Firmenname und Anschrift hinterlegen.' }) })
  await expect(page.getByRole('checkbox', { name: /Der Shop ist für alle geöffnet/ })).toBeDisabled()
  await expect(page.getByRole('link', { name: 'Zu den Firmendaten' })).toHaveAttribute('href', '/settings/company')
  await page.unrouteAll()
  const open = await webshop(page, '/webshop/einstellungen')
  await expect(page.getByText(/^http:\/\/localhost:\d+\/shop$/)).toBeVisible()
  await page.getByRole('checkbox', { name: /Der Shop ist für alle geöffnet/ }).check()
  await page.getByRole('radio', { name: /Zahlungspflichtige Bestellung/ }).check()
  await page.getByRole('checkbox', { name: /Preise zeigen/ }).uncheck()
  await expect(page.getByRole('alert')).toContainText('Verbindliche Bestellungen brauchen sichtbare Preise.')
  await expect(page.getByRole('button', { name: 'Speichern' })).toBeDisabled()
  await page.getByRole('checkbox', { name: /Preise zeigen/ }).check()
  await page.getByLabel('Mindestvorlauf in Stunden').fill('48')
  await page.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(open.posts()[0].body).toEqual({ enabled: true, mode: 'order', show_prices: true, pickup: true, delivery: false, greeting: '', terms: '', lead_hours: 48, max_days: 90, retention_days: 180, delivery_pricing: pricing })
  expect(posts()).toEqual([])
  await page.unrouteAll()
  await webshop(page, '/webshop/einstellungen', { role: 'manager' })
  await expect(page.getByText('Die Einstellungen kann nur ein Administrator ändern.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Speichern' })).toHaveCount(0)
})

test('Lieferkosten: Postleitzahlen, Entfernung und Pauschale einstellen', async ({ page }) => {
  const { posts } = await webshop(page, '/webshop/einstellungen', { setup: setup({ delivery_pricing: { ...pricing, flat_net: 2500 } }) })
  const save = page.getByRole('button', { name: 'Speichern' }), alert = page.getByRole('alert')
  await page.getByRole('checkbox', { name: /Lieferung anbieten/ }).check()
  await page.getByRole('radio', { name: /Pauschale/ }).check()
  await expect(page.getByLabel('Preis je Lieferung netto (€)')).toHaveValue('25,00')
  await page.getByRole('radio', { name: /Nach Postleitzahl/ }).check()
  await expect(save).toBeDisabled()
  const zone = (n: number) => page.getByRole('group', { name: `Liefergebiet ${n}`, exact: true })
  await zone(1).getByLabel('Postleitzahlen').fill('90, 91')
  await zone(1).getByLabel('Preis netto (€)').fill('30')
  await page.getByRole('button', { name: 'Gebiet hinzufügen' }).click()
  await zone(2).getByLabel('Postleitzahlen').fill('91')
  await zone(2).getByLabel('Preis netto (€)').fill('45,50')
  await expect(alert).toContainText('Die Postleitzahl 91 steht mehrmals da.')
  await zone(2).getByLabel('Postleitzahlen').fill('92 93')
  await page.getByLabel(/Kostenlos ab Warenwert/).fill('500')
  await save.click()
  await expect(page.getByText('Gespeichert', { exact: true })).toBeVisible()
  expect(posts()[0].body.delivery_pricing).toEqual({ ...pricing, mode: 'zones', flat_net: 2500, free_from_net: 50000, zones: [{ prefixes: ['90', '91'], net: 3000 }, { prefixes: ['92', '93'], net: 4550 }] })
  await page.getByRole('radio', { name: /Nach Entfernung/ }).check()
  await expect(page.getByRole('link', { name: 'Zur Routenplanung' })).toHaveAttribute('href', '/settings/route-planning')
  await page.getByLabel('Höchstens so weit (km)').fill('80')
  await expect(alert).toContainText('Bitte einen Grundpreis oder einen Preis je Kilometer angeben.')
  await page.getByLabel('Preis je Kilometer netto (€)').fill('0,90')
  await save.click()
  await expect.poll(() => posts().length).toBe(2)
  expect(posts()[1].body.delivery_pricing).toMatchObject({ mode: 'distance', per_km_net: 90, max_km: 80, flat_net: 2500 })
})

test('Bestellung mit Lieferpreis und ohne', async ({ page }) => {
  await webshop(page, `/webshop/bestellungen/${first}`, { order: detail({ delivery_net: 5780, delivery_km: 42 }) })
  await expect(page.getByRole('row', { name: /Lieferung/ })).toContainText('42 km einfache Strecke157,80 €')
  await page.unrouteAll()
  await webshop(page, `/webshop/bestellungen/${first}`)
  await expect(page.getByText('Die Lieferkosten sind noch offen.')).toBeVisible()
})

test('Handy: Firmenseiten passen auf 375 Pixel', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 760 })
  await webshop(page, '/webshop')
  for (const [path, text] of [['/webshop', /WS-2027-0001/], [`/webshop/bestellungen/${first}`, /Annehmen oder ablehnen/], ['/webshop/angebot', /Nebelmaschine/], ['/webshop/einstellungen', /Shop öffnen/]] as const) {
    await page.goto(path)
    await expect(page.getByText(text).first()).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth), path).toBe(0)
  }
})
