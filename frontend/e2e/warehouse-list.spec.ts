import { expect, test, type Page } from '@playwright/test'
import { actor, equipment, now, type Row } from './core.fixture'
import { a1, category, main, n1, north, serveWarehouse, tape, type World } from './warehouse.fixture'

const row = (page: Page, name: string) => page.getByRole('row', { name: new RegExp(name) })

test('zeigt alle Artikel mit Plätzen, Mengen, Mindestbestand und Status', async ({ page }) => {
  await serveWarehouse(page)
  await page.goto('/warehouse')
  await expect(row(page, 'LED Scheinwerfer')).toContainText('Hauptlager A-01 (6), Außenlager Nord N-01 (3)')
  await expect(row(page, 'LED Scheinwerfer')).toContainText('In Ordnung')
  await expect(row(page, 'Gaffa schwarz')).toContainText('Verbrauch, Rolle')
  await expect(row(page, 'Gaffa schwarz')).toContainText('Unter Mindestbestand')
  await expect(row(page, 'Kabelbinder')).toContainText('Leer')
  await expect(page.getByText('1–3 von 3 Artikeln')).toBeVisible()
  const tabs = page.getByRole('navigation', { name: 'Lager-Bereiche' }).getByRole('link')
  await expect(tabs).toHaveText(['Bestand', 'Lagerorte', 'Transfers', 'Wareneingang & Sperren', 'Reinigung', 'Inventur', 'Flightcases'])
  await expect(tabs.first()).toHaveAttribute('aria-current', 'page')
})

test('zwei Filter kurz nacheinander gelten beide', async ({ page }) => {
  await serveWarehouse(page)
  await page.goto('/warehouse')
  await expect(row(page, 'LED Scheinwerfer')).toBeVisible()
  await expect(page.getByLabel('Lager', { exact: true }).locator('option')).toHaveCount(3)
  await expect(page.getByLabel('Kategorie').locator(`option[value="${category}"]`)).toHaveCount(1)
  const selects = [await page.getByLabel('Lager', { exact: true }).elementHandle(), await page.getByLabel('Kategorie').elementHandle()]
  await page.evaluate(([first, second, north, category]) => {
    for (const [element, value] of [[first, north], [second, category]] as [HTMLSelectElement, string][]) {
      element.value = value
      element.dispatchEvent(new Event('change', { bubbles: true }))
    }
  }, [selects[0], selects[1], north, category] as const)
  await expect(page).toHaveURL(new RegExp(`warehouse=${north}`))
  await expect(page).toHaveURL(new RegExp(`category=${category}`))
})

test('Suche, Filter und Sortierung gehen an den Server und stehen in der Adresse', async ({ page }) => {
  const { world } = await serveWarehouse(page)
  await page.goto('/warehouse')
  await page.getByLabel('Artikel suchen').fill('gaffa')
  await expect(row(page, 'LED Scheinwerfer')).toHaveCount(0)
  await page.getByLabel('Lager', { exact: true }).selectOption(north)
  await expect(page.getByLabel('Lagerplatz').locator('option')).toHaveText(['Alle Plätze', 'N-01', 'N-02'])
  await page.getByLabel('Lagerplatz').selectOption(n1)
  await page.getByLabel('Kategorie').selectOption(category)
  await page.getByLabel('Nur unter Mindestbestand').click()
  await expect(page.getByLabel('Nur unter Mindestbestand')).toBeChecked()
  await page.getByLabel('Nur Verbrauchsmaterial').click()
  await expect(page.getByLabel('Nur Verbrauchsmaterial')).toBeChecked()
  await page.getByRole('button', { name: 'Im Lager' }).click()
  await page.getByRole('button', { name: 'Im Lager' }).click()
  await expect(page.getByRole('columnheader', { name: 'Im Lager' })).toHaveAttribute('aria-sort', 'descending')
  await expect.poll(() => Object.fromEntries(world.lists.at(-1)!)).toEqual({ search: 'gaffa', warehouse_id: north, location_id: n1, category_id: category, low: 'true', kind: 'consumable', sort: 'in_stock', dir: 'desc', page: '1', per_page: '25' })
  await page.reload()
  await expect(page.getByLabel('Artikel suchen')).toHaveValue('gaffa')
  await expect(page.getByLabel('Lagerplatz')).toHaveValue(n1)
  await page.getByRole('button', { name: 'Filter zurücksetzen' }).click()
  await expect(page.getByLabel('Artikel suchen')).toHaveValue('')
  await expect(row(page, 'LED Scheinwerfer')).toBeVisible()
})

test('blättert durch viele Artikel', async ({ page }) => {
  const { world } = await serveWarehouse(page, { handler: () => ({ path, query }, reply) => path === '/api/v1/equipment/stock-list'
    ? (reply.page([{ ...({} as Row), equipment_id: tape, name: `Seite ${query.get('page')}`, sku: '', barcode: '', kind: 'device', unit: 'Stück', category_id: null, category_name: '', in_stock: 1, issued: 0, blocked: 0, in_transit: 0, minimum_stock: 0, status: 'ok', in_selection: null, unassigned: 1, places: null, warehouse_minimums: null }], 60)) : undefined })
  void world
  await page.goto('/warehouse')
  await expect(page.getByText('1–25 von 60 Artikeln')).toBeVisible()
  await page.getByRole('button', { name: 'Nächste Seite' }).click()
  await expect(row(page, 'Seite 2')).toContainText('Ohne Platz (1)')
  await page.getByRole('button', { name: 'Nächste Seite' }).click()
  await expect(page.getByText('51–60 von 60 Artikeln')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Nächste Seite' })).toBeDisabled()
})

test('klappt Plätze und Bewegungen mit der Tastatur auf', async ({ page }) => {
  await serveWarehouse(page)
  await page.goto('/warehouse')
  const toggle = page.getByRole('button', { name: /^LED Scheinwerfer LED-01/ })
  await toggle.focus(); await page.keyboard.press('Enter')
  await expect(toggle).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByRole('region', { name: 'Lagerplätze von LED Scheinwerfer' }).getByRole('row', { name: 'Hauptlager A-01 5 1' })).toBeVisible()
  const history = page.getByRole('region', { name: 'Bewegungen von LED Scheinwerfer' })
  await expect(history.getByRole('listitem')).toHaveCount(3)
  await expect(history.getByRole('listitem').first()).toContainText('Ausgabe · 2')
  await expect(history.getByRole('listitem').first()).toContainText('Alex Beispiel')
  await expect(history.getByRole('listitem').nth(1)).toContainText('Hauptlager A-01 → Außenlager Nord N-01 · Nachschub')
  await page.keyboard.press('Enter')
  await expect(history).toHaveCount(0)
})

function moving(mode: '' | 'lost' = '') {
  let sent = 0
  return (world: World) => ({ method, path, body }: { method: string; path: string; body: Row | null }, reply: { ok: (data: unknown) => Promise<void>; route: { abort: () => Promise<void> } }) => {
    if (method !== 'POST' || !path.endsWith('/location-commands') || !body) return undefined
    sent++
    const before = structuredClone(world.stock), amount = Number(body.quantity)
    if (mode === 'lost' && sent === 1) return reply.route.abort()
    world.stock = { ...before, stock_revision: Number(before.stock_revision) + 1, locations: (before.locations as Row[]).map(place => ({ ...place, quantity_available: Number(place.quantity_available) + (place.location_id === body.to_location_id ? amount : 0) - (place.location_id === body.from_location_id ? amount : 0) })) }
    return reply.ok({ ...body, equipment_id: equipment, actor_id: actor, accepted_at: now, before, after: world.stock })
  }
}
async function move(page: Page) {
  await page.getByRole('button', { name: 'LED Scheinwerfer umlagern' }).click()
  const dialog = page.getByRole('dialog', { name: 'LED Scheinwerfer umlagern' })
  await expect(dialog.getByLabel('Von')).toHaveValue(a1)
  await dialog.getByLabel('Nach').selectOption(n1)
  await dialog.getByLabel('Menge').fill('2')
  await dialog.getByLabel('Grund').fill('Nachschub')
  await dialog.getByRole('button', { name: 'Umlagern', exact: true }).click()
  return dialog
}

test('lagert über den Dialog um und prüft die Eingaben', async ({ page }) => {
  const { writes, world } = await serveWarehouse(page, { handler: moving() })
  await page.goto('/warehouse')
  await page.getByRole('button', { name: 'LED Scheinwerfer umlagern' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel('Nach').locator('option')).toHaveText(['Bitte wählen', 'Ohne Platz', 'Außenlager Nord N-01', 'Außenlager Nord N-02 (deaktiviert)'])
  await dialog.getByRole('button', { name: 'Umlagern', exact: true }).click()
  await expect(dialog.getByRole('alert')).toContainText('wohin umgelagert')
  await dialog.getByLabel('Nach').selectOption(n1)
  await dialog.getByLabel('Menge').fill('9')
  await dialog.getByRole('button', { name: 'Umlagern', exact: true }).click()
  await expect(dialog.getByRole('alert')).toContainText('liegen nur 5 Stück')
  await dialog.getByRole('button', { name: 'Schließen', exact: true }).click()
  const lists = world.lists.length
  const again = await move(page)
  await expect(again.getByRole('status')).toContainText('Umlagerung bestätigt')
  await expect(again.getByText('Höchstens 3')).toBeVisible()
  expect(writes).toHaveLength(1)
  expect(writes[0].body).toMatchObject({ action: 'move_stock', from_location_id: a1, to_location_id: n1, quantity: 2, stock_class: 'available', reason: 'Nachschub' })
  await expect.poll(() => world.lists.length).toBeGreaterThan(lists)
})

test('sendet eine unbestätigte Umlagerung unverändert erneut', async ({ page }) => {
  const { writes } = await serveWarehouse(page, { handler: moving('lost') })
  await page.goto('/warehouse')
  const dialog = await move(page)
  await expect(dialog.getByRole('button', { name: 'Umlagerung erneut senden' })).toBeEnabled()
  await page.reload()
  await page.getByRole('button', { name: 'LED Scheinwerfer umlagern' }).click()
  await page.getByRole('button', { name: 'Umlagerung erneut senden' }).click()
  await expect(page.getByRole('dialog').getByRole('status')).toContainText('Umlagerung bestätigt')
  expect(writes).toHaveLength(2)
  expect(writes[1].body).toEqual(writes[0].body)
})

test('legt einen Mindestbestand für ein Lager fest', async ({ page }) => {
  const { writes } = await serveWarehouse(page, { handler: () => ({ method, path }, reply) => method === 'PUT' && path.includes('/warehouse-minimums/') ? reply.route.fulfill({ status: 204 }) : undefined })
  await page.goto('/warehouse')
  await page.getByRole('button', { name: /^Gaffa schwarz GAF-50/ }).click()
  await expect(page.getByText('Außenlager Nord: 0 von mindestens 2')).toBeVisible()
  await page.getByRole('button', { name: 'Mindestbestand je Lager' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Hauptlager').fill('viel')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog.getByRole('alert')).toContainText('ganze Zahl')
  await dialog.getByLabel('Hauptlager').fill('5')
  await dialog.getByLabel('Außenlager Nord').fill('')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes.map(write => [write.path, write.body])).toEqual([
    [`/api/v1/equipment/${tape}/warehouse-minimums/${main}`, { minimum_stock: 5 }], [`/api/v1/equipment/${tape}/warehouse-minimums/${north}`, { minimum_stock: 0 }],
  ])
})

test('Ansichtsrolle sieht den Bestand ohne Buchungsknöpfe', async ({ page }) => {
  await serveWarehouse(page, { role: 'viewer' })
  await page.goto('/warehouse')
  await expect(row(page, 'LED Scheinwerfer')).toBeVisible()
  await expect(page.getByRole('button', { name: /umlagern/ })).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Wareneingang buchen' })).toHaveCount(0)
})

test('Übersicht und Menü warnen vor Artikeln unter dem Mindestbestand', async ({ page }) => {
  const { world } = await serveWarehouse(page)
  await page.goto('/')
  await expect(page.locator('.sidebar a[href="/warehouse"] .sidebar__badge--count')).toHaveText('2')
  const row = page.locator('.widget-list__item').filter({ hasText: 'Gaffa schwarz' })
  await expect(row).toContainText('4 von 10 Rolle')
  await expect(row.getByRole('link', { name: 'Wareneingang buchen' })).toHaveAttribute('href', /\/warehouse\/bookings\?equipment=/)
  await page.getByRole('link', { name: 'Alle 2 zeigen' }).click()
  await expect(page).toHaveURL(/\/warehouse\?low=1$/)
  await expect(page.getByRole('button', { name: /^LED Scheinwerfer/ })).toHaveCount(0)
  expect(world.lists.some(query => query.get('low') === 'true')).toBe(true)
})

test('erfindet bei einem Ladefehler keinen Bestand und bietet erneutes Laden an', async ({ page }) => {
  let broken = true
  await serveWarehouse(page, { handler: () => ({ path }, reply) => path === '/api/v1/equipment/stock-list' && broken ? reply.fail(400, 'Die Filterangaben sind ungültig. Bitte die Filter zurücksetzen.') : undefined })
  await page.goto('/warehouse')
  await expect(page.getByText('Bestand konnte nicht geladen werden')).toBeVisible({ timeout: 15_000 })
  await expect(page.getByRole('table')).toHaveCount(0)
  broken = false
  await page.getByRole('button', { name: 'Erneut versuchen' }).click()
  await expect(row(page, 'LED Scheinwerfer')).toBeVisible()
})

test('ist am Telefon ohne seitliches Schieben bedienbar', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  const { world } = await serveWarehouse(page)
  await page.goto('/warehouse')
  await expect(page.getByRole('button', { name: /^Gaffa schwarz GAF-50/ })).toBeVisible()
  await page.getByRole('button', { name: /^Gaffa schwarz GAF-50/ }).click()
  await expect(page.getByRole('region', { name: 'Bewegungen von Gaffa schwarz' }).getByRole('listitem').first()).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
  await page.getByLabel('Sortieren nach').selectOption('status')
  await expect.poll(() => world.lists.at(-1)!.get('sort')).toBe('status')
})
