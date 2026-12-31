import { expect, test, type Page } from '@playwright/test'
import { berlinInstant, endInstant, periodText, spanText, startInstant } from '../src/utils/berlinTime'
import { availabilityRange } from '../src/types/availabilityDates'
import { billedPeriod } from '../src/pages/Invoices/billedPeriod'
import { equipment, equipmentRow, project, projectRow, serve, tenant, type Handler, type Row } from './core.fixture'

const other = '99999999-9999-4999-8999-999999999999', reservation = '2a828f02-360c-48da-a99a-55cf40b6909c'
const shots = process.env.E2E_SHOTS || ''
const button = (page: Page, name: string) => page.getByRole('button', { name, exact: true })
const phoneShot = async (page: Page, name: string) => {
  if (!shots) return
  const before = page.viewportSize()!
  await page.setViewportSize({ width: 375, height: 812 })
  await shot(page, name)
  await page.setViewportSize(before)
}
const shot = async (page: Page, name: string) => { if (shots) await page.screenshot({ path: `${shots}/${name}.png`, fullPage: true }) }

/** Projekt A endet am 24.06.2027 um 12:00, Projekt B beginnt am selben Tag um 14:00. */
const noon = berlinInstant('2027-06-24', '12:00'), two = berlinInstant('2027-06-24', '14:00')
const first = projectRow({ id: other, name: 'Hochzeit', start_date: '2027-06-22T00:00:00Z', end_date: '2027-06-24T00:00:00Z', end_at: noon, occupied_from: startInstant('2027-06-22'), occupied_until: noon })
const second = projectRow({ name: 'Firmengala', start_date: '2027-06-24T00:00:00Z', end_date: '2027-06-26T00:00:00Z', start_at: two, occupied_from: two, occupied_until: endInstant('2027-06-26') })

const booking = (over: Row): Row => ({ allocation_id: reservation, project_id: project, equipment_id: equipment, status: 'planned', quantity: 2, quantity_outstanding: 0, overdue: false, source_kind: 'reservation', ...over })
/** Zwei Scheinwerfer, erst für A, dann für B; dazwischen eine halbe Stunde Vorbereitung. */
function availability(from: string, to: string): Row {
  const start = startInstant(from), end = endInstant(to), ready = berlinInstant('2027-06-24', '12:30')
  const cuts = [start, startInstant('2027-06-22'), ready, two, endInstant('2027-06-26'), end].filter(at => Date.parse(at) >= Date.parse(start) && Date.parse(at) <= Date.parse(end))
  const points = [...new Set(cuts.map(at => Date.parse(at)))].sort((a, b) => a - b).map(at => new Date(at).toISOString().replace('.000Z', 'Z'))
  const busy = (at: string) => Date.parse(at) >= Date.parse(startInstant('2027-06-22')) && Date.parse(at) < Date.parse(ready) || Date.parse(at) >= Date.parse(two) && Date.parse(at) < Date.parse(endInstant('2027-06-26'))
  const intervals = points.slice(0, -1).map((at, index) => ({ from: at, to: points[index + 1], reserved: busy(at) ? 2 : 0, available: busy(at) ? 0 : 2 }))
  const reserved = Math.max(...intervals.map(part => part.reserved))
  return {
    equipment_id: equipment, equipment_name: 'LED Scheinwerfer', from: start, to: end, as_of: '2027-06-01T10:00:00Z', stock_revision: 3, total_qty: 2, capacity: 2, available: 2 - reserved, reserved, blocked: 0, in_maintenance: 0, in_transit: 0,
    prepared_remaining: 0, quantity_outstanding: 0, is_active: true, condition: 'good', status: 'available', reconciliation_required: false, provenance: 'rental_allocations_and_current_stock', intervals,
    bookings: [
      booking({ allocation_id: other, project_id: other, starts_at: startInstant('2027-06-22'), ends_at: noon, effective_start: startInstant('2027-06-22'), effective_end: ready }),
      booking({ starts_at: two, ends_at: endInstant('2027-06-26'), effective_start: two, effective_end: endInstant('2027-06-26') }),
    ],
  }
}
const event = (row: Row): Row => ({ id: row.id, title: row.name, start_date: String(row.start_date).slice(0, 10), end_date: String(row.end_date).slice(0, 10), start_at: row.start_at, end_at: row.end_at, occupied_from: row.occupied_from, occupied_until: row.occupied_until, status: 'confirmed', color: '', customer: '', customer_id: null, venue_name: '' })
const world = (extra?: Handler): Handler => (request, reply) => {
  const answered = extra?.(request, reply)
  if (answered) return answered
  const { method, path, query, body } = request
  if (method === 'POST' && path === '/api/v1/equipment/batch-availability') return reply.ok((body!.items as Row[]).map(item => availability(String(item.start_date), String(item.end_date))))
  if (method !== 'GET') return undefined
  if (path === '/api/v1/projects/calendar') return reply.ok([event(first), event(second)])
  if (path === `/api/v1/projects/${project}`) return reply.ok(second)
  if (path === `/api/v1/projects/${other}`) return reply.ok(first)
  if (path === '/api/v1/equipment') return reply.page([equipmentRow()])
  if (path === `/api/v1/equipment/${equipment}`) return reply.ok(equipmentRow())
  if (path === `/api/v1/equipment/${equipment}/availability`) return reply.ok(availability(query.get('from')!, query.get('to')!))
  return undefined
}

test.describe('Deutsche Zeit', () => {
  test('Sommerzeit, ganze Tage und Grenzen', () => {
    expect(berlinInstant('2027-06-24', '12:00')).toBe('2027-06-24T10:00:00Z')
    expect(berlinInstant('2027-01-24', '12:00')).toBe('2027-01-24T11:00:00Z')
    // Umstellung am 28.03.2027 und 31.10.2027: Tage mit 23 und 25 Stunden.
    expect(availabilityRange('2027-03-28', '2027-03-28')).toEqual({ from: '2027-03-27T23:00:00Z', to: '2027-03-28T22:00:00Z', days: 1 })
    expect(availabilityRange('2027-10-31', '2027-10-31')).toEqual({ from: '2027-10-30T22:00:00Z', to: '2027-10-31T23:00:00Z', days: 1 })
    expect(() => berlinInstant('2027-03-28', '02:30')).toThrow('Die Uhrzeit 02:30 gibt es am 28.03.2027 nicht')
    expect([berlinInstant('2027-10-31', '02:30'), berlinInstant('2027-10-31', '02:30', true)]).toEqual(['2027-10-31T00:30:00Z', '2027-10-31T01:30:00Z'])
    expect(spanText('2027-06-21T22:00:00Z', noon)).toBe('22.06.2027 – 24.06.2027, 12:00 Uhr')
    expect(spanText('2027-06-21T22:00:00Z', '2027-06-22T22:00:00Z')).toBe('22.06.2027')
    expect(periodText('2027-06-22', '2027-06-24', ' bis ')).toBe('22.06.2027 bis 24.06.2027')
  })

  test('berechnet wird der Mietzeitraum, nicht Aufbau und Abbau', () => {
    const rented = { id: project, start_date: '2027-06-23', end_date: '2027-06-25', end_at: berlinInstant('2027-06-25', '18:00'), occupied_from: startInstant('2027-06-22'), occupied_until: endInstant('2027-06-26') }
    expect(billedPeriod(rented, rented.occupied_from, rented.occupied_until)).toEqual({ start: '2027-06-23', end: rented.end_at })
    // Nur für den ersten Tag gebraucht, länger als das Projekt gemietet, nur zum Aufbau da.
    expect(billedPeriod(rented, startInstant('2027-06-22'), endInstant('2027-06-23'))).toEqual({ start: '2027-06-23', end: '2027-06-23' })
    expect(billedPeriod(rented, startInstant('2027-06-20'), endInstant('2027-06-30'))).toEqual({ start: '2027-06-20', end: '2027-06-30' })
    expect(billedPeriod(rented, startInstant('2027-06-22'), endInstant('2027-06-22'))).toEqual({ start: '2027-06-22', end: '2027-06-22' })
  })
})

test.describe('Projektzeiten', () => {
  test.use({ timezoneId: 'America/New_York' })

  test('neues Projekt mit freiwilliger Uhrzeit, Aufbau und Abbau', async ({ page }) => {
    const writes = await serve(page, world(({ method, path }, reply) => method === 'POST' && path === '/api/v1/projects' ? reply.ok(second, 201) : undefined))
    await page.goto('/projects/new')
    await page.getByLabel('Projektname *').fill('Firmengala')
    await expect(page.getByLabel('Uhrzeit Mietbeginn')).toBeDisabled()
    await page.getByLabel('Startdatum *').fill('2027-03-28')
    await page.getByLabel('Uhrzeit Mietbeginn', { exact: true }).fill('02:30')
    await page.getByLabel('Enddatum').fill('2027-03-28')
    await button(page, 'Projekt erstellen').click()
    await expect(page.getByText('Die Uhrzeit 02:30 gibt es am 28.03.2027 nicht')).toBeVisible()
    await page.getByLabel('Uhrzeit Mietbeginn', { exact: true }).fill('14:00')
    await page.getByLabel('Uhrzeit Mietende', { exact: true }).fill('13:00')
    await button(page, 'Projekt erstellen').click()
    await expect(page.getByText('Das Ende muss nach dem Beginn liegen.')).toBeVisible()
    expect(writes).toHaveLength(0)
    await page.getByLabel('Uhrzeit Mietende entfernen').click()
    await page.getByLabel('Aufbau ab').fill('2027-03-27')
    await page.getByLabel('Abbau bis').fill('2027-03-29')
    await page.getByLabel('Uhrzeit Abbauende', { exact: true }).fill('09:30')
    await shot(page, 'projekt-anlegen')
    await button(page, 'Projekt erstellen').click()
    await expect.poll(() => writes.length).toBe(1)
    expect(writes[0].body).toMatchObject({
      start_date: '2027-03-28', start_at: '2027-03-28T12:00:00Z', end_date: '2027-03-28', end_at: '',
      setup_date: '2027-03-27', setup_at: '', teardown_date: '2027-03-29', teardown_at: '2027-03-29T07:30:00Z',
    })
  })

  test('geänderte Zeiten: Konfliktliste mit Gerät, Projekt und Zeit, danach verschobenes Material', async ({ page }) => {
    let refuse = true
    const writes = await serve(page, world(({ method, path }, reply) => {
      if (method !== 'PUT' || path !== `/api/v1/projects/${project}`) return undefined
      if (!refuse) return reply.ok({ ...second, material: { moved: 2, kept: 1 } })
      return reply.route.fulfill({ status: 409, json: { data: null, error: { code: 'PERIOD_CONFLICT', message: 'Die neuen Zeiten wurden nicht gespeichert, weil Material fehlt.', details: { conflicts: [
        { equipment_id: equipment, equipment_name: 'LED Scheinwerfer', missing: 2, from: noon, until: two, buffer_hours: 1, bookings: [{ project_id: other, project_name: 'Hochzeit', starts_at: startInstant('2027-06-22'), ends_at: noon, quantity: 2, overdue: false }] },
      ] } } } })
    }))
    await page.goto(`/projects/${project}/edit`)
    await expect(page.getByLabel('Uhrzeit Mietbeginn', { exact: true })).toHaveValue('14:00')
    await page.getByLabel('Uhrzeit Mietbeginn', { exact: true }).fill('11:00')
    await button(page, 'Änderungen speichern').click()
    const row = page.getByRole('table', { name: 'Terminkonflikte' }).getByRole('row').nth(1)
    await expect(row).toContainText('LED Scheinwerfer')
    await expect(row.getByRole('link', { name: 'Hochzeit' })).toHaveAttribute('href', `/projects/${other}`)
    await expect(row).toContainText('22.06.2027 – 24.06.2027, 12:00 Uhr')
    await expect(row).toContainText('danach 1 Stunde Vorbereitung')
    await shot(page, 'projekt-konflikt')
    await phoneShot(page, 'projekt-konflikt-handy')
    refuse = false
    await button(page, 'Änderungen speichern').click()
    await expect(page.getByText('Firmengala: 2 Zuweisungen wurden auf die neuen Zeiten verschoben. Eine Zuweisung mit eigenem Zeitraum bleibt unverändert.')).toBeVisible()
    expect(writes.at(-1)!.body).toMatchObject({ start_date: '2027-06-24', start_at: '2027-06-24T09:00:00Z', end_date: '2027-06-26', end_at: '' })
  })
})

test.describe('Material', () => {
  test('Reservierung übernimmt die Projektzeit und bekommt auf Wunsch eine eigene', async ({ page }) => {
    let row: Row = { id: reservation, project_id: project, equipment_id: equipment, quantity: 2, start_date: '2027-06-24T00:00:00Z', end_date: '2027-06-26T00:00:00Z', starts_at: two, ends_at: endInstant('2027-06-26'), status: 'confirmed', operation_id: '', rental_requirement_id: reservation, rental_revision: 2, allocation_id: reservation, reconciliation_required: false }
    const writes = await serve(page, world(({ method, path, body }, reply) => {
      if (path === '/api/v1/reservations' && method === 'GET') return reply.ok([row])
      if (path !== `/api/v1/reservations/${reservation}/period`) return undefined
      row = { ...row, start_date: `${body!.start_date}T00:00:00Z`, end_date: `${body!.end_date}T00:00:00Z`, starts_at: body!.starts_at, ends_at: body!.ends_at ?? endInstant(String(body!.end_date)), rental_revision: 3, operation_id: reply.route.request().headers()['idempotency-key'] }
      return reply.ok(row)
    }))
    await page.goto(`/projects/${project}?tab=equipment`)
    const panel = page.getByRole('region', { name: 'Reservierungsplanung' })
    await expect(panel.getByRole('cell', { name: '24.06.2027, 14:00 Uhr – 26.06.2027' })).toBeVisible()
    await button(page, 'Reservierung vormerken').click()
    await expect(panel.getByLabel('Uhrzeit für den Beginn', { exact: true })).toHaveValue('14:00')
    await expect(panel.getByLabel('Uhrzeit für das Ende', { exact: true })).toHaveValue('')
    await panel.getByRole('button', { name: 'Abbrechen' }).click()
    await panel.getByRole('button', { name: 'Zeitraum ändern' }).click()
    const form = panel.getByRole('form', { name: 'Zeitraum ändern' })
    await form.getByLabel('Uhrzeit für den Beginn', { exact: true }).fill('16:15')
    await form.getByLabel('Reservierung bis').fill('2027-06-25')
    await shot(page, 'reservierung-zeitraum')
    await phoneShot(page, 'reservierung-zeitraum-handy')
    await form.getByRole('button', { name: 'Zeitraum speichern' }).click()
    await expect(panel.getByRole('cell', { name: '24.06.2027, 16:15 Uhr – 25.06.2027' })).toBeVisible()
    expect(writes.at(-1)).toMatchObject({ method: 'PATCH', body: { start_date: '2027-06-24', end_date: '2027-06-25', starts_at: '2027-06-24T14:15:00Z' } })
    expect(writes.at(-1)!.key).toMatch(/^[0-9a-f-]{36}$/)
  })

  test('überfällige Rückgabe eines anderen Projekts wird angekündigt', async ({ page }) => {
    await serve(page, world(({ path }, reply) => path === `/api/v1/rental/projects/${project}/late-returns`
      ? reply.ok([{ equipment_id: equipment, equipment_name: 'LED Scheinwerfer', project_id: other, quantity: 2, due_at: noon, needed_at: two }]) : undefined), 'user')
    await page.goto(`/projects/${project}`)
    const warning = page.getByRole('alert', { name: 'Überfällige Rückgaben' })
    await expect(warning).toContainText('2 × LED Scheinwerfer bei Hochzeit, fällig war 24.06.2027, 12:00 Uhr, gebraucht ab 24.06.2027, 14:00 Uhr')
    await expect(page.getByText('24.06.2027, 14:00 Uhr – 26.06.2027').first()).toBeVisible()
    await shot(page, 'projekt-warnung')
  })

  test('Verfügbarkeit nennt die Uhrzeit, ab der ein Gerät frei ist', async ({ page }) => {
    await serve(page, world())
    await page.goto(`/equipment/${equipment}`)
    const panel = page.getByRole('region', { name: 'Terminverfügbarkeit' })
    const check = async (from: string, to: string) => { await panel.getByLabel('Von (einschließlich)').fill(from); await panel.getByLabel('Bis (einschließlich)').fill(to); await panel.getByRole('button', { name: 'Zeitraum prüfen' }).click() }
    await check('2027-06-21', '2027-06-30')
    await expect(panel.getByRole('button', { name: '24.06.2027: 0 von 2 verfügbar, frei 12:30–14:00 Uhr' })).toBeVisible()
    await expect(panel.getByText('Frei: bis 21.06.2027; 24.06.2027, 12:30 Uhr bis 24.06.2027, 14:00 Uhr; ab 27.06.2027.')).toBeVisible()
    await expect(panel.getByRole('cell', { name: '22.06.2027 bis 24.06.2027, 12:30 Uhr' })).toBeVisible()
    await shot(page, 'verfuegbarkeit')
  })
})

test.describe('Planungsansichten', () => {
  test.use({ timezoneId: 'America/New_York' })
  test('Wechsel am selben Tag ist kein Konflikt und steht mit Uhrzeit in allen Ansichten', async ({ page }) => {
    await page.clock.setFixedTime(new Date('2027-06-21T10:00:00Z'))
    await serve(page, world())
    for (const [path, bar] of [['/disposition', '.dispoBar'], ['/equipment/timeline', '.bookingBar']] as const) {
      await page.goto(path)
      const early = page.locator(bar).filter({ hasText: 'Hochzeit' }), late = page.locator(bar).filter({ hasText: 'Firmengala' })
      await expect(early).toContainText('bis 12:00')
      await expect(late).toContainText('ab 14:00')
      const [a, b] = [(await early.boundingBox())!, (await late.boundingBox())!]
      expect(a.x + a.width).toBeLessThanOrEqual(b.x)
      expect(b.x - a.x - a.width).toBeLessThan(6)
      await late.hover()
      await expect(page.getByText('24.06.2027, 14:00 Uhr – 26.06.2027', { exact: true })).toBeVisible()
      await shot(page, path.replaceAll('/', '-').slice(1))
    }
    await page.goto('/disposition')
    await expect(page.locator('.dispoStatConflict')).toHaveText('0')
    await page.goto('/calendar')
    await expect(page.locator('.projectBar', { hasText: 'bis 12:00 Hochzeit' })).toHaveCount(1)
    await expect(page.locator('.projectBar', { hasText: '14:00 Firmengala' })).toHaveCount(1)
    await expect(page.locator('.projectBar', { hasText: 'Firmengala' })).toHaveCount(3)
    await shot(page, 'kalender')
  })

  test('Engpass und Zumietung am selben Tag mit Uhrzeit', async ({ page }) => {
    await serve(page, world(({ path }, reply) => {
      if (path === '/api/v1/equipment/shortages') return reply.ok([{ equipment_id: equipment, equipment_name: 'LED Scheinwerfer', capacity: 2, required: 4, missing: 2, from: noon, to: two, projects: [{ project_id: project, confirmed: 2, open: 2 }] }])
      return path.startsWith('/api/v1/federation') ? reply.page([]) : undefined
    }))
    await page.goto('/shortages')
    await expect(page.getByRole('cell', { name: '24.06.2027, 12:00 Uhr – 24.06.2027, 14:00 Uhr' })).toBeVisible()
  })
})

test('Zählweise der Miettage: Verwaltung ändert, andere sehen nur zu', async ({ page }) => {
  let mode = 'calendar'
  const prices: Handler = ({ method, path, body }, reply) => {
    if (path === '/api/v1/price-rules/settings') { if (method === 'PUT') mode = String(body!.billing_day); return reply.ok({ billing_day: mode }) }
    if (path === '/api/v1/price-rules/factors') return reply.ok({ factors: [] })
    return path === '/api/v1/price-rules' ? reply.page([]) : path === '/api/v1/price-rules/preview' ? reply.fail(400, 'Kein Preis') : undefined
  }
  const writes = await serve(page, prices)
  await page.goto('/equipment/prices')
  const card = page.getByRole('region', { name: 'Was zählt als Miettag?' })
  await expect(card.getByLabel(/^Kalendertage/)).toBeChecked()
  await expect(card.getByRole('button', { name: 'Zählweise speichern' })).toBeDisabled()
  await card.getByLabel(/^24-Stunden-Miettag/).check()
  await card.getByRole('button', { name: 'Zählweise speichern' }).click()
  await expect(page.getByText('Zählweise der Miettage gespeichert')).toBeVisible()
  await shot(page, 'miettage')
  expect(writes.filter(write => write.method === 'PUT')).toMatchObject([{ path: '/api/v1/price-rules/settings', body: { billing_day: 'hours24' } }])

  const viewer = await page.context().newPage()
  await viewer.addInitScript(() => localStorage.removeItem('auth-storage'))
  await serve(viewer, prices, 'user')
  await viewer.goto('/equipment/prices')
  await expect(viewer.getByRole('region', { name: 'Was zählt als Miettag?' }).getByLabel(/^24-Stunden-Miettag/)).toBeDisabled()
  await expect(viewer.getByRole('button', { name: 'Zählweise speichern' })).toHaveCount(0)
  void tenant
})

for (const theme of ['light', 'dark'] as const) for (const [size, width] of [['handy', 375], ['rechner', 1280]] as const) test(`Eingaben und Hinweise passen: ${theme}, ${size}`, async ({ page }) => {
  await page.setViewportSize({ width, height: 900 })
  await page.addInitScript(dark => localStorage.setItem('theme-storage', JSON.stringify({ state: { isDarkMode: dark, hasExplicitChoice: true }, version: 0 })), theme === 'dark')
  await serve(page, world(({ path }, reply) => {
    if (path === `/api/v1/rental/projects/${project}/late-returns`) return reply.ok([{ equipment_id: equipment, equipment_name: 'LED Scheinwerfer', project_id: other, quantity: 2, due_at: noon, needed_at: two }])
    if (path === '/api/v1/price-rules/settings') return reply.ok({ billing_day: 'calendar' })
    return path === '/api/v1/price-rules/factors' ? reply.ok({ factors: [] }) : path === '/api/v1/price-rules' ? reply.page([]) : undefined
  }))
  for (const [name, path, ready] of [['form', `/projects/${project}/edit`, 'Projekt bearbeiten'], ['projekt', `/projects/${project}`, 'Firmengala'], ['geraet', `/equipment/${equipment}`, 'LED Scheinwerfer'], ['preise', '/equipment/prices', 'Preise']]) {
    await page.goto(path)
    await expect(page.getByRole('heading', { level: 1, name: ready }).first()).toBeVisible()
    await page.waitForLoadState('networkidle')
    await shot(page, `${name}-${theme}-${size}`)
    expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth), path).toBeLessThanOrEqual(1)
  }
})
