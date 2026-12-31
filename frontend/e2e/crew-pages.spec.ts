import { expect, test } from '@playwright/test'
import { alex, assignmentRow, crewFixture, entryRow, kim } from './crew-work.fixture'

const duty = '44444444-4444-4444-8444-444444444444', entry = '55555555-5555-4555-8555-555555555555'
/** Ein Montag, damit die Woche feststeht. */
const monday = new Date('2026-09-28T10:00:00')

test('manager creates and edits a member, the rate is stored in cents', async ({ page }) => {
  const state = await crewFixture(page, 'manager')
  await page.goto('/crew')
  await page.getByRole('link', { name: 'Neuer Mitarbeiter' }).click()
  const form = page.getByRole('form', { name: 'Crew-Mitglied' })
  await form.getByLabel('Vorname').fill('Jörg')
  await form.getByLabel('Nachname').fill('Müller')
  await form.getByLabel('Rolle').selectOption('driver')
  await form.getByLabel('Stundensatz in Euro').fill('28,755')
  await form.getByRole('button', { name: 'Mitarbeiter anlegen' }).click()
  await expect(form.getByRole('alert')).toBeVisible()
  expect(state.writes).toEqual([])
  await form.getByLabel('Stundensatz in Euro').fill('28,75')
  await form.getByLabel('Fähigkeiten').fill('Führerschein C, Stapler')
  await form.getByRole('button', { name: 'Mitarbeiter anlegen' }).click()
  await expect(page).toHaveURL(/\/crew$/)
  expect(state.writes[0].body).toEqual({ first_name: 'Jörg', last_name: 'Müller', email: '', phone: '', role: 'driver', notes: '', hourly_rate: 2875, skills: ['Führerschein C', 'Stapler'] })

  await page.getByRole('link', { name: 'Jörg Müller' }).click()
  await expect(page.getByText('28,75 € je Stunde')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Löschen', exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'Bearbeiten' }).click()
  const edit = page.getByRole('dialog', { name: 'Jörg Müller bearbeiten' })
  await expect(edit.getByLabel('Stundensatz in Euro')).toHaveValue('28,75')
  await edit.getByLabel('Aktiv und einplanbar').uncheck()
  await edit.getByRole('button', { name: 'Speichern' }).click()
  await expect(edit).toHaveCount(0)
  await page.reload()
  await expect(page.getByText('Fahrer · Stillgelegt')).toBeVisible()
  expect(state.writes[1].body).toMatchObject({ is_active: false, hourly_rate: 2875 })
})

test('qualifications are added and deleted', async ({ page }) => {
  const state = await crewFixture(page, 'manager')
  await page.goto(`/crew/${kim}`)
  const card = page.getByRole('region', { name: 'Qualifikationen' })
  await card.getByRole('button', { name: 'Qualifikation hinzufügen' }).click()
  await card.getByLabel('Bezeichnung').fill('Staplerschein')
  await card.getByLabel('Gültig bis').fill('2020-01-31')
  await card.getByRole('button', { name: 'Speichern' }).click()
  await expect(card).toContainText('Abgelaufen')
  await expect(card).toContainText('Gültig bis 31.01.2020')
  await card.getByRole('button', { name: 'Staplerschein löschen' }).click()
  await page.getByRole('dialog', { name: 'Qualifikation löschen' }).getByRole('button', { name: 'Löschen', exact: true }).click()
  await expect(card).toContainText('Keine Qualifikationen eingetragen')
  expect(state.writes.map(write => write.call.split(' ')[0])).toEqual(['POST', 'DELETE'])
})

test('absences are entered and removed in the calendar', async ({ page }) => {
  await page.clock.setFixedTime(monday)
  const state = await crewFixture(page, 'manager', { assignments: [assignmentRow(duty, alex, { status: 'confirmed', start_date: '2026-09-30', end_date: '2026-10-01' })] })
  await page.goto('/crew/availability')
  await expect(page.getByRole('button', { name: 'Alex Test, Mittwoch, 30. September 2026: Im Einsatz' })).toBeVisible()
  await page.getByRole('button', { name: 'Kim Test, Dienstag, 29. September 2026: Verfügbar' }).click()
  const dialog = page.getByRole('dialog', { name: 'Abwesenheit eintragen' })
  await dialog.getByLabel('Bis').fill('2026-10-02')
  await dialog.getByLabel('Notiz').fill('Familie')
  await dialog.getByRole('button', { name: 'Eintragen' }).click()
  await expect(dialog).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Kim Test, .*: Urlaub$/ })).toHaveCount(4)
  expect(state.writes[0]).toEqual({ call: 'POST /api/v1/crew/availability/blocks', body: { crew_member_id: kim, block_type: 'vacation', start_date: '2026-09-29', end_date: '2026-10-02', notes: 'Familie' } })
  await page.getByRole('button', { name: 'Monat', exact: true }).click()
  await expect(page.getByRole('button', { name: /^Kim Test, .*: Urlaub$/ })).toHaveCount(4)
  await page.getByRole('button', { name: /^Kim Test, Freitag, 2\. Oktober 2026: Urlaub$/ }).click()
  await page.getByRole('dialog', { name: 'Abwesenheit von Kim Test' }).getByRole('button', { name: 'Abwesenheit entfernen' }).click()
  await expect(page.getByRole('button', { name: /: Urlaub$/ })).toHaveCount(0)
})

test('user sees neither reason nor controls in the calendar', async ({ page }) => {
  await page.clock.setFixedTime(monday)
  await crewFixture(page, 'user', { absences: [{ id: entry, crew_member_id: alex, block_type: 'sick', start_date: '2026-09-28', end_date: '2026-09-28', notes: 'Grippe' }] })
  await page.goto('/crew/availability')
  await expect(page.getByRole('img', { name: 'Alex Test, Montag, 28. September 2026: Nicht verfügbar' })).toBeVisible()
  await expect(page.getByText(/Krank|Grippe/)).toHaveCount(0)
  await expect(page.getByRole('button', { name: /Abwesenheit|Alex Test/ })).toHaveCount(0)
})

for (const scheme of ['dark', 'light'] as const) test(`pages fit 390 px, ${scheme}`, async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 })
  await page.addInitScript(dark => localStorage.setItem('theme-storage', JSON.stringify({ version: 0, state: { isDarkMode: dark, hasExplicitChoice: true } })), scheme === 'dark')
  await crewFixture(page, 'manager', {
    assignments: [assignmentRow(duty, kim)], entries: [entryRow(entry, kim)],
    absences: [{ id: entry, crew_member_id: alex, block_type: 'training', start_date: '2026-01-01', end_date: '2099-12-31', notes: '' }],
  })
  const pages: [string, string, string][] = [
    ['crew', '/crew', 'Crew'], ['person', `/crew/${kim}`, 'Kim Test'], ['neu', '/crew/new', 'Neuer Mitarbeiter'], ['verfuegbarkeit', '/crew/availability', 'Verfügbarkeit der Crew'],
    ['einsaetze', '/my-assignments', 'Meine Einsätze'], ['zeiten', '/time-tracking', 'Zeiterfassung'],
  ]
  for (const [name, path, heading] of pages) {
    await page.goto(path)
    await expect(page.getByRole('heading', { name: heading, exact: true }).first()).toBeVisible()
    await expect(page.getByText(/wird geladen|werden geladen/)).toHaveCount(0)
    const shots = process.env.CREW_SHOTS
    if (shots) await page.screenshot({ path: `${shots}/crew-${name}-390-${scheme}.png`, fullPage: true })
    // Das Layout schneidet Überstehendes ab, deshalb zählt der rechte Rand jeder Karte und jedes Bedienelements außerhalb scrollbarer Tabellen.
    expect(await page.evaluate(() => [...document.querySelectorAll<HTMLElement>('main section, main input, main select, main button, main article')]
      .filter(node => !node.closest('.module-table-wrap, .crew-table-wrapper') && node.getBoundingClientRect().right > window.innerWidth).map(node => node.outerHTML.slice(0, 120))), path).toEqual([])
    if (shots) {
      await page.setViewportSize({ width: 1440, height: 900 })
      await page.screenshot({ path: `${shots}/crew-${name}-1440-${scheme}.png`, fullPage: true })
      await page.setViewportSize({ width: 390, height: 844 })
    }
  }
})
