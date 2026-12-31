import { test, expect } from '@playwright/test'
import { actor, driver, equipment, fixture, last, now, packItem, project, tenant, tourId, tourRow, truck, van, type Row } from './transport.fixture'

const kim = (account: string | null, extra: Row = {}): Row => ({ id: driver, tenant_id: tenant, first_name: 'Kim', last_name: 'Fahrt', role: 'driver', is_active: true, user_id: account, ...extra })
const own = (extra: Row = {}) => tourRow(tourId, { vehicle_id: van, project_id: project, driver_id: driver, driver_user_id: actor, pickup_address: 'Lager Nord', delivery_address: 'Festplatz 1', ...extra })

test('driver runs the own tour on a phone from the list to the signature', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  const state = await fixture(page, { role: 'user', crew: [kim(actor)], tours: [own(), tourRow(truck, { delivery_address: 'Fremde Halle' })] })
  await page.goto('/transport')
  await expect(page.getByRole('tab', { name: 'Meine Touren' })).toHaveAttribute('aria-selected', 'true')
  const cards = page.getByRole('list', { name: 'Meine Touren' })
  await expect(cards.getByRole('listitem')).toHaveCount(1)
  await expect(cards).toContainText('Festplatz 1')
  await expect(cards).toContainText('Sprinter')
  await expect(page.getByText('Fremde Halle')).toHaveCount(0)
  expect(state.queries.some(query => query.includes('driver=me') && query.includes('status=open'))).toBe(true)
  const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
  expect(await fits()).toBe(true)
  const open = cards.getByRole('link', { name: /^Anlieferung am .* öffnen$/ })
  expect((await open.boundingBox())!.height).toBeGreaterThanOrEqual(44)
  if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/meine-touren-390.png`, fullPage: true })
  await open.click()

  for (const name of ['Tour stornieren', 'Bearbeiten', 'Packliste übernehmen', 'Kosten hinzufügen', 'Tour neu speichern']) await expect(page.getByRole('button', { name })).toHaveCount(0)
  await expect(page.getByLabel('Gerät hinzufügen')).toHaveCount(0)
  await page.getByRole('button', { name: 'Beladung starten' }).click()
  await expect(page.getByLabel('Kilometerstand bei Abfahrt')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Zurück in die Planung' })).toHaveCount(0)
  expect(await fits()).toBe(true)
  if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/tour-fahrer-390.png`, fullPage: true })
  await page.getByLabel('Kilometerstand bei Abfahrt').fill('5210')
  await page.getByRole('button', { name: 'Abfahrt bestätigen' }).click()
  await page.getByLabel('Neue Notiz').fill('Stau auf der Autobahn')
  await page.getByRole('button', { name: 'Notiz speichern' }).click()
  await expect(page.getByRole('list', { name: 'Protokolleinträge' })).toContainText('Stau auf der Autobahn')

  await page.getByLabel('Kilometerstand bei Ankunft').fill('5250')
  await page.getByRole('button', { name: 'Geliefert mit Unterschrift' }).click()
  const dialog = page.getByRole('dialog', { name: 'Liefernachweis' })
  await dialog.getByLabel('Name des Empfängers *').fill('Kim Kunde')
  const pad = dialog.locator('canvas')
  await pad.scrollIntoViewIfNeeded()
  const box = (await pad.boundingBox())!
  // Das Zeichenfeld liegt ganz im Bild und wird nicht verzerrt.
  expect(box.x).toBeGreaterThanOrEqual(0)
  expect(box.x + box.width).toBeLessThanOrEqual(390)
  const ratio = await pad.evaluate((canvas: HTMLCanvasElement) => canvas.width / canvas.height)
  expect(Math.abs(box.width / box.height - ratio)).toBeLessThan(0.1)
  await page.mouse.move(box.x + 30, box.y + 60)
  await page.mouse.down()
  await page.mouse.move(box.x + 200, box.y + 110, { steps: 6 })
  await page.mouse.up()
  if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/unterschrift-390.png` })
  await dialog.getByRole('button', { name: /^Unterschrift best/ }).click()
  await dialog.getByRole('button', { name: 'Liefernachweis speichern' }).click()
  await expect(dialog).toHaveCount(0)
  expect(last(state)).toMatchObject({ path: `/api/v1/transport-orders/${tourId}/delivery-proof`, body: { recipient_name: 'Kim Kunde', km_end: 5250 } })
  await page.getByRole('button', { name: 'Tour abschließen' }).click()
  await expect(page.getByRole('button', { name: 'Tour abschließen' })).toHaveCount(0)

  await page.goto('/transport')
  await expect(page.getByText(/ist Ihnen keine Tour zugeordnet/)).toBeVisible()
  await page.getByLabel('Anzeigen').selectOption('completed')
  await expect(cards.getByRole('listitem')).toHaveCount(1)
})

test('driver only reads tours of others and learns why the own one is missing', async ({ page }) => {
  await fixture(page, { role: 'user', crew: [kim(actor)], tours: [own({ driver_user_id: null })] })
  await page.goto('/transport?tab=tours')
  await page.getByRole('link', { name: 'Anlieferung' }).click()
  await expect(page.getByText('Bitte die Disposition, die Tour einmal neu zu speichern.')).toBeVisible()
  for (const name of ['Beladung starten', 'Notiz speichern', 'Bearbeiten', 'Tour neu speichern']) await expect(page.getByRole('button', { name })).toHaveCount(0)
})

test('viewer gets no list of own tours', async ({ page }) => {
  await fixture(page, { role: 'viewer', crew: [kim(actor)], tours: [own()] })
  await page.goto('/transport?tab=mine')
  await expect(page.getByRole('tab', { name: 'Touren', exact: true })).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByRole('tab', { name: 'Meine Touren' })).toHaveCount(0)
  await page.goto(`/transport/tours/${tourId}`)
  await expect(page.getByRole('region', { name: 'Tourverlauf' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Beladung starten' })).toHaveCount(0)
})

test('planner sees a changed account and saves the tour again without losing data', async ({ page }) => {
  const state = await fixture(page, { crew: [kim(actor)], tours: [own({ driver_user_id: null, notes: 'Hebebühne' })] })
  await page.goto(`/transport/tours/${tourId}`)
  await expect(page.getByText(/Das Benutzerkonto von Kim Fahrt wurde in der Crew geändert/)).toBeVisible()
  await page.getByRole('button', { name: 'Tour neu speichern' }).click()
  await expect(page.getByRole('button', { name: 'Tour neu speichern' })).toHaveCount(0)
  expect(last(state)).toMatchObject({ method: 'PUT', body: { project_id: project, vehicle_id: van, driver_id: driver, pickup_address: 'Lager Nord', delivery_address: 'Festplatz 1', notes: 'Hebebühne' } })
  expect(last(state).body).not.toHaveProperty('driver_user_id')
  expect(state.tours[0].driver_user_id).toBe(actor)

  state.crew = [kim(null)]
  Object.assign(state.tours[0], { status: 'in_transit' })
  await page.reload()
  await expect(page.getByText(/wurde nach der Abfahrt geändert/)).toBeVisible()
  await expect(page.getByRole('button', { name: 'Tour neu speichern' })).toHaveCount(0)
  Object.assign(state.tours[0], { status: 'planned', driver_user_id: null })
  await page.reload()
  await expect(page.getByText(/Kim Fahrt hat kein Benutzerkonto/)).toBeVisible()
})

test('packing list deducts what other tours of the project already carry', async ({ page }) => {
  const state = await fixture(page, { tours: [tourRow(tourId, { vehicle_id: van, project_id: project })] })
  const list = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
  state.equipment = [
    { id: equipment, tenant_id: tenant, name: 'Subwoofer', status: 'available', condition: 'good', weight_grams: 60500, width_mm: 1000, height_mm: 500, depth_mm: 1000, updated_at: now },
    { id: van, tenant_id: tenant, name: 'Kabelkiste', status: 'available', condition: 'good', weight_grams: 1000, width_mm: 100, height_mm: 100, depth_mm: 100, updated_at: now },
  ]
  state.packlists = [{ id: list, items: [packItem(list, equipment, 5), packItem(list, van, 2)] }]
  state.elsewhere = { [equipment]: 3, [van]: 2 }
  await page.goto(`/transport/tours/${tourId}`)
  await page.getByRole('button', { name: 'Packliste übernehmen' }).click()
  const result = page.getByRole('status', { name: 'Ergebnis der Übernahme' })
  await expect(result).toContainText('1 Position übernommen, 1 Position vollständig auf anderen Touren.')
  await expect(result).toContainText('Subwoofer: Packliste 5, andere Touren 3, hier noch 2')
  await expect(result).toContainText('Kabelkiste: Packliste 2, andere Touren 2, hier noch 0')
  await expect(page.getByRole('list', { name: 'Geladene Geräte' })).toContainText('2 × Subwoofer')
  await expect(page.getByRole('list', { name: 'Geladene Geräte' }).locator('> li')).toHaveCount(1)

  // Die Restmenge gilt nicht als Abweichung, eine neue Menge auf der anderen Tour schon.
  await page.getByRole('button', { name: 'Packliste übernehmen' }).click()
  await expect(result).toContainText('0 Positionen übernommen, 1 Position bereits geladen')
  await expect(result).not.toContainText('Menge weicht')
  state.elsewhere = { [equipment]: 4 }
  await page.getByRole('button', { name: 'Packliste übernehmen' }).click()
  await expect(result).toContainText('Subwoofer: geladen 2, Packliste 5, andere Touren 4')
})
