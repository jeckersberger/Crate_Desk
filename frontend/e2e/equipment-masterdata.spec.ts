import { expect, test, type Page } from '@playwright/test'

const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const itemId = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const typeId = '44d88c28-3c60-4594-9ba5-c40ecc15f0b0'
const categoryId = 'ce33f907-7abe-45b9-8a76-98e3d1ced3c0'
const stamp = '2026-09-19T10:00:00.123456789Z'
const code = 'EQP-2026-00017'
const token = `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenant, sub: actor, role: 'manager' })).toString('base64')}.fixture`
const envelope = (data: unknown, meta?: object) => ({ data, error: null, ...(meta ? { meta } : {}) })

async function auth(page: Page) {
  await page.addInitScript(({ tenant, actor, token }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true,
      user: { id: actor, email: 'fixture@example.invalid', name: 'Testlager' },
    } }))
  }, { tenant, actor, token })
}
function equipment(input: Record<string, unknown> = {}, id = itemId, barcode = code) {
  return { id, tenant_id: tenant, name: 'Testgerät', sku: null, barcode, status: 'available', condition: 'operational',
    quantity_total: 1, quantity_available: 1, quantity_blocked: 0, rental_price_day: 0, rental_price_week: 0,
    replacement_value: 0, purchase_price: 0, created_at: stamp, updated_at: stamp, ...input }
}
function reply(route: Parameters<Parameters<Page['route']>[1]>[0], data: unknown, meta?: object) {
  return route.fulfill({ status: 200, json: envelope(data, meta) })
}

test('form creates quantity and exact cents/mm values, shows persisted barcode and renders desktop/mobile', async ({ page }) => {
  await auth(page)
  let command: Record<string, unknown> | null = null
  let created = equipment()
  await page.route('**/api/v1/**', route => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/v1/setup/status') return reply(route, { is_completed: true })
    if (url.pathname === '/api/v1/config/modules.enabled') return reply(route, ['warehouse'])
    if (url.pathname === '/api/v1/categories') return reply(route, [{ id: categoryId, tenant_id: tenant, name: 'Testlager', icon: '', color: '', sort_order: 0, created_at: stamp }])
    if (url.pathname === '/api/v1/equipment-types') return reply(route, [], { page: 1, per_page: 100, total: 0 })
    if (url.pathname === '/api/v1/equipment/create-commands') {
      command = route.request().postDataJSON()
      const input = command!.equipment as Record<string, unknown>
      created = equipment({ ...input, quantity_available: input.quantity_total, quantity_blocked: 0, barcode: code })
      return route.fulfill({ status: 201, json: envelope({ operation_id: command!.operation_id, action: 'create_equipment', actor_id: actor, accepted_at: stamp, equipment: created }) })
    }
    if (url.pathname === `/api/v1/equipment/${itemId}`) return reply(route, created)
    return reply(route, [])
  })
  await page.goto('/equipment/new')
  await page.getByLabel('Name *').fill('Testgerät')
  await page.getByLabel('Gesamtmenge *').fill('3')
  await page.getByLabel('Kategorie').selectOption(categoryId)
  await page.getByLabel('Tagespreis (€)').fill('12,34')
  await page.getByLabel('Gewicht (kg)').fill('2,375')
  await page.getByLabel('Breite (cm)').fill('12,5')
  const resetCapture = async () => {
    await page.evaluate(async () => {
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur()
      window.scrollTo(0, 0)
      await new Promise<void>(resolve => requestAnimationFrame(() => requestAnimationFrame(() => resolve())))
    })
  }
  await resetCapture()
  await page.screenshot({ path: test.info().outputPath('cratedesk-masterdata-desktop.png'), fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 })
  await resetCapture()
  await page.screenshot({ path: test.info().outputPath('cratedesk-masterdata-mobile.png'), fullPage: true })
  await page.getByRole('button', { name: 'Gerät anlegen' }).click()
  await expect(page.getByText('Gespeicherter Barcode:')).toContainText(code)
  expect((command!.equipment as Record<string, unknown>)).toMatchObject({ name: 'Testgerät', category_id: categoryId,
    quantity_total: 3, rental_price_day: 1234, weight_grams: 2375, width_mm: 125, barcode: '' })
  // Leere eigene Angaben dürfen nicht als null gesendet werden, sonst lehnt der Server ab.
  expect(command!.equipment).not.toHaveProperty('custom_fields', null)
})

test('type creation sends one atomic command with initial items and shows real count', async ({ page }) => {
  await auth(page)
  let command: Record<string, unknown> | null = null
  let createdType: Record<string, unknown> | null = null
  let createdItems: ReturnType<typeof equipment>[] = []
  await page.route('**/api/v1/**', route => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/v1/setup/status') return reply(route, { is_completed: true })
    if (url.pathname === '/api/v1/config/modules.enabled') return reply(route, ['warehouse'])
    if (url.pathname === '/api/v1/categories') return reply(route, [])
    if (url.pathname === '/api/v1/equipment-types/create-commands') {
      command = route.request().postDataJSON()
      const type = command!.type as Record<string, unknown>
      createdType = { id: typeId, tenant_id: tenant, ...type, item_count: 2, status_summary: { available: 2 }, created_at: stamp, updated_at: stamp }
      createdItems = [1, 2].map(index => equipment({ name: `Testgerät ${index}`, equipment_type_id: typeId,
        rental_price_day: type.default_rental_price_day, rental_price_week: type.default_rental_price_week,
        replacement_value: type.default_replacement_value, custom_fields: {}, manufacturer: null, model: null,
        weight_grams: null, width_mm: null, height_mm: null, depth_mm: null },
      `87fb1cc5-22c6-4361-adde-${String(index).padStart(12, '0')}`, `EQP-2026-${String(index).padStart(5, '0')}`))
      return route.fulfill({ status: 201, json: envelope({ operation_id: command!.operation_id, action: 'create_type', actor_id: actor,
        accepted_at: stamp, equipment_type: createdType, items: createdItems }) })
    }
    if (url.pathname === `/api/v1/equipment-types/${typeId}`) return reply(route, createdType)
    if (url.pathname === '/api/v1/equipment-types') return reply(route, createdType ? [createdType] : [], { page: 1, per_page: 100, total: createdType ? 1 : 0 })
    if (url.pathname === '/api/v1/equipment') return reply(route, createdItems, { page: 1, per_page: 20, total: createdItems.length })
    return reply(route, [])
  })
  await page.goto('/equipment/types')
  await page.getByRole('button', { name: 'Typ erstellen', exact: true }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Typname *').fill('Testgerät')
  await dialog.getByLabel('Anzahl Einzelartikel').fill('2')
  await dialog.getByRole('button', { name: 'Mehr Details' }).click()
  await dialog.getByLabel('Tagespreis (€)').fill('12,34')
  await dialog.getByRole('button', { name: 'Erstellen (2 Artikel)' }).click()
  await expect(page).toHaveURL(new RegExp(`/equipment/items\\?type_id=${typeId}`))
  await expect(page.getByText('EQP-2026-00001')).toBeVisible()
  expect(command!.initial_items).toEqual({ count: 2, name_prefix: 'Testgerät' })
  expect(command!.type).toMatchObject({ name: 'Testgerät', default_rental_price_day: 1234 })
})

test('CSV category names resolve to UUID and ambiguous reply retries the same operation', async ({ page }) => {
  await auth(page)
  const commands: Record<string, unknown>[] = []
  let created = equipment()
  await page.route('**/api/v1/**', route => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/v1/setup/status') return reply(route, { is_completed: true })
    if (url.pathname === '/api/v1/config/modules.enabled') return reply(route, ['warehouse'])
    if (url.pathname === '/api/v1/categories') return reply(route, [{ id: categoryId, tenant_id: tenant, name: 'Testlager', icon: '', color: '', sort_order: 0, created_at: stamp }])
    if (url.pathname === '/api/v1/equipment/create-commands') {
      const command = route.request().postDataJSON()
      commands.push(command)
      const input = command.equipment as Record<string, unknown>
      created = equipment({ ...input, quantity_available: input.quantity_total, barcode: code })
      if (commands.length === 1) return route.abort('failed')
      return route.fulfill({ status: 201, json: envelope({ operation_id: command.operation_id, action: 'create_equipment', actor_id: actor,
        accepted_at: stamp, equipment: created }) })
    }
    if (url.pathname === `/api/v1/equipment/${itemId}`) return reply(route, created)
    return reply(route, [])
  })
  await page.goto('/equipment/import')
  await page.locator('#equipment-import-file').setInputFiles({ name: 'testlager.csv', mimeType: 'text/csv',
    buffer: Buffer.from('name,quantity_total,category,rental_price_day_eur,weight_kg\nTestgerät,2,Testlager,"12,34","1,250"') })
  await expect(page.getByText('1 gültige Zeilen')).toBeVisible()
  await page.getByRole('button', { name: 'Import starten' }).click()
  await expect(page.getByRole('alert')).toBeVisible()
  await page.getByRole('button', { name: 'Import starten' }).click()
  await expect(page.getByText('Import abgeschlossen.')).toBeVisible()
  expect(commands).toHaveLength(2)
  expect(commands[0].operation_id).toBe(commands[1].operation_id)
  expect(commands[0].equipment).toMatchObject({ category_id: categoryId, quantity_total: 2, rental_price_day: 1234, weight_grams: 1250 })
})

// Beantwortet Anlagebefehle wie der Server und merkt sich die gesendeten Artikel.
async function creating(page: Page) {
  await auth(page)
  const sent: Record<string, unknown>[] = []
  let created = equipment()
  await page.route('**/api/v1/**', route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/v1/setup/status') return reply(route, { is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(route, ['warehouse'])
    if (path === '/api/v1/equipment/create-commands') {
      const command = route.request().postDataJSON()
      sent.push(command.equipment)
      created = equipment({ ...command.equipment, quantity_available: command.equipment.quantity_total, barcode: code })
      return route.fulfill({ status: 201, json: envelope({ operation_id: command.operation_id, action: 'create_equipment', actor_id: actor, accepted_at: stamp, equipment: created }) })
    }
    if (path === `/api/v1/equipment/${itemId}`) return reply(route, created)
    return reply(route, [])
  })
  return sent
}

test('Verbrauchsmaterial wird mit Einheit und Mindestbestand vor der ersten Lieferung angelegt', async ({ page }) => {
  const sent = await creating(page)
  await page.goto('/equipment/new')
  await page.getByLabel('Name *').fill('Gaffa schwarz')
  await page.getByLabel('Gesamtmenge *').fill('0')
  await page.getByLabel('Einheit', { exact: true }).fill('Rolle')
  await page.getByLabel('Mindestbestand').fill('10')
  await page.getByRole('button', { name: 'Gerät anlegen' }).click()
  await expect(page.getByRole('alert')).toContainText('Gesamtmenge')
  expect(sent).toHaveLength(0)
  await page.getByLabel('Art', { exact: true }).selectOption('consumable')
  await page.getByRole('button', { name: 'Gerät anlegen' }).click()
  await expect(page.getByText('Gespeicherter Barcode:')).toContainText(code)
  await page.goto(`/equipment/${itemId}`)
  await expect(page.getByText('Verbrauchsmaterial (Rolle)')).toBeVisible()
  expect(sent[0]).toMatchObject({ kind: 'consumable', unit: 'Rolle', minimum_stock: 10, quantity_total: 0 })
})

test('CSV übernimmt Art, Einheit und Mindestbestand und nennt unbekannte Arten', async ({ page }) => {
  const sent = await creating(page)
  await page.goto('/equipment/import')
  const load = (rows: string) => page.locator('#equipment-import-file').setInputFiles({ name: 'material.csv', mimeType: 'text/csv', buffer: Buffer.from(rows) })
  await load('Name;Art;Einheit;Mindestbestand\nGaffa schwarz;Kram;Rolle;10')
  await expect(page.getByText('Art „Kram“ ist unbekannt.')).toBeVisible()
  await load('Name;Art;Einheit;Mindestbestand\nGaffa schwarz;Verbrauchsmaterial;Rolle;10')
  await expect(page.getByText('1 gültige Zeilen')).toBeVisible()
  await page.getByRole('button', { name: 'Import starten' }).click()
  await expect(page.getByText('Import abgeschlossen.')).toBeVisible()
  expect(sent[0]).toMatchObject({ name: 'Gaffa schwarz', kind: 'consumable', unit: 'Rolle', minimum_stock: 10, quantity_total: 0 })
})

test('CSV dropped while categories are still loading is kept', async ({ page }) => {
  await auth(page)
  let release: (() => void) | undefined; const gate = new Promise<void>(resolve => { release = resolve })
  await page.route('**/api/v1/**', async route => {
    const path = new URL(route.request().url()).pathname
    if (path === '/api/v1/setup/status') return reply(route, { is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(route, ['warehouse'])
    if (path === '/api/v1/categories') await gate
    return reply(route, [])
  })
  await page.goto('/equipment/import')
  await expect(page.locator('#equipment-import-file')).toBeDisabled()
  const transfer = await page.evaluateHandle(() => {
    const data = new DataTransfer(); data.items.add(new File(['name,quantity_total\nTestgerät,2'], 'testlager.csv', { type: 'text/csv' })); return data
  })
  await page.getByText('CSV-Datei wählen oder hierher ziehen').dispatchEvent('drop', { dataTransfer: transfer })
  release!()
  await expect(page.getByRole('button', { name: 'Import starten' })).toBeEnabled()
  await expect(page.getByRole('alert')).toHaveCount(0)
})
test('CSV replay after losing local progress reuses deterministic operation ID', async ({ page }) => {
  await auth(page)
  const commands: Record<string, unknown>[] = []
  let logicalCreates = 0
  const csv = { name: 'testlager.csv', mimeType: 'text/csv', buffer: Buffer.from('name,quantity_total\nTestgerät,2') }
  await page.route('**/api/v1/**', route => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/v1/setup/status') return reply(route, { is_completed: true })
    if (url.pathname === '/api/v1/config/modules.enabled') return reply(route, ['warehouse'])
    if (url.pathname === '/api/v1/categories') return reply(route, [])
    if (url.pathname === '/api/v1/equipment/create-commands') {
      const command = route.request().postDataJSON()
      if (!commands.some(previous => previous.operation_id === command.operation_id)) logicalCreates++
      commands.push(command)
      const row = equipment({ ...(command.equipment as object), quantity_available: 2, barcode: code })
      return route.fulfill({ status: 201, json: envelope({ operation_id: command.operation_id, action: 'create_equipment', actor_id: actor, accepted_at: stamp, equipment: row }) })
    }
    if (url.pathname === `/api/v1/equipment/${itemId}`) return reply(route, equipment({ quantity_total: 2, quantity_available: 2 }))
    return reply(route, [])
  })
  await page.goto('/equipment/import')
  await page.locator('#equipment-import-file').setInputFiles(csv)
  await page.getByRole('button', { name: 'Import starten' }).click()
  await expect(page.getByText('Import abgeschlossen.')).toBeVisible()
  expect(await page.evaluate(() => Object.keys(localStorage).filter(key => key.startsWith('equipment-masterdata:')))).toEqual([])
  await page.evaluate(() => {
    for (const key of Object.keys(localStorage)) if (key.startsWith('equipment-import:')) localStorage.removeItem(key)
  })
  await page.reload()
  await page.locator('#equipment-import-file').setInputFiles(csv)
  await page.getByRole('button', { name: 'Import starten' }).click()
  await expect(page.getByText('Import abgeschlossen.')).toBeVisible()
  expect(commands).toHaveLength(2)
  expect(commands[0].operation_id).toBe(commands[1].operation_id)
  expect(logicalCreates).toBe(1)
})

test('acknowledged equipment is not created twice when loading the saved record fails', async ({ page }) => {
  await auth(page)
  let creates = 0
  let reads = 0
  let created = equipment()
  await page.route('**/api/v1/**', route => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/v1/setup/status') return reply(route, { is_completed: true })
    if (url.pathname === '/api/v1/config/modules.enabled') return reply(route, ['warehouse'])
    if (url.pathname === '/api/v1/categories') return reply(route, [])
    if (url.pathname === '/api/v1/equipment-types') return reply(route, [], { page: 1, per_page: 100, total: 0 })
    if (url.pathname === '/api/v1/equipment/create-commands') {
      creates++
      const command = route.request().postDataJSON()
      created = equipment({ ...command.equipment, barcode: code })
      return route.fulfill({ status: 201, json: envelope({ operation_id: command.operation_id, action: 'create_equipment', actor_id: actor, accepted_at: stamp, equipment: created }) })
    }
    if (url.pathname === `/api/v1/equipment/${itemId}`) {
      reads++
      if (reads === 1) return route.fulfill({ status: 503, json: { error: { message: 'Vorübergehend nicht erreichbar' } } })
      return reply(route, created)
    }
    return reply(route, [])
  })
  await page.goto('/equipment/new')
  await page.getByLabel('Name *').fill('Testgerät')
  await page.getByRole('button', { name: 'Gerät anlegen' }).click()
  await expect(page.getByRole('heading', { name: 'Gerät gespeichert' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Gerät anlegen' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Aktuellen Stand laden' }).click()
  await expect(page.getByText('Gespeicherter Barcode:')).toContainText(code)
  await expect(page.getByRole('alert')).toHaveCount(0)
  expect(creates).toBe(1)
  expect(reads).toBe(2)
})

test('editing preserves nested additional data, purchase date and nanosecond change token', async ({ page }) => {
  await auth(page)
  const custom = { dimensions: { rack: [1, 2], checked: true }, tags: ['Lager A'] }
  const before = equipment({ custom_fields: custom, purchase_date: '2026-08-12T00:00:00Z', rental_price_day: 1234 })
  let current = before
  let command: Record<string, unknown> | null = null
  await page.route('**/api/v1/**', route => {
    const url = new URL(route.request().url())
    if (url.pathname === '/api/v1/setup/status') return reply(route, { is_completed: true })
    if (url.pathname === '/api/v1/config/modules.enabled') return reply(route, ['warehouse'])
    if (url.pathname === '/api/v1/categories') return reply(route, [])
    if (url.pathname === '/api/v1/equipment-types') return reply(route, [], { page: 1, per_page: 100, total: 0 })
    if (url.pathname === `/api/v1/equipment/${itemId}/metadata-commands`) {
      command = route.request().postDataJSON()
      current = equipment({ ...before, ...(command!.changes as object), updated_at: '2026-09-19T10:01:00.987654321Z' })
      return reply(route, { operation_id: command!.operation_id, action: 'update_equipment_metadata', actor_id: actor,
        accepted_at: stamp, before, after: current })
    }
    if (url.pathname === `/api/v1/equipment/${itemId}`) return reply(route, current)
    return reply(route, [])
  })
  await page.goto(`/equipment/${itemId}/edit`)
  await expect(page.getByLabel('Kaufdatum')).toHaveValue('2026-08-12')
  await expect(page.getByLabel('Tagespreis (€)')).toHaveValue('12.34')
  await page.getByLabel('Name *').fill('Testgerät geändert')
  await page.getByRole('button', { name: 'Änderungen speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Gerät gespeichert' })).toBeVisible()
  expect(command!.expected_updated_at).toBe(stamp)
  expect(command!.changes).toMatchObject({ name: 'Testgerät geändert', custom_fields: custom, purchase_date: '2026-08-12', rental_price_day: 1234 })
  expect(command!.changes).not.toHaveProperty('quantity_total')
})
