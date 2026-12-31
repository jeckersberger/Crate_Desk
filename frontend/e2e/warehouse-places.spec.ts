import { expect, test } from '@playwright/test'
import { a1, main, n1, north, rack, serveWarehouse, zone, type World } from './warehouse.fixture'
import type { Handler } from './core.fixture'

/** Nimmt jede Änderung an und hält die Listen aktuell. */
const accepting = (world: World): Handler => ({ method, path, body }, reply) => {
  if (method === 'GET' || !body) return undefined
  const [, , , kind, id] = path.split('/')
  const list = kind === 'warehouses' ? world.warehouses : kind === 'zones' ? world.zones : kind === 'racks' ? world.racks : world.places
  if (id) {
    const index = list.findIndex(row => (row.id ?? row.location_id) === id)
    list[index] = { ...list[index], ...body }
    return reply.ok(list[index])
  }
  const created = { id: 'ab111111-1111-4111-8111-111111111111', code: '', address: '', contact_name: '', contact_phone: '', contact_email: '', capacity_description: '', is_active: true, ...body }
  if (kind !== 'locations') list.push(created)
  return reply.ok(created, 201)
}

test('zeigt Hauptlager und Außenlager als Baum mit Kontakt', async ({ page }) => {
  await serveWarehouse(page)
  await page.goto('/warehouse/places')
  const first = page.getByRole('region', { name: 'Hauptlager' }), second = page.getByRole('region', { name: 'Außenlager Nord' })
  await expect(first.getByText('Lichttechnik')).toBeVisible()
  await expect(first.getByText('Regal A', { exact: true })).toBeVisible()
  await expect(first.getByRole('link', { name: 'Bestand auf A-01 zeigen' })).toHaveAttribute('href', `/warehouse?place=${a1}`)
  await expect(second).toContainText('Kim Beispiel')
  await expect(second.getByRole('link', { name: 'nord@example.test' })).toBeVisible()
  await expect(second.getByText('N-02')).toHaveCount(0)
  await page.getByLabel('Auch deaktivierte zeigen (1)').check()
  await expect(second.getByText('N-02')).toBeVisible()
})

test('legt Lager, Zone und Platz an', async ({ page }) => {
  const { writes } = await serveWarehouse(page, { handler: accepting })
  await page.goto('/warehouse/places')
  await page.getByRole('button', { name: 'Lager anlegen', exact: true }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog.getByRole('alert')).toContainText('einen Namen geben')
  await dialog.getByLabel('Name *').fill('Außenlager Süd')
  await expect(dialog.getByLabel('Art')).toHaveValue('external')
  await dialog.getByLabel('Ansprechperson').fill('Robin Beispiel')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByRole('region', { name: 'Außenlager Süd' })).toBeVisible()
  await page.getByRole('button', { name: 'Zone in Hauptlager anlegen' }).click()
  await dialog.getByLabel('Name der Zone *').fill('Ton')
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog).toHaveCount(0)
  await page.getByRole('button', { name: 'Platz in Hauptlager anlegen' }).click()
  await dialog.getByLabel('Bezeichnung *').fill('A-02')
  await dialog.getByLabel('Zone').selectOption(zone)
  await dialog.getByLabel('Regal').selectOption(rack)
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes.map(write => [write.method, write.path])).toEqual([['POST', '/api/v1/warehouses'], ['POST', '/api/v1/zones'], ['POST', '/api/v1/locations']])
  expect(writes[0].body).toMatchObject({ name: 'Außenlager Süd', kind: 'external', contact_name: 'Robin Beispiel' })
  expect(writes[1].body).toEqual({ warehouse_id: main, name: 'Ton' })
  expect(writes[2].body).toEqual({ code: 'A-02', rack_id: rack })
})

test('bearbeitet einen Platz und ordnet ihn einem anderen Lager zu', async ({ page }) => {
  const { writes } = await serveWarehouse(page, { handler: accepting })
  await page.goto('/warehouse/places')
  await page.getByRole('button', { name: 'Platz N-01 bearbeiten' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel('Lager', { exact: true })).toHaveValue(north)
  await dialog.getByLabel('Bezeichnung *').fill('A-09')
  await dialog.getByLabel('Lager', { exact: true }).selectOption(main)
  await dialog.getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog).toHaveCount(0)
  expect(writes[0]).toMatchObject({ method: 'PUT', path: `/api/v1/locations/${n1}`, body: { code: 'A-09', barcode: '', placement: { warehouse_id: main, zone_id: null, rack_id: null } } })
})

test('sagt beim Deaktivieren, was noch auf dem Platz liegt', async ({ page }) => {
  let full = true
  const message = 'Auf diesem Platz liegen noch 5 Stück von 1 Artikel. Bitte zuerst umlagern, danach können Sie den Platz deaktivieren.'
  const { writes } = await serveWarehouse(page, { handler: world => (request, reply) => request.method === 'PUT' && full ? reply.fail(409, message) : accepting(world)(request, reply) })
  await page.goto('/warehouse/places')
  await page.getByRole('button', { name: 'Platz A-01 deaktivieren' }).click()
  const dialog = page.getByRole('dialog', { name: 'Platz A-01 deaktivieren?' })
  await dialog.getByRole('button', { name: 'Deaktivieren' }).click()
  await expect(dialog.getByRole('alert')).toHaveText(message)
  full = false
  await dialog.getByRole('button', { name: 'Deaktivieren' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Bestand auf A-01 zeigen' })).toHaveCount(0)
  expect(writes[1].body).toEqual({ is_active: false })
})

test('Mitarbeiter sehen die Lagerorte, ändern sie aber nicht', async ({ page }) => {
  await serveWarehouse(page, { role: 'user' })
  await page.goto('/warehouse/places')
  await expect(page.getByRole('region', { name: 'Hauptlager' })).toBeVisible()
  await expect(page.getByRole('main').getByRole('button', { name: /anlegen|bearbeiten|deaktivieren/i })).toHaveCount(0)
})

test('passt am Telefon in die Breite', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await serveWarehouse(page)
  await page.goto('/warehouse/places')
  await expect(page.getByRole('region', { name: 'Außenlager Nord' })).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBe(0)
})
