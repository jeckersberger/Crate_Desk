import { expect, test, type Page } from '@playwright/test'
import { mockApi, signIn, tenantId, userId, type Role } from './platform.fixture'

const device = '6f0f7d3e-5d2b-4b8e-9a59-2f3d1f0c1a01', project = '6f0f7d3e-5d2b-4b8e-9a59-2f3d1f0c1a02', washed = '6f0f7d3e-5d2b-4b8e-9a59-2f3d1f0c1a03'
const at = '2026-05-04T08:00:00Z'

interface World { config: Record<string, unknown>; writes: { path: string; body: Record<string, unknown> }[]; readings: Record<string, unknown>[]; cleaning: Record<string, unknown>[]; categories: Record<string, unknown>[] }

/** Verhält sich wie die Dienste: Zählerstände und Reinigungen ändern sich durch die Anfragen. */
async function open(page: Page, path: string, options: { role?: Role; config?: Record<string, unknown> } = {}): Promise<World> {
  const world: World = {
    config: { ...options.config }, writes: [], readings: [],
    cleaning: [{ id: washed, equipment_id: device, equipment_name: 'Bierzeltgarnitur', barcode: 'B-1', unit: 'Stück', project_id: project, quantity: 5, cleaned: 0, returned_at: at }],
    categories: [{ id: 'c1', tenant_id: tenantId, name: 'Bagger', icon: '', color: '#ffffff', sort_order: 0, reading_kinds: [], clean_after_return: false, created_at: at }],
  }
  const equipment = { id: device, tenant_id: tenantId, name: 'Minibagger', barcode: 'B-1', status: 'available', condition: 'good', category_id: 'c1', equipment_type_id: null, quantity_total: 1, kind: 'device', unit: 'Stück', custom_fields: { Kennzeichen: 'AM-X 1', 'Garantie bis': '2027-03-01' }, tags: [], created_at: at, updated_at: at }
  await signIn(page, options.role)
  await mockApi(page, async (request, url, route) => {
    const body = request.method() === 'GET' ? null : request.postDataJSON()
    if (body) world.writes.push({ path: `${request.method()} ${url.pathname}`, body })
    if (url.pathname.startsWith('/api/v1/config/')) {
      const key = url.pathname.split('/').pop()!
      if (request.method() === 'GET') return { data: { key, tenant_id: tenantId, value: world.config[key] ?? {} } }
      world.config[key] = body.value
      await route.fulfill({ status: 204 })
      return 'handled'
    }
    if (url.pathname === '/api/v1/categories') {
      if (body) world.categories.push({ ...world.categories[0], id: `c${world.categories.length + 1}`, ...body })
      return { data: body ? world.categories.at(-1) : world.categories }
    }
    if (url.pathname.startsWith('/api/v1/categories/')) return { data: Object.assign(world.categories.find(entry => entry.id === url.pathname.split('/').pop())!, body) }
    if (url.pathname === `/api/v1/equipment/${device}/readings`) {
      if (!body) return { data: { kinds: ['hours', 'fuel'], readings: world.readings } }
      const last = world.readings.find(entry => entry.kind === body.kind)
      if (last && body.kind !== 'fuel' && Number(body.value) < Number(last.value) && !body.lower) return { status: 409, error: { code: 'CONFLICT', message: 'Der letzte Stand war höher.' } }
      const stored = Object.fromEntries(Object.entries(body).filter(([key]) => key !== 'lower'))
      world.readings.unshift({ project_id: null, ...stored, equipment_id: device, recorded_by: userId, recorded_at: at })
      return { status: 200, data: world.readings[0] }
    }
    if (url.pathname === '/api/v1/equipment-cleaning') return { data: world.cleaning.filter(entry => Number(entry.cleaned) < Number(entry.quantity)) }
    if (url.pathname.startsWith('/api/v1/equipment-cleaning/')) return { data: Object.assign(world.cleaning[0], body) }
    if (url.pathname === `/api/v1/equipment/${device}`) return { data: equipment }
  })
  await page.goto(path)
  return world
}

test('industry page takes over the proposals and stores own terms, fields and inspections', async ({ page }) => {
  const world = await open(page, '/settings/industry', { config: { industry_profile: 'event_tech' } })
  await expect(page.getByLabel('Branche', { exact: true })).toHaveValue('event_tech')
  await expect(page.getByLabel('Wofür Sie Geräte herausgeben')).toHaveValue('projekt')
  await page.getByLabel('Branche', { exact: true }).selectOption('construction')
  await expect(page.getByLabel('Wofür Sie Geräte herausgeben')).toHaveValue('baustelle')
  await page.getByRole('button', { name: 'Feld hinzufügen' }).click()
  await expect(page.getByText('Bitte jedem eigenen Feld einen Namen geben')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Speichern' })).toBeDisabled()
  await page.getByLabel(/^Feld \d+$/).last().fill('Schlüsselkasten')
  await page.getByRole('button', { name: 'Prüfung 2 entfernen' }).click()
  await page.getByLabel('Abstand in Tagen').fill('180')
  await page.getByRole('button', { name: 'Speichern' }).click()
  // Nach dem Speichern heißt „Projekte“ überall „Baustellen“, auch in der Navigation.
  await expect(page.getByRole('link', { name: 'Baustellen' }).first()).toBeVisible()
  const saved = world.config.industry_profile as { id: string; terms: object; fields: { name: string }[]; inspections: { days: number; steps: string[] }[] }
  expect(saved.id).toBe('construction')
  expect(saved.terms).toEqual({ project: 'baustelle', crew: 'kolonne', warehouse: 'depot' })
  expect(saved.fields.at(-1)).toEqual({ name: 'Schlüsselkasten', kind: 'text' })
  expect(saved.inspections).toHaveLength(1)
  expect(saved.inspections[0].days).toBe(180)
})

test('own terms use the right article on the project list', async ({ page }) => {
  await open(page, '/projects', { config: { industry_profile: 'construction' } })
  await expect(page.getByRole('heading', { name: 'Baustellen', exact: true })).toBeVisible()
  await expect(page.getByText('Neue Baustelle').first()).toBeVisible()
  await expect(page.locator('body')).not.toContainText(/Projekt/)
})

test('categories take over readings and cleaning and can be changed', async ({ page }) => {
  const world = await open(page, '/settings/categories', { config: { industry_profile: 'construction' } })
  await page.getByRole('button', { name: /Kategorien anlegen/ }).click()
  await expect(page.getByLabel('Betriebsstunden für Radlader')).toBeChecked()
  await expect(page.getByLabel('Reinigen nach Rückgabe für Radlader')).toBeChecked()
  await expect(page.getByLabel('Kilometerstand für Radlader')).not.toBeChecked()
  await page.getByLabel('Betriebsstunden für Bagger').click()
  await expect(page.getByLabel('Betriebsstunden für Bagger')).toBeChecked()
  await page.getByLabel('Reinigen nach Rückgabe für Bagger').click()
  await expect(page.getByLabel('Reinigen nach Rückgabe für Bagger')).toBeChecked()
  expect(world.writes.filter(write => write.path === 'PUT /api/v1/categories/c1').map(write => write.body)).toEqual([{ reading_kinds: ['hours'] }, { clean_after_return: true }])
})

test('device form offers the own fields and the detail page shows them', async ({ page }) => {
  await open(page, `/equipment/${device}/edit`, { config: { industry_profile: { id: 'vehicle_rental', fields: [{ name: 'Kennzeichen', kind: 'text' }, { name: 'Garantie bis', kind: 'date' }] } } })
  await expect(page.getByLabel('Kennzeichen')).toHaveValue('AM-X 1')
  await expect(page.getByLabel('Garantie bis')).toHaveValue('2027-03-01')
  await expect(page.getByLabel('Bezeichnung 1')).toHaveCount(0)
  await page.goto(`/equipment/${device}`)
  await expect(page.getByText('AM-X 1')).toBeVisible()
  await expect(page.getByText('01.03.2027')).toBeVisible()
})

test('meter readings accept German numbers and ask before going backwards', async ({ page }) => {
  const world = await open(page, `/equipment/${device}`)
  const card = page.getByRole('region', { name: 'Zählerstände' })
  await card.getByLabel('Neuer Stand').fill('viel')
  await card.getByRole('button', { name: 'Stand speichern' }).click()
  await expect(card.getByText('höchstens einer Nachkommastelle')).toBeVisible()
  await card.getByLabel('Neuer Stand').fill('1.250,5')
  await card.getByRole('button', { name: 'Stand speichern' }).click()
  await expect(card.getByText('Betriebsstunden: 1.250,5 h')).toBeVisible()
  await card.getByLabel('Neuer Stand').fill('3')
  await expect(card.getByRole('button', { name: 'Stand speichern' })).toBeDisabled()
  await card.getByLabel(/Zähler wurde getauscht/).check()
  await card.getByRole('button', { name: 'Stand speichern' }).click()
  await expect(card.getByText('Betriebsstunden: 3 h')).toBeVisible()
  expect(world.writes.map(write => [write.body.value, write.body.lower, write.body.moment])).toEqual([[1250.5, false, 'manual'], [3, true, 'manual']])
})

test('cleaning page reports a part and then the rest as clean', async ({ page }) => {
  const world = await open(page, '/warehouse/cleaning', { role: 'user' })
  await expect(page.getByText('5 Stück')).toBeVisible()
  await page.getByLabel('Gereinigte Menge, Bierzeltgarnitur').fill('2')
  await page.getByRole('button', { name: 'Bierzeltgarnitur als gereinigt melden' }).click()
  await expect(page.getByText('3 Stück')).toBeVisible()
  await page.getByRole('button', { name: 'Bierzeltgarnitur als gereinigt melden' }).click()
  await expect(page.getByText('Alles sauber')).toBeVisible()
  expect(world.writes.map(write => write.body)).toEqual([{ cleaned: 2 }, { cleaned: 5 }])
})
