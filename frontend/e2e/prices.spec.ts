import { expect, test, type Page } from '@playwright/test'
import { pick } from './picker.fixture'
import { mockApi, signIn, tenantId, type Role } from './platform.fixture'
import { rentalIds, rentalPrice } from './rental-prices.fixture'

type Row = Record<string, unknown>
const category = 'a1111111-1111-4111-8111-111111111111', ruleId = 'a2222222-2222-4222-8222-222222222222'
const now = '2026-03-10T09:00:00.123456Z'
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const dialog = (page: Page) => page.getByRole('dialog')
const rule = (values: Row = {}): Row => ({
  id: ruleId, tenant_id: tenantId, category_id: category, target_name: 'Ton', base_price_day: 10_000, base_price_week: 40_000, use_company_factors: false, tiers: [{ from_days: 3, kind: 'day_price', value: 8_000 }],
  quantity_tiers: [{ from_quantity: 5, discount_bp: 500 }], season_start: '2026-06-01T00:00:00Z', season_end: '2026-08-31T00:00:00Z', season_adjust_bp: 2_000, is_active: true, created_at: now, updated_at: now, ...values,
})

/** Kleiner Nachbau des Lagerdienstes für Regeln und Mietfaktoren. */
async function open(page: Page, path: string, initial: { rules?: Row[]; factors?: Row[] } = {}, role: Role = 'manager') {
  const state = { rules: initial.rules ?? [], factors: initial.factors ?? [] }
  const writes: { method: string; path: string; body: Row }[] = [], previews: Row[] = []
  await signIn(page, role)
  await mockApi(page, async (request, url, route) => {
    const at = url.pathname.replace('/api/v1', ''), method = request.method()
    let body: Row = {}
    try { body = request.postDataJSON() as Row ?? {} } catch { /* leer */ }
    if (at === '/config/modules.enabled') return { data: ['warehouse', 'finance', 'projects'] }
    if (at === '/categories') return { data: [{ id: category, tenant_id: tenantId, name: 'Ton', icon: '', color: '', sort_order: 0, created_at: now }] }
    const device = { id: rentalIds.device, tenant_id: tenantId, name: 'Lautsprecher', sku: 'LS', status: 'available', condition: 'good', quantity_total: 4, quantity_available: 4, quantity_blocked: 0, is_active: true, rental_price_day: 4_550, custom_fields: {}, created_at: now, updated_at: now }
    if (at === '/equipment') return { data: [device], meta: { page: 1, per_page: 50, total: 1 } }
    if (at === `/equipment/${rentalIds.device}`) return { data: device }
    if (at === '/price-rules/preview') {
      previews.push(body)
      const days = (Date.parse(String(body.end_date)) - Date.parse(String(body.start_date))) / 86_400_000 + 1
      const own = (body.rule as Row | undefined)?.base_price_day
      return { data: rentalPrice(Number(own || body.day_price), days, Number(body.quantity), 0) }
    }
    if (method !== 'GET' && at.startsWith('/price-rules')) writes.push({ method, path: at, body })
    if (at === '/price-rules/settings') return { data: { billing_day: method === 'PUT' ? body.billing_day : 'calendar' } }
    if (at === '/price-rules/factors') {
      if (method === 'PUT') state.factors = body.factors as Row[]
      return { data: { factors: state.factors } }
    }
    if (at === '/price-rules') {
      if (method === 'POST') {
        if (state.rules.some(entry => entry.category_id && entry.category_id === body.category_id)) return { status: 409, error: { code: 'CONFLICT', message: 'Dafür gibt es bereits eine aktive Preisregel. Bitte die vorhandene Regel ändern.' } }
        state.rules.push(rule({ ...body, id: `a3333333-3333-4333-8333-33333333333${state.rules.length}`, target_name: body.equipment_id ? 'Lautsprecher' : 'Ton' }))
        return { data: state.rules.at(-1), status: 201 }
      }
      const wanted = url.searchParams.get('equipment_id'), rows = state.rules.filter(entry => !wanted || entry.equipment_id === wanted)
      return { data: rows, meta: { page: 1, per_page: 100, total: rows.length } }
    }
    const one = state.rules.find(entry => at === `/price-rules/${String(entry.id)}`)
    if (one && method === 'PUT') return { data: Object.assign(one, body) }
    if (one && method === 'DELETE') { state.rules = state.rules.filter(entry => entry !== one); await route.fulfill({ status: 204 }); return 'handled' }
    return undefined
  })
  await page.goto(path)
  return { writes, previews, state }
}

test('Mietfaktoren mit Beispielwerten eintragen, prüfen und speichern', async ({ page }) => {
  const { writes, previews } = await open(page, '/equipment/prices')
  await expect(page.getByRole('navigation', { name: 'Equipment-Bereiche' }).getByRole('link', { name: 'Preise' })).toHaveAttribute('aria-current', 'page')
  await expect(page.getByRole('region', { name: 'Welcher Preis gilt?' }).getByRole('listitem')).toHaveText(['Preisregel für das Gerät', 'Preisregel für seine Kategorie', 'Allgemeine Mietfaktoren', 'Tages- und Wochenpreis, die beim Gerät eingetragen sind'])
  await button(page, 'Beispielwerte einsetzen').click()
  await expect(page.locator('#factor-2-value')).toHaveValue('1,5')
  await expect(page.getByRole('status', { name: 'Ergebnis des Beispiels' })).toContainText('300,00 € netto für 1 Stück und 3 Tage')
  await expect.poll(() => (previews.at(-1)?.factors as Row[]).length).toBe(3)

  await page.locator('#factor-3-extra').fill('')
  await expect(page.getByRole('note')).toContainText('Ab 7 Tagen bleibt der Preis gleich')
  await page.locator('#factor-3-extra').fill('0,25')
  await page.locator('#factor-2-from').fill('1')
  await button(page, 'Mietfaktoren speichern').click()
  await expect(page.getByRole('alert')).toContainText('Zeile 2: Ab 1 Tag ist schon eingetragen.')
  expect(writes).toHaveLength(0)
  await page.locator('#factor-2-from').fill('2')
  await button(page, 'Mietfaktoren speichern').click()
  await expect(page.getByText('Mietfaktoren gespeichert')).toBeVisible()
  expect(writes).toEqual([{ method: 'PUT', path: '/price-rules/factors', body: { factors: [
    { from_days: 1, kind: 'factor', value: 10_000, extra_per_day: 0 }, { from_days: 2, kind: 'factor', value: 15_000, extra_per_day: 3_000 }, { from_days: 7, kind: 'factor', value: 30_000, extra_per_day: 2_500 },
  ] } }])
  await expect(button(page, 'Mietfaktoren speichern')).toBeDisabled()
  await page.reload()
  await expect(page.locator('#factor-3-extra')).toHaveValue('0,25')
})

test('Preisregel für eine Kategorie mit Staffeln, Mengenrabatt und Saison anlegen', async ({ page }) => {
  const { writes, previews } = await open(page, '/equipment/prices')
  await button(page, '+ Neue Preisregel').click()
  await dialog(page).getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog(page).getByRole('alert')).toContainText('Bitte eine Kategorie auswählen.')
  await page.locator('#rule-category').selectOption({ label: 'Ton' })
  await page.locator('#rule-day').fill('100')
  await page.locator('#rule-week').fill('400,50')
  await page.locator('#rule-mode').selectOption('tiers')
  await page.locator('#rule-tier-1-from').fill('3')
  await page.locator('#rule-tier-1-kind').selectOption('total')
  await page.locator('#rule-tier-1-value').fill('250')
  await page.locator('#rule-tier-1-extra').fill('50')
  await dialog(page).getByRole('button', { name: '+ Zeile hinzufügen' }).click()
  await page.locator('#rule-tier-2-from').fill('14')
  await page.locator('#rule-tier-2-kind').selectOption('day_price')
  await page.locator('#rule-tier-2-value').fill('45')
  await dialog(page).getByRole('button', { name: '+ Mengenrabatt hinzufügen' }).click()
  await page.locator('#quantity-1-from').fill('10')
  await page.locator('#quantity-1-discount').fill('7,5')
  await dialog(page).getByLabel('In einem Zeitraum des Jahres teurer oder günstiger').check()
  await page.locator('#season-start').fill('2026-12-15')
  await page.locator('#season-end').fill('2027-01-06')
  await page.locator('#season-adjust').selectOption('minus')
  await page.locator('#season-percent').fill('20')
  await expect(dialog(page).getByRole('status', { name: 'Ergebnis des Beispiels' })).toContainText('netto')
  const expected = {
    equipment_id: null, category_id: category, base_price_day: 10_000, base_price_week: 40_050, use_company_factors: false,
    tiers: [{ from_days: 3, kind: 'total', value: 25_000, extra_per_day: 5_000 }, { from_days: 14, kind: 'day_price', value: 4_500, extra_per_day: 0 }],
    quantity_tiers: [{ from_quantity: 10, discount_bp: 750 }], season_start: '2026-12-15', season_end: '2027-01-06', season_adjust_bp: -2_000, is_active: true,
  }
  expect(previews.at(-1)?.rule).toEqual({ ...expected, category_id: null })
  await dialog(page).getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('Preisregel gespeichert')).toBeVisible()
  expect(writes).toEqual([{ method: 'POST', path: '/price-rules', body: expected }])
  await expect(page.getByRole('region', { name: 'Preisregeln' }).getByRole('listitem')).toContainText('ab 3 Tagen 250,00 € + 50,00 € je weiterer Tag; ab 14 Tagen 45,00 € je Tag')
  await expect(page.getByRole('region', { name: 'Preisregeln' }).getByRole('listitem')).toContainText('Saison 15.12. bis 06.01.: 20 % Nachlass')

  await button(page, '+ Neue Preisregel').click()
  await page.locator('#rule-category').selectOption({ label: 'Ton' })
  await dialog(page).getByRole('button', { name: 'Speichern' }).click()
  await expect(dialog(page).getByRole('alert')).toContainText('Dafür gibt es bereits eine aktive Preisregel')
})

test('Preisregel ändern behält alle Angaben; Löschen fragt nach', async ({ page }) => {
  const { writes } = await open(page, '/equipment/prices', { rules: [rule()] })
  await button(page, 'Preisregel Ton bearbeiten').click()
  await expect(page.locator('#rule-tier-1-value')).toHaveValue('80,00')
  await expect(page.locator('#season-percent')).toHaveValue('20')
  await page.locator('#rule-day').fill('110')
  await dialog(page).getByRole('button', { name: 'Speichern' }).click()
  await expect(page.getByText('Preisregel gespeichert')).toBeVisible()
  expect(writes[0]).toEqual({ method: 'PUT', path: `/price-rules/${ruleId}`, body: {
    equipment_id: null, category_id: category, base_price_day: 11_000, base_price_week: 40_000, use_company_factors: false, tiers: [{ from_days: 3, kind: 'day_price', value: 8_000, extra_per_day: 0 }],
    quantity_tiers: [{ from_quantity: 5, discount_bp: 500 }], season_start: '2026-06-01', season_end: '2026-08-31', season_adjust_bp: 2_000, is_active: true,
  } })
  await button(page, 'Preisregel Ton löschen').click()
  await dialog(page).getByRole('button', { name: 'Abbrechen' }).click()
  expect(writes).toHaveLength(1)
  await button(page, 'Preisregel Ton löschen').click()
  await dialog(page).getByRole('button', { name: 'Löschen' }).click()
  await expect(page.getByText('Noch keine Preisregeln angelegt.')).toBeVisible()
  expect(writes[1]).toMatchObject({ method: 'DELETE', path: `/price-rules/${ruleId}` })
})

test('Regel für ein einzelnes Gerät über die Suche', async ({ page }) => {
  const { writes } = await open(page, '/equipment/prices')
  await button(page, '+ Neue Preisregel').click()
  await page.locator('#rule-target').selectOption('equipment')
  await pick(dialog(page), 'Gerät', 'Lautsprecher')
  await page.locator('#rule-mode').selectOption('company')
  await dialog(page).getByRole('button', { name: 'Speichern' }).click()
  await expect.poll(() => writes.length).toBe(1)
  expect(writes[0].body).toMatchObject({ equipment_id: rentalIds.device, category_id: null, base_price_day: 0, base_price_week: null, use_company_factors: true, tiers: [] })
})

test('Geräteseite zeigt die eigene Regel und legt sie an', async ({ page }) => {
  const { writes, previews } = await open(page, `/equipment/${rentalIds.device}`)
  const section = page.getByRole('region', { name: 'Preisregel', exact: true })
  await expect(section).toContainText('Dieses Gerät hat keine eigene Regel.')
  await expect(section.getByRole('link', { name: 'Alle Preise' })).toHaveAttribute('href', '/equipment/prices')
  await section.getByRole('button', { name: 'Eigene Regel anlegen' }).click()
  await expect(dialog(page)).toContainText('Gilt für Lautsprecher')
  // Das Beispiel rechnet mit dem Tagespreis dieses Geräts.
  await expect(page.locator('#rule-example-day')).toHaveValue('45,50')
  await expect.poll(() => previews.at(-1)?.day_price).toBe(4_550)
  await page.locator('#rule-day').fill('60')
  await expect(page.locator('#rule-example-day')).toHaveCount(0)
  await dialog(page).getByRole('button', { name: 'Speichern' }).click()
  await expect(section).toContainText('60,00 € je Tag')
  await expect(section.getByRole('button', { name: 'Regel bearbeiten' })).toBeVisible()
  expect(writes[0]).toMatchObject({ method: 'POST', body: { equipment_id: rentalIds.device, base_price_day: 6_000 } })
})

test('ohne Verwaltungsrechte nur lesen', async ({ page }) => {
  await open(page, '/equipment/prices', { rules: [rule()], factors: [{ from_days: 1, kind: 'factor', value: 10_000 }] }, 'user')
  await expect(page.getByRole('region', { name: 'Preisregeln' }).getByRole('listitem')).toContainText('100,00 € je Tag, 400,00 € je Woche')
  await expect(page.locator('#factor-1-value')).toBeDisabled()
  for (const name of ['Mietfaktoren speichern', '+ Neue Preisregel', '+ Zeile hinzufügen', 'Preisregel Ton bearbeiten', 'Preisregel Ton löschen']) await expect(button(page, name)).toHaveCount(0)
  await expect(page.getByText('Preise dürfen nur Administratoren und Manager ändern.')).toBeVisible()
})

for (const scheme of ['light', 'dark'] as const) {
  test(`Preisseite und Dialog passen auf ein Handy (${scheme})`, async ({ page }) => {
    await page.setViewportSize({ width: 375, height: 812 })
    await page.addInitScript(dark => localStorage.setItem('theme-storage', JSON.stringify({ version: 0, state: { isDarkMode: dark, hasExplicitChoice: true } })), scheme === 'dark')
    await open(page, '/equipment/prices', { rules: [rule()], factors: [{ from_days: 1, kind: 'factor', value: 10_000 }, { from_days: 2, kind: 'factor', value: 15_000, extra_per_day: 3_000 }] })
    await expect(page.getByRole('status', { name: 'Ergebnis des Beispiels' })).toBeVisible()
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(1)
    if (process.env.PRICE_SHOT) await page.screenshot({ path: `${process.env.PRICE_SHOT}-page-${scheme}.png`, fullPage: true })
    await button(page, 'Preisregel Ton bearbeiten').click()
    await expect(dialog(page).getByRole('status', { name: 'Ergebnis des Beispiels' })).toBeVisible()
    expect(await dialog(page).evaluate(element => element.scrollWidth - element.clientWidth)).toBeLessThanOrEqual(1)
    if (process.env.PRICE_SHOT) await dialog(page).screenshot({ path: `${process.env.PRICE_SHOT}-dialog-${scheme}.png` })
  })
}
