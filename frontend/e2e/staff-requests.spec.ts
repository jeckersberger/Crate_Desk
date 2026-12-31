import { test, expect, type Page } from '@playwright/test'
import { project, projectRow, tenant, type Row } from './core.fixture'
import { from, loan, loanId, loanWorld, south, until } from './loans.fixture'
import { pick } from './picker.fixture'

const kim = '22222222-2222-4222-8222-222222222222', alex = '33333333-3333-4333-8333-333333333334', robin = '44444444-4444-4444-8444-444444444444'
const light = '11111111-aaaa-4111-8111-111111111111', booked = '55555555-5555-4555-8555-555555555555', task = '66666666-6666-4666-8666-666666666666'
const night = { from: '2027-05-01T12:00:00Z', until: '2027-05-02T00:00:00Z' }
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name })

const staffLine = (over: Row = {}): Row => ({ kind: 'staff', id: light, name: 'Lichttechniker', unit: 'Person', quantity: 2, pieces: 1, price: 35000, seen: 35000, ...over })
const staffTerms = (over: Row = {}): Row => ({ ...night, place: 'Marktplatz 1, Musterstadt', lines: [staffLine()], ...over })
const staffLoan = (over: Row = {}): Row => loan({ terms: staffTerms(), wish: staffTerms(), crew: [], message: 'Eigene Werkzeugtasche nötig.', events: [], ...over })
const free = (id: string, name: string, over: Row = {}): Row => ({ id, user_id: null, name, role: 'technician', skills: [], busy: '', ...over })
const people = [free(alex, 'Alex Test', { role: 'driver' }), free(kim, 'Kim Test', { role: 'lighting_tech' }), free(robin, 'Robin Test', { busy: 'assigned' })]
const assignment = (over: Row = {}): Row => ({
  id: booked, tenant_id: tenant, crew_member_id: kim, project_id: project, role: 'Lichttechniker', start_date: '2027-05-01', end_date: '2027-05-02', starts_at: night.from, ends_at: night.until,
  place: 'Marktplatz 1, Musterstadt', hours_planned: 12, hours_actual: 0, status: 'planned', created_at: from, ...over,
})
const member = (id: string, first: string): Row => ({ id, tenant_id: tenant, first_name: first, last_name: 'Test', email: '', role: 'technician', skills: [], hourly_rate: 0, is_active: true, user_id: null, created_at: from, updated_at: from })
const venue = projectRow({ start_at: from, end_at: until, venue_name: 'Marktplatz 1', venue_address: 'Musterstadt' })

/** Beide Seiten einer Personalanfrage mit der Crew der eigenen Firma. */
const staffWorld = (page: Page, setup: Parameters<typeof loanWorld>[1] & { assignments?: () => Row[] } = {}) => loanWorld(page, {
  ...setup,
  other: (request, reply) => {
    if (request.path === '/api/v1/crew/free') return reply.ok(people)
    if (request.path === '/api/v1/crew-assignments') return reply.ok(setup.assignments?.() ?? [])
    if (request.path === '/api/v1/crew') return reply.ok([member(kim, 'Kim'), member(alex, 'Alex')])
    if (request.path === '/api/v1/projects') return reply.page([venue])
    if (request.path === `/api/v1/projects/${project}`) return reply.ok(venue)
    return setup.other?.(request, reply)
  },
})

test('Anfragen: aus dem Projekt mit Ort, minutengenauer Zeit und mehreren Tätigkeiten', async ({ page }) => {
  const state = await staffWorld(page)
  await page.goto(`/projects/${project}?tab=crew`)
  await page.getByRole('region', { name: 'Personal von Partnern' }).getByRole('button', { name: 'Personal anfragen' }).click()
  const form = dialog(page, 'Personal anfragen')
  await expect(form.getByLabel('Einsatzort')).toHaveValue('Marktplatz 1, Musterstadt')
  await form.getByLabel('Uhrzeit für den Beginn', { exact: true }).fill('14:05')
  await form.getByLabel('Bis *').fill('2027-05-02')
  await form.getByLabel('Uhrzeit für das Ende', { exact: true }).fill('02:00')
  const first = form.getByRole('group', { name: 'Tätigkeit 1' })
  await first.getByLabel('Tätigkeit *').fill('Lichttechniker')
  await form.getByRole('button', { name: 'Weitere Tätigkeit' }).click()
  const second = form.getByRole('group', { name: 'Tätigkeit 2' })
  await second.getByLabel('Tätigkeit *').fill('Tontechniker')
  await second.getByLabel('Anzahl').fill('2')
  await second.getByLabel('Preis je Person netto (€)').fill('350')
  await form.getByRole('button', { name: 'Anfrage senden' }).click()
  await expect(form.getByRole('alert')).toHaveText('Bitte eine Partnerfirma auswählen.')
  await form.getByLabel('Partnerfirma *').selectOption({ label: 'Lichtverleih Süd' })
  await form.getByRole('button', { name: 'Anfrage senden' }).click()
  await expect(page.getByRole('region', { name: 'Personal von Partnern' }).getByRole('row', { name: /1 × Lichttechniker, 2 × Tontechniker.*Lichtverleih Süd.*Angefragt/ })).toBeVisible()
  expect(state.writes.at(-1)!.body).toMatchObject({
    partner_id: south, project_id: project, terms: { from: '2027-05-01T12:05:00Z', until: '2027-05-02T00:00:00Z', place: 'Marktplatz 1, Musterstadt', lines: [
      { kind: 'staff', name: 'Lichttechniker', quantity: 1, pieces: 1, price: null }, { kind: 'staff', name: 'Tontechniker', quantity: 2, pieces: 1, price: 35000 },
    ] },
  })
  // Im Reiter Equipment stehen nur Geräte.
  await page.goto(`/projects/${project}?tab=equipment`)
  await expect(page.getByText('Für dieses Projekt wird nichts zugemietet.')).toBeVisible()
})

test('Anfragen: ohne Projekt geöffnet füllt die Projektwahl Zeitraum und Ort', async ({ page }) => {
  await staffWorld(page)
  await page.goto('/federation')
  await page.getByRole('button', { name: 'Personal anfragen' }).click()
  const form = dialog(page, 'Personal anfragen')
  await pick(form, 'Für welches Projekt? *', 'Stadtfest')
  await expect(form.getByLabel('Einsatzort')).toHaveValue('Marktplatz 1, Musterstadt')
  await expect(form.getByLabel('Von *')).toHaveValue('2027-05-01')
  await form.getByLabel('Partnerfirma *').selectOption({ label: 'Lichtverleih Süd' })
  await form.getByRole('button', { name: 'Anfrage senden' }).click()
  await expect(form.getByRole('alert')).toHaveText('Bitte für jede Zeile eine Tätigkeit angeben.')
})

test('Zusagen: passende Leute zuerst, Vergebene gesperrt, niemand doppelt; später umplanen', async ({ page }) => {
  let status = 'planned'
  const state = await staffWorld(page, {
    loans: [staffLoan()], assignments: () => [assignment({ status })],
    step: (action, body) => action === 'confirm'
      ? { status: 'confirmed', wish: null, project_id: project, project_name: 'Personal für Lichtverleih Süd', crew: (body.crew as Row[]).map(entry => ({ ...entry, assignment_id: booked, task_id: task })) }
      : { crew: (body.crew as Row[]).map(entry => ({ ...entry, assignment_id: booked, task_id: task })) },
  })
  await page.goto('/federation?bereich=lending')
  await page.getByRole('button', { name: '2 × Lichttechniker öffnen' }).click()
  const detail = dialog(page, 'Personal für Lichtverleih Süd')
  await expect(detail.getByText('01.05.2027, 14:00 Uhr – 02.05.2027, 02:00 Uhr')).toBeVisible()
  await expect(detail.getByText('Ort: Marktplatz 1, Musterstadt')).toBeVisible()
  await expect(detail.getByRole('row', { name: /Lichttechniker/ })).toContainText('2 Personen')
  await expect(detail.getByText('Lichtverleih Süd erfährt keine Namen.', { exact: false })).toBeVisible()
  const one = detail.getByLabel('Lichttechniker 1'), two = detail.getByLabel('Lichttechniker 2')
  await expect(one.locator('option')).toHaveText(['Noch niemand', 'Kim Test (Lichttechniker)', 'Alex Test (Fahrer)', 'Robin Test (Techniker) – schon eingeteilt'])
  await expect(one.locator('option').nth(3)).toBeDisabled()
  await one.selectOption(kim)
  await expect(two.locator('option', { hasText: 'Kim Test' })).toBeDisabled()
  await detail.getByRole('button', { name: 'Zusagen' }).click()
  await expect(detail.getByText('hat noch nicht geantwortet')).toBeVisible()
  await expect(detail.getByRole('link', { name: 'Projekt „Personal für Lichtverleih Süd“' })).toHaveAttribute('href', `/projects/${project}?tab=crew`)
  expect(state.writes.at(-1)).toMatchObject({ path: `/api/v1/federation-loans/${loanId}/confirm`, body: { crew: [{ line_id: light, member_id: kim }] } })

  const save = detail.getByRole('button', { name: 'Einteilung speichern' })
  await expect(save).toBeDisabled()
  status = 'cancelled'
  await page.goto(`/federation?bereich=lending&leihe=${loanId}`)
  await expect(detail.getByText('Abgesagt: Kim Test. Bitte jemand anderen einteilen.')).toBeVisible()
  await two.selectOption(alex)
  await save.click()
  await expect.poll(() => state.writes.at(-1)).toMatchObject({ path: `/api/v1/federation-loans/${loanId}/crew`, body: { crew: [{ line_id: light, member_id: alex }] } })
})

test('Zusagen: ohne genannten Preis geht zuerst ein Vorschlag hinaus', async ({ page }) => {
  const open = staffTerms({ lines: [staffLine({ price: null, seen: null })] })
  const state = await staffWorld(page, { loans: [staffLoan({ terms: open, wish: open })], step: (_, body) => ({ proposal: body.terms }) })
  await page.goto(`/federation?bereich=lending&leihe=${loanId}`)
  const detail = dialog(page, 'Personal für Lichtverleih Süd')
  await expect(detail.getByRole('button', { name: 'Zusagen' })).toHaveCount(0)
  await detail.getByRole('button', { name: 'Preis nennen oder ändern' }).click()
  await detail.getByRole('group', { name: 'Lichttechniker' }).getByLabel('Preis je Person netto (€)').fill('320,50')
  await detail.getByRole('button', { name: 'Vorschlag senden' }).click()
  await expect(detail.getByRole('region', { name: 'Ihr Vorschlag' })).toContainText('320,50')
  expect(state.writes.at(-1)!.body).toMatchObject({ terms: { place: 'Marktplatz 1, Musterstadt', lines: [{ kind: 'staff', quantity: 2, price: 32050 }] } })
})

test('Leihender: sieht nur Tätigkeit und Firma und ändert Ort und Zeit ohne Preisabfrage', async ({ page }) => {
  const state = await staffWorld(page, { loans: [staffLoan({ role: 'borrower', status: 'confirmed', wish: null, project_id: project, project_name: 'Stadtfest' })], step: (_, body) => ({ wish: body.terms, pending: 'change' }) })
  await page.goto('/federation')
  await expect(page.getByRole('row', { name: /2 × Lichttechniker/ })).toContainText('Personal über CrateDesk')
  await page.getByRole('button', { name: '2 × Lichttechniker öffnen' }).click()
  const detail = dialog(page, 'Personal von Lichtverleih Süd')
  await expect(detail.getByText('Wer geht hin?')).toHaveCount(0)
  await detail.getByRole('button', { name: 'Anfrage ändern' }).click()
  await detail.getByLabel('Einsatzort').fill('Stadthalle')
  await detail.getByLabel('Uhrzeit für das Ende', { exact: true }).fill('03:30')
  await detail.getByRole('button', { name: 'Änderung anfragen' }).click()
  await expect(detail.getByRole('region', { name: 'Ihre gewünschte Änderung' })).toContainText('Ort: Stadthallebisher Marktplatz 1, Musterstadt')
  expect(state.writes.map(write => write.path)).toEqual([`/api/v1/federation-loans/${loanId}/change`])
  expect(state.writes[0].body).toMatchObject({ terms: { until: '2027-05-02T01:30:00Z', place: 'Stadthalle', lines: [{ price: 35000 }] } })
  // Nach dem Beginn hilft nur noch ein Anruf.
  Object.assign(state.loans[0], { wish: null, pending: '' })
  await page.clock.setFixedTime(new Date('2027-05-01T13:00:00Z'))
  await page.reload()
  await page.getByRole('button', { name: '2 × Lichttechniker öffnen' }).click()
  await expect(detail.getByText('Der Einsatz hat schon begonnen.', { exact: false })).toBeVisible()
  await expect(detail.getByRole('button', { name: 'Zurückziehen' })).toHaveCount(0)
})

test('Kalender zeigt Einsätze mit Uhrzeit und fällige Aufgaben, die Aufgabe zum Einsatz nicht doppelt', async ({ page }) => {
  const due = (id: string, title: string, over: Row = {}): Row => ({
    id, title, description: '', status: 'open', priority: 'normal', assignee_id: null, assignee_name: '', due_date: '2027-05-01', due_time: '14:00', overdue: false, project_id: project, project_name: 'Stadtfest', customer_id: null, customer_name: '',
    equipment_id: null, equipment_name: '', created_by_name: '', completed_by_name: '', completed_at: null, revision: 1, created_at: from, can_edit: true, can_delete: true, ...over,
  })
  const periods: string[] = []
  await staffWorld(page, {
    assignments: () => [assignment(), assignment({ id: alex, crew_member_id: alex, status: 'cancelled' })],
    other: ({ path, query }, reply) => {
      if (path === '/api/v1/projects/calendar') return reply.ok([1, 2, 3].map(n => ({ id: `${n}1111111-1111-4111-8111-111111111111`, title: `Projekt ${n}`, start_date: '2027-05-01', end_date: '2027-05-01', status: 'confirmed', color: '', customer: '', venue_name: '' })))
      if (path === '/api/v1/tasks') { periods.push(`${query.get('from')}|${query.get('to')}|${query.get('view')}`); return reply.page([due(task, 'Lichttechniker: Kim Test'), due(booked, 'Strom bestellen', { due_time: '' })]) }
    },
  })
  await page.clock.setFixedTime(new Date('2027-05-10T10:00:00Z'))
  await page.goto('/calendar')
  const day = (number: number) => page.locator('.dayCell').filter({ has: page.locator('.dayNumber', { hasText: new RegExp(`^${number}$`) }) })
  await expect(day(2).locator('.projectBar')).toHaveText('bis 02:00 Kim Test, Lichttechniker')
  await expect(day(1).locator('.projectBar')).toHaveCount(3)
  await day(1).getByRole('button', { name: '2 weitere am 1. Mai zeigen' }).click()
  await expect(day(1).locator('.projectBar')).toHaveText(['Projekt 1', 'Projekt 2', 'Projekt 3', '14:00 Kim Test, Lichttechniker', 'Strom bestellen'])
  await expect(day(1).getByRole('link', { name: '14:00 Kim Test, Lichttechniker' })).toHaveAttribute('href', `/projects/${project}?tab=crew`)
  await expect(day(1).getByRole('link', { name: '14:00 Kim Test, Lichttechniker' })).toHaveAttribute('title', /Marktplatz 1, Musterstadt/)
  await page.getByLabel('Projekte').uncheck()
  await expect(day(1).locator('.projectBar')).toHaveCount(2)
  // Ohne die Einsätze bleibt die Aufgabe dazu sichtbar.
  await page.getByLabel('Einsätze').uncheck()
  await expect(day(1).locator('.projectBar')).toHaveText(['14:00 Lichttechniker: Kim Test', 'Strom bestellen'])
  expect(periods[0]).toBe('2027-05-01|2027-05-31|open')
})

// Sichtprüfung: mit STAFF_SHOTS=<ordner> entstehen Bilder.
for (const [name, width] of [['handy', 375], ['rechner', 1280]] as const) test(`Anfrage, Zusage und Kalender passen: ${name}`, async ({ page }) => {
  await page.setViewportSize({ width, height: 860 })
  await staffWorld(page, { loans: [staffLoan({ wish: staffTerms({ lines: [staffLine(), staffLine({ id: robin, name: 'Bühnentechniker mit Höhenschein', quantity: 1 })] }) })], assignments: () => [assignment()], other: ({ path }, reply) => path === '/api/v1/projects/calendar' ? reply.ok([{ id: project, title: 'Stadtfest', start_date: '2027-05-01', end_date: '2027-05-03', status: 'confirmed', color: '', customer: '', venue_name: '' }]) : undefined })
  const shots = process.env.STAFF_SHOTS
  const fits = async (view: string) => {
    if (shots) await page.screenshot({ path: `${shots}/personal-${view}-${name}.png` })
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    const box = page.getByRole('dialog')
    if (await box.count()) expect(await box.evaluate(node => [node, ...node.querySelectorAll('*')].filter(item => item.scrollWidth > item.clientWidth + 1 && getComputedStyle(item).overflowX !== 'visible' && !['SELECT', 'INPUT'].includes(item.tagName) && !item.classList.contains('module-table-wrap')).length)).toBe(0)
  }
  await page.goto('/federation')
  await page.getByRole('button', { name: 'Personal anfragen' }).click()
  await dialog(page, 'Personal anfragen').getByRole('button', { name: 'Weitere Tätigkeit' }).click()
  await fits('anfrage')
  await page.goto(`/federation?bereich=lending&leihe=${loanId}`)
  await dialog(page, 'Personal für Lichtverleih Süd').getByLabel('Lichttechniker 1').scrollIntoViewIfNeeded()
  await fits('zusage')
  await page.goto('/calendar')
  await page.getByRole('button', { name: 'Nächster Monat' }).click()
  await expect(page.locator('.projectBar').first()).toBeVisible()
  await expect(page.locator('.calendarCard')).toHaveCSS('opacity', '1')
  await fits('kalender')
})
