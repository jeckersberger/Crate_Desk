import { pick } from './picker.fixture'
import { expect, test } from '@playwright/test'
import { alex, assignmentRow, crewFixture, entryRow, gala, kim, memberRow } from './crew-work.fixture'

const duty = '44444444-4444-4444-8444-444444444444', entry = '55555555-5555-4555-8555-555555555555'

test('timer lives on the server: start, reload, break, stop', async ({ page }) => {
  const state = await crewFixture(page, 'manager', { assignments: [assignmentRow(duty, kim)] })
  await page.goto(`/crew/${kim}`)
  const timer = page.getByRole('region', { name: 'Zeiterfassung' })
  await timer.getByLabel('Einsatz').selectOption({ label: 'Stadtfest · Tontechniker · 10.10.2099 – 11.10.2099' })
  await timer.getByLabel('Tätigkeit').fill('Aufbau')
  await timer.getByRole('button', { name: 'Zeit starten' }).click()
  await expect(timer.getByRole('timer')).toHaveText(/^00:00:0\d$/)

  // Neuer Browserstart: nur die Anmeldung bleibt, der Stand kommt vom Server.
  state.entries[0].check_in_time = new Date(Date.now() - 3_600_000).toISOString()
  await page.reload()
  await expect(timer.getByRole('timer')).toHaveText(/^01:00:\d\d$/)
  await expect(timer.getByText('Stadtfest · Aufbau')).toBeVisible()
  await expect(timer.getByRole('button', { name: 'Zeit starten' })).toHaveCount(0)

  await timer.getByRole('button', { name: 'Pause' }).click()
  await expect(timer.getByText(/^Pause seit \d\d:\d\d Uhr$/)).toBeVisible()
  await timer.getByRole('button', { name: 'Weiterarbeiten' }).click()
  await expect(timer.getByText(/^Läuft seit /)).toBeVisible()
  await timer.getByRole('button', { name: 'Stoppen' }).click()
  await expect(timer.getByRole('button', { name: 'Zeit starten' })).toBeVisible()
  expect(state.writes).toEqual([
    { call: 'POST /api/v1/crew/time-tracking/check-in', body: { crew_member_id: kim, assignment_id: duty, project_id: null, activity: 'Aufbau', notes: '' } },
    { call: 'POST /api/v1/crew/time-tracking/break-start', body: { crew_member_id: kim } },
    { call: 'POST /api/v1/crew/time-tracking/break-end', body: { crew_member_id: kim } },
    { call: 'POST /api/v1/crew/time-tracking/check-out', body: { crew_member_id: kim } },
  ])
})

test('a second start shows the running timer instead of a second one', async ({ page }) => {
  const state = await crewFixture(page, 'manager')
  await page.goto(`/crew/${alex}`)
  const timer = page.getByRole('region', { name: 'Zeiterfassung' })
  await expect(timer.getByRole('button', { name: 'Zeit starten' })).toBeVisible()
  state.entries.push(entryRow(entry, alex, { status: 'active', check_in_time: new Date().toISOString(), check_out_time: undefined, duration_minutes: undefined, break_seconds: 0, break_minutes: 0 }))
  await timer.getByRole('button', { name: 'Zeit starten' }).click()
  await expect(timer.getByRole('timer')).toBeVisible()
  expect(state.entries).toHaveLength(1)
})

test('a forgotten timer asks for the real end', async ({ page }) => {
  const start = new Date(Date.now() - 30 * 3_600_000)
  start.setSeconds(0, 0)
  const state = await crewFixture(page, 'manager', { entries: [entryRow(entry, kim, { status: 'active', check_in_time: start.toISOString(), check_out_time: undefined, duration_minutes: undefined, break_seconds: 0, break_minutes: 0 })] })
  await page.goto('/time-tracking')
  await page.getByRole('region', { name: 'Meine Zeiterfassung' }).getByRole('button', { name: 'Stoppen' }).click()
  const dialog = page.getByRole('dialog', { name: 'Tatsächliches Ende eintragen' })
  expect(state.writes).toEqual([])
  const end = new Date(start.getTime() + 8 * 3_600_000), pad = (value: number) => String(value).padStart(2, '0')
  await dialog.getByLabel('Ende').fill(`${end.getFullYear()}-${pad(end.getMonth() + 1)}-${pad(end.getDate())}T${pad(end.getHours())}:${pad(end.getMinutes())}`)
  await dialog.getByLabel('Pause in Minuten').fill('45')
  await dialog.getByRole('button', { name: 'Zeit beenden' }).click()
  await expect(dialog).toHaveCount(0)
  expect(state.writes).toEqual([{ call: 'POST /api/v1/crew/time-tracking/check-out', body: { crew_member_id: kim, check_out_time: end.toISOString(), break_minutes: 45 } }])
})

test('manager adds, corrects with history, cancels, sums and exports', async ({ page }) => {
  const state = await crewFixture(page, 'manager', { entries: [entryRow(entry, kim)] })
  await page.route('**/time-tracking/export?**', route => {
    state.reads.push(new URL(route.request().url()).search)
    return route.fulfill({ body: '\uFEFFTag;Person\r\n', headers: { 'content-type': 'text/csv; charset=utf-8', 'content-disposition': 'attachment; filename="arbeitszeiten.csv"' } })
  })
  await page.goto('/time-tracking')
  await page.getByLabel('Von').fill('2026-09-01')
  await page.getByLabel('Bis').fill('2026-09-30')
  const row = page.getByRole('row', { name: /Kim Test/ })
  await expect(row).toContainText('Stadtfest')
  await expect(row).toContainText('8:00 h')

  await row.getByRole('button', { name: 'Korrigieren' }).click()
  const correction = page.getByRole('dialog', { name: 'Zeiteintrag korrigieren: Kim Test' })
  await correction.getByLabel('Pause in Minuten').fill('60')
  await pick(correction, 'Projekt', 'Gala')
  await correction.getByLabel('Grund der Korrektur').fill('Pause vergessen')
  await correction.getByRole('button', { name: 'Korrektur speichern' }).click()
  await expect(correction).toHaveCount(0)
  // Unveränderte Zeiten behalten ihre Sekunden.
  expect(state.writes.at(-1)).toEqual({ call: `PUT /api/v1/crew/time-tracking/entries/${entry}`, body: {
    assignment_id: null, project_id: gala, activity: 'Aufbau', check_in_time: '2026-09-28T06:00:12Z', check_out_time: '2026-09-28T14:30:12Z', break_minutes: 60, notes: '', reason: 'Pause vergessen',
  } })

  await row.getByRole('button', { name: 'Verlauf' }).click()
  const history = page.getByRole('list', { name: 'Verlauf des Zeiteintrags' }).getByRole('listitem').first()
  await expect(history).toContainText('Korrigiert')
  await expect(history).toContainText('Grund: Pause vergessen')
  await expect(history).toContainText('Pause: 30 min → 60 min')
  await expect(history).toContainText('Projekt: Stadtfest → Gala')
  await page.getByRole('button', { name: 'Dialog schließen' }).click()

  await page.getByRole('button', { name: 'Zeit nachtragen' }).click()
  const added = page.getByRole('dialog', { name: 'Arbeitszeit nachtragen' })
  await added.getByLabel('Person').selectOption({ label: 'Alex Test' })
  await added.getByLabel('Beginn').fill('2026-09-29T08:00')
  await added.getByLabel('Ende').fill('2026-09-29T07:00')
  await added.getByLabel('Tätigkeit').fill('Abbau')
  await added.evaluate(node => node.querySelector('form')!.noValidate = true)
  await added.getByRole('button', { name: 'Nachtragen' }).click()
  await expect(added.getByRole('alert')).toHaveText('Das Ende muss nach dem Beginn liegen.')
  await added.getByLabel('Ende').fill('2026-09-29T12:00')
  await added.getByRole('button', { name: 'Nachtragen' }).click()
  await expect(added).toHaveCount(0)
  await expect(page.getByRole('row', { name: /Alex Test/ })).toContainText('4:00 h')

  await page.getByRole('tab', { name: 'Summen' }).click()
  await expect(page.getByRole('region', { name: 'Je Person' }).getByRole('row', { name: /Alex Test/ })).toContainText('4:00 h')
  await expect(page.getByRole('region', { name: 'Je Projekt' })).toContainText('Gala')
  await expect(page.getByRole('region', { name: 'Je Projekt' })).toContainText('Ohne Projekt')

  await page.getByRole('tab', { name: 'Einträge' }).click()
  await row.getByRole('button', { name: 'Stornieren' }).click()
  const cancel = page.getByRole('dialog', { name: 'Zeiteintrag stornieren' })
  await cancel.getByLabel('Grund').fill('Doppelt')
  await cancel.getByRole('button', { name: 'Stornieren' }).click()
  await expect(row).toContainText('Storniert')
  await expect(row.getByRole('button', { name: 'Korrigieren' })).toHaveCount(0)

  await page.getByLabel('Person').selectOption({ label: 'Kim Test' })
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: 'CSV exportieren' }).click()
  expect((await download).suggestedFilename()).toBe('arbeitszeiten.csv')
  expect(state.reads.at(-1)).toBe(`?from=2026-09-01&to=2026-09-30&member_id=${kim}`)
})

test('user sees and edits only the own time, viewer only reads', async ({ page }) => {
  const state = await crewFixture(page, 'user', { entries: [entryRow(entry, kim)] })
  await page.goto('/time-tracking')
  await expect(page.getByRole('button', { name: 'Zeit nachtragen' })).toBeVisible()
  await expect(page.getByRole('row', { name: /8:00 h/ }).getByRole('button', { name: 'Korrigieren' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Stornieren' })).toHaveCount(0)
  await expect(page.getByLabel('Person')).toHaveCount(0)
  const own = state.reads.filter(call => call.includes('/time-tracking/entries?'))
  expect(own.length).toBeGreaterThan(0)
  expect(own.every(call => call.includes(`member_id=${kim}`))).toBe(true)
  // Fremde Personenseite: keine Arbeitszeit, kein Stundensatz, keine Abfrage.
  await page.goto(`/crew/${alex}`)
  await expect(page.getByRole('heading', { name: 'Alex Test' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Zeiterfassung' })).toHaveCount(0)
  await expect(page.getByText('Stundensatz')).toHaveCount(0)
  expect(state.reads.some(call => call.includes(`active/${alex}`))).toBe(false)
})

test('viewer has no write controls, an unlinked account gets an explanation', async ({ page }) => {
  const state = await crewFixture(page, 'viewer', { entries: [entryRow(entry, kim)] })
  await page.goto('/time-tracking')
  await expect(page.getByRole('row', { name: /8:00 h/ })).toBeVisible()
  for (const name of ['Zeit starten', 'Zeit nachtragen', 'Korrigieren', 'Stornieren']) await expect(page.getByRole('button', { name })).toHaveCount(0)
  state.members = [memberRow(alex, 'Alex')]
  await page.reload()
  await expect(page.getByText('Diesem Benutzerkonto ist kein Crew-Mitglied zugeordnet.')).toBeVisible()
  expect(state.writes).toEqual([])
})

test('failed loading shows the message and can be repeated', async ({ page }) => {
  const path = 'GET /api/v1/crew/time-tracking/entries'
  const state = await crewFixture(page, 'manager', { entries: [entryRow(entry, kim)], reject: { [path]: { status: 500, error: { code: 'INTERNAL', message: 'pq: boom' } } } })
  await page.goto('/time-tracking')
  const alert = page.getByRole('alert')
  await expect(alert).toContainText('Der Server hat die Anfrage nicht verarbeitet.')
  await expect(alert).not.toContainText('pq')
  delete state.reject[path]
  await alert.getByRole('button', { name: 'Erneut laden' }).click()
  await expect(page.getByRole('row', { name: /Kim Test/ })).toBeVisible()
})
