import { expect, test } from '@playwright/test'
import { alex, assignmentRow, bookingToken, crewFixture, gala, kim, memberRow, stadtfest } from './crew-work.fixture'
import { userId } from './platform.fixture'

const duty = '44444444-4444-4444-8444-444444444444', other = '55555555-5555-4555-8555-555555555555'
const crewTab = `/projects/${stadtfest}?tab=crew`

test('user answers only the own assignments, linked by account', async ({ page }) => {
  // Gleiche E-Mail wie das Konto, aber nicht verknüpft: darf keine Rolle spielen.
  const state = await crewFixture(page, 'user', {
    members: [memberRow(kim, 'Kim', { user_id: userId }), memberRow(alex, 'Alex', { email: 'plattform@example.invalid' })],
    assignments: [assignmentRow(duty, kim), assignmentRow(other, kim, { project_id: gala }), assignmentRow('66666666-6666-4666-8666-666666666666', alex, { role: 'Rigger' })],
  })
  await page.goto('/my-assignments')
  const first = page.getByRole('article', { name: 'Einsatz Stadtfest' }), second = page.getByRole('article', { name: 'Einsatz Gala' })
  await expect(first).toContainText('10.10.2099 – 11.10.2099')
  await expect(page.getByText('Rigger')).toHaveCount(0)
  await first.getByLabel('Nachricht (optional)').fill('Komme ab 8 Uhr')
  await first.getByRole('button', { name: 'Zusagen' }).click()
  await expect(first).toContainText('Bestätigt')
  await expect(first).toContainText('Komme ab 8 Uhr')
  await second.getByRole('button', { name: 'Absagen' }).click()
  await page.getByText('Vergangene und abgesagte Einsätze (1)').click()
  await expect(second).toContainText('Abgesagt')
  await page.reload()
  await expect(first).toContainText('Bestätigt')
  await expect(first.getByRole('button')).toHaveCount(0)
  await expect(page.getByRole('region', { name: 'Meine Zeiterfassung' }).getByRole('button', { name: 'Zeit starten' })).toBeVisible()
  expect(state.writes).toEqual([
    { call: `POST /api/v1/crew/me/assignments/${duty}/response`, body: { status: 'accepted', message: 'Komme ab 8 Uhr' } },
    { call: `POST /api/v1/crew/me/assignments/${other}/response`, body: { status: 'declined', message: '' } },
  ])
  // Der Dienst filtert; die Seite lädt weder die Crew noch fremde Einsätze.
  expect(state.reads).not.toContain('/api/v1/crew')
  expect(state.reads.filter(call => call.startsWith('/api/v1/crew-assignments') && !call.includes(`crew_member_id=${kim}`))).toEqual([])
})

test('viewer sees the own assignments without buttons', async ({ page }) => {
  await crewFixture(page, 'viewer', { assignments: [assignmentRow(duty, kim)] })
  await page.goto('/my-assignments')
  await expect(page.getByRole('article', { name: 'Einsatz Stadtfest' })).toBeVisible()
  for (const name of ['Zusagen', 'Absagen', 'Zeit starten', 'Zeit nachtragen']) await expect(page.getByRole('button', { name })).toHaveCount(0)
})

test('manager plans a position, sees the costs and changes the status', async ({ page }) => {
  const state = await crewFixture(page, 'manager')
  await page.goto(crewTab)
  await page.getByRole('button', { name: '+ Position hinzufügen' }).click()
  const dialog = page.getByRole('dialog', { name: 'Crew-Position hinzufügen' })
  await expect(dialog.getByLabel('Von')).toHaveValue('2099-10-10')
  await dialog.getByLabel('Crew-Mitglied').selectOption({ label: 'Kim Test (Techniker)' })
  await dialog.getByLabel('Position').selectOption('Rigger')
  await dialog.getByLabel('Geplante Stunden').fill('7.5')
  await dialog.getByRole('button', { name: 'Hinzufügen' }).click()
  await expect(dialog).toHaveCount(0)
  const row = page.getByRole('row', { name: /Kim Test/ })
  // 7,5 Stunden zu 35,50 Euro.
  await expect(row).toContainText('266,25')
  await row.getByLabel('Status ändern: Kim Test').selectOption({ label: 'Bestätigt' })
  await expect(row.locator('.assignment-status')).toHaveText('Bestätigt')
  await expect(row.getByRole('button', { name: 'Buchungsanfrage senden' })).toHaveCount(0)
  await page.reload()
  await expect(row.locator('.assignment-status')).toHaveText('Bestätigt')
  expect(state.writes[0]).toEqual({ call: `POST /api/v1/crew/${kim}/assignments`, body: { project_id: stadtfest, role: 'Rigger', start_date: '2099-10-10', end_date: '2099-10-11', hours_planned: 7.5 } })
  expect(state.writes[1].body).toEqual({ status: 'confirmed' })
})

test('a second assignment on the same day needs a confirmation, an exact time does not', async ({ page }) => {
  const state = await crewFixture(page, 'manager', { assignments: [assignmentRow(duty, kim, { project_id: gala })] })
  await page.goto(crewTab)
  const dialog = page.getByRole('dialog', { name: 'Crew-Position hinzufügen' })
  const open = async () => {
    await page.getByRole('button', { name: '+ Position hinzufügen' }).click()
    await dialog.getByLabel('Crew-Mitglied').selectOption({ label: 'Kim Test (Techniker)' })
    await dialog.getByLabel('Position').selectOption('Rigger')
  }
  await open()
  await dialog.getByRole('button', { name: 'Hinzufügen' }).click()
  await expect(dialog.getByRole('alert')).toContainText('schon eingeteilt')
  await dialog.getByRole('button', { name: 'Trotzdem einteilen' }).click()
  await expect(dialog).toHaveCount(0)
  expect(state.writes.at(-1)!.body).toMatchObject({ start_date: '2099-10-10', allow_overlap: true })

  await open()
  await dialog.getByLabel('Uhrzeit für den Beginn').fill('08:00')
  await dialog.getByLabel('Uhrzeit für das Ende').fill('12:30')
  await dialog.getByLabel('Ort').fill('Halle 2')
  await dialog.getByRole('button', { name: 'Hinzufügen' }).click()
  await expect(dialog).toHaveCount(0)
  expect(state.writes.at(-1)!.body).toEqual({ project_id: stadtfest, role: 'Rigger', hours_planned: 0, place: 'Halle 2', starts_at: '2099-10-10T06:00:00Z', ends_at: '2099-10-11T10:30:00Z' })
})

test('booking request warns about conflicts and sends the invitation', async ({ page }) => {
  const state = await crewFixture(page, 'manager', {
    assignments: [assignmentRow(duty, kim), assignmentRow(other, kim, { project_id: gala })],
    absences: [{ id: other, crew_member_id: kim, block_type: 'vacation', start_date: '2099-10-11', end_date: '2099-10-15', notes: '' }],
  })
  await page.goto(crewTab)
  const row = page.getByRole('row', { name: /Kim Test/ })
  await row.getByRole('button', { name: 'Buchungsanfrage senden' }).click()
  await expect(row.getByRole('alert')).toContainText('Urlaub, 11.10.2099 – 15.10.2099')
  await expect(row.getByRole('alert')).toContainText('Gala, 10.10.2099 – 11.10.2099')
  await row.getByPlaceholder('Nachricht (optional)').fill('Bitte bis Freitag bestätigen.')
  await row.getByRole('button', { name: 'Trotzdem anfragen' }).click()
  await expect(page.locator('.crew-notice')).toContainText('kim@example.invalid')
  await expect(row).toContainText('Anfrage offen')
  await expect(row.getByRole('button', { name: /anfragen|Buchungsanfrage/ })).toHaveCount(0)
  expect(state.writes).toEqual([{ call: 'POST /api/v1/crew-booking-requests', body: { assignment_id: duty, project_name: 'Stadtfest', location: 'Marktplatz', message: 'Bitte bis Freitag bestätigen.' } }])
  expect(state.mails[0].to).toBe('kim@example.invalid')
  expect(state.mails[0].html_body).toContain(`/booking/${bookingToken}`)
  expect(state.mails[0].html_body).toContain('10.10.2099 bis 11.10.2099')
})

test('a failed invitation mail keeps the request and offers the link', async ({ page }) => {
  await crewFixture(page, 'manager', {
    assignments: [assignmentRow(duty, kim)], reject: { 'POST /api/v1/email/send': { status: 422, error: { code: 'EMAIL_NOT_CONFIGURED', message: 'Es ist kein E-Mail-Versand eingerichtet.' } } },
  })
  await page.goto(crewTab)
  const row = page.getByRole('row', { name: /Kim Test/ })
  await row.getByRole('button', { name: 'Buchungsanfrage senden' }).click()
  await row.getByRole('button', { name: 'Senden', exact: true }).click()
  await expect(page.locator('.crew-notice')).toContainText('Es ist kein E-Mail-Versand eingerichtet.')
  await expect(page.getByRole('button', { name: 'Antwortlink kopieren' })).toBeVisible()
  await expect(row).toContainText('Anfrage offen')
})

test('user reads the project crew without costs and controls', async ({ page }) => {
  await crewFixture(page, 'user', { assignments: [assignmentRow(duty, kim)] })
  await page.goto(crewTab)
  await expect(page.getByRole('row', { name: /Kim Test/ })).toContainText('Geplant')
  await expect(page.getByText('Geplante Kosten')).toHaveCount(0)
  await expect(page.getByLabel(/Status ändern/)).toHaveCount(0)
  for (const name of ['+ Position hinzufügen', 'Buchungsanfrage senden']) await expect(page.getByRole('button', { name })).toHaveCount(0)
})

for (const { name, button, status, code, heading } of [
  { name: 'records an acceptance', button: 'Zusagen', status: 'accepted', code: 200, heading: 'Antwort erfasst' },
  { name: 'shows that the request was withdrawn meanwhile', button: 'Absagen', status: 'withdrawn', code: 409, heading: 'Anfrage nicht mehr offen' },
]) test(`public booking link ${name}`, async ({ page }) => {
  let current = 'pending', body: unknown
  await page.route('**/api/v1/crew-booking-requests/**', route => {
    if (route.request().url().endsWith('/details')) return route.fulfill({ json: { data: {
      project_name: 'Stadtfest', project_dates: '2099-10-10 – 2099-10-11', role: 'Tontechnik', location: 'Marktplatz', message: 'Bitte bestätigen.', freelancer_name: 'Kim Test', status: current,
    }, error: null } })
    body = route.request().postDataJSON()
    current = status
    return route.fulfill({ status: code, json: code === 200 ? { data: { status }, error: null } : { data: null, error: { code: 'BOOKING_WITHDRAWN', message: 'Die Anfrage wurde zurückgezogen.' } } })
  })
  await page.goto(`/booking/${bookingToken}`)
  await expect(page.getByText('10.10.2099 – 11.10.2099')).toBeVisible()
  await page.getByRole('button', { name: button }).click()
  await expect(page.getByRole('heading', { name: heading })).toBeVisible()
  await expect(page.getByRole('button')).toHaveCount(0)
  expect(body).toEqual({ status: button === 'Zusagen' ? 'accepted' : 'declined', message: '' })
})

for (const [status, message] of [[404, 'Die Buchungsanfrage wurde nicht gefunden.'], [410, 'Die Buchungsanfrage ist abgelaufen.']] as const) test(`public booking link answers ${status} with a final message`, async ({ page }) => {
  let calls = 0
  await page.route('**/api/v1/crew-booking-requests/**', route => {
    calls++
    return route.fulfill({ status, json: { data: null, error: { code: 'BOOKING', message } } })
  })
  await page.goto(`/booking/${bookingToken}`)
  await expect(page.getByRole('alert')).toHaveText(message)
  await expect(page.getByRole('button')).toHaveCount(0)
  expect(calls).toBeLessThanOrEqual(2)
})
