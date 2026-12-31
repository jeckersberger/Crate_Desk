import { pick } from '../picker.fixture'
import { expect, test, type Page } from '@playwright/test'

const suffix = Date.now().toString(36)
const customer = `Testkunde ${suffix}`
const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10)

/** Meldet sich über die Oberfläche an und sammelt jede fehlgeschlagene Anfrage. */
async function signIn(page: Page) {
  const failures: string[] = []
  page.on('response', response => { if (response.status() >= 400) failures.push(`${response.status()} ${response.request().method()} ${new URL(response.url()).pathname}`) })
  page.on('pageerror', error => failures.push(String(error)))
  await page.addInitScript(() => localStorage.setItem('cratedesk_onboarding_done', 'true'))
  await page.goto('/login')
  await page.getByLabel('Firmenkennung').fill(process.env.TEST_TENANT!)
  await page.getByLabel('Benutzername oder E-Mail').fill(process.env.TEST_EMAIL!)
  await page.getByLabel('Passwort', { exact: true }).fill(process.env.TEST_PASSWORD!)
  await page.getByRole('button', { name: 'Anmelden' }).click()
  await expect(page.getByRole('link', { name: 'Übersicht' }).first()).toBeVisible()
  return failures
}

test('Seiten ohne Anmeldung', async ({ page }) => {
  await page.goto('/projects')
  await expect(page).toHaveURL(/\/login/)
  await page.goto('/forgot-password')
  await expect(page.getByRole('heading', { name: 'Passwort vergessen' })).toBeVisible()
  await page.goto('/booking/kein-gueltiger-link')
  await expect(page.getByRole('heading', { name: 'CrateDesk' })).toBeVisible()
  await expect(page.getByText(/nicht gefunden|ungültig/i).first()).toBeVisible()
})

test('Falsches Passwort wird abgewiesen', async ({ page }) => {
  await page.goto('/login')
  await page.getByLabel('Firmenkennung').fill(process.env.TEST_TENANT!)
  await page.getByLabel('Benutzername oder E-Mail').fill(`niemand-${suffix}@example.test`)
  await page.getByLabel('Passwort', { exact: true }).fill('falsches-passwort')
  await page.getByRole('button', { name: 'Anmelden' }).click()
  await expect(page.getByRole('alert').first()).toBeVisible()
  await expect(page).toHaveURL(/\/login/)
})

const PAGES: [string, string][] = [
  ['/projects', 'Projekte'], ['/equipment', 'Geräte'], ['/equipment/types', 'Typen'], ['/shortages', ''], ['/contacts', 'Kontakte'], ['/quotes', 'Angebote'], ['/invoices', 'Rechnungen'], ['/expenses', ''],
  ['/crew', 'Crew'], ['/crew/availability', 'Verfügbarkeit der Crew'], ['/time-tracking', 'Zeiterfassung'], ['/my-assignments', ''], ['/warehouse', 'Lager'],
  ['/inventory', ''], ['/warehouse/transfers', ''], ['/workshop', 'Werkstatt'], ['/maintenance', ''], ['/transport', ''], ['/insurance', ''], ['/documents', ''],
  ['/scanner', ''], ['/reports', ''], ['/settings', ''],
]
test('Alle Bereiche laden ohne fehlgeschlagene Anfrage', async ({ page }) => {
  const failures = await signIn(page)
  for (const [path, title] of PAGES) {
    await page.goto(path)
    const heading = page.getByRole('main').getByRole('heading', title ? { name: title, exact: true } : {}).first()
    await expect(heading, path).toBeVisible()
    await page.waitForLoadState('networkidle')
    expect(failures, path).toEqual([])
  }
})

test('Kontakt, Projekt und Rechnung bis zur Zahlung', async ({ page }) => {
  const failures = await signIn(page)

  await page.goto('/contacts?new=true')
  await page.getByLabel('Firma oder Name *').fill(customer)
  for (const [label, value] of [['Straße und Hausnummer', 'Teststraße 42'], ['PLZ', '80331'], ['Ort', 'München'], ['Land', 'Deutschland']]) await page.getByLabel(label, { exact: true }).fill(value)
  await page.getByRole('button', { name: 'Speichern', exact: true }).click()
  await expect(page.getByText(customer).first()).toBeVisible()

  await page.goto('/projects/new')
  await page.getByLabel('Projektname *').fill(`Testprojekt ${suffix}`)
  await page.getByLabel('Startdatum *').fill(day(1))
  await page.getByLabel('Enddatum').fill(day(3))
  await pick(page, 'Kunde', customer)
  await page.getByRole('button', { name: 'Projekt erstellen' }).click()
  await expect(page.getByRole('heading', { name: `Testprojekt ${suffix}`, level: 1 })).toBeVisible()
  await page.reload()
  await expect(page.getByText(customer).first()).toBeVisible()

  await page.goto('/invoices/new')
  await pick(page, 'Kunde aus Kontakten', customer)
  await expect(page.locator('#customer_name')).toHaveValue(customer)
  await page.locator('#line-1-description').fill('Mischpult')
  await page.locator('#line-1-quantity').fill('2')
  await page.locator('#line-1-price').fill('100,00')
  await page.getByRole('button', { name: 'Entwurf speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Entwurf ohne Nummer' })).toBeVisible()
  // Erst der Abschluss vergibt die Nummer; danach ist die Rechnung unveränderlich.
  await page.getByRole('button', { name: 'Abschließen', exact: true }).click()
  await page.getByRole('button', { name: 'Verbindlich abschließen' }).click()
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/\d{4}-\d+/)
  await expect(page.getByRole('button', { name: 'Bearbeiten' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Zahlung erfassen' }).click()
  await expect(page.locator('#payment-amount')).toHaveValue('238,00')
  await page.getByRole('button', { name: 'Zahlung speichern' }).click()
  await expect(page.locator('.finance-ui').getByText('Bezahlt').first()).toBeVisible()
  expect(failures).toEqual([])
})

test('Mitarbeiter anlegen und wiederfinden', async ({ page }) => {
  const failures = await signIn(page)
  await page.goto('/crew/new')
  await page.getByLabel('Vorname').fill('Test')
  await page.getByLabel('Nachname').fill(`Person ${suffix}`)
  await page.getByLabel('Stundensatz in Euro').fill('35,50')
  await page.getByRole('button', { name: 'Mitarbeiter anlegen' }).click()
  await expect(page).toHaveURL(/\/crew$/)
  await page.getByText(`Test Person ${suffix}`).first().click()
  await expect(page.getByRole('heading', { name: `Test Person ${suffix}` })).toBeVisible()
  await expect(page.getByText(/35,50/).first()).toBeVisible()
  expect(failures).toEqual([])
})
