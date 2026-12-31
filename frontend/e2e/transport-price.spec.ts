import { test, expect } from '@playwright/test'
import { finance, id, ids } from './finance.fixture'
import { fixture, last, project, tourId, tourRow, truck, van, vehicleRow } from './transport.fixture'

const vehicles = () => [vehicleRow(van, 'Sprinter', { km_rate_cents: 80 }), vehicleRow(truck, 'Atego', { type: 'truck', km_rate_cents: 140 })]

test('neue Tour: Adressen, Strecke und Preis kommen von selbst und bleiben änderbar', async ({ page }) => {
  const state = await fixture(page, { vehicles: vehicles(), routes: true })
  await page.goto(`/transport/new-tour?project_id=${project}`)
  await expect(page.getByLabel('Abholadresse')).toHaveValue('Lagerweg 1, 90402 Nürnberg')
  await expect(page.getByLabel('Lieferadresse')).toHaveValue('Festplatz 5, 91522 Ansbach')
  await page.getByLabel('Tourart').selectOption('pickup')
  await expect(page.getByLabel('Lieferadresse')).toHaveValue('Lagerweg 1, 90402 Nürnberg')
  await page.getByLabel('Tourart').selectOption('delivery')
  await page.getByLabel('Fahrzeug').selectOption(van)
  await expect(page.getByLabel('Einfache Strecke (km)')).toHaveValue('45,3')
  await expect(page.getByLabel('Preis je km (€ netto)')).toHaveValue('0,80')
  await expect(page.getByText('90,6 km × 0,80 € = 72,48 € netto')).toBeVisible()
  await expect(page.getByText('Eine Adresse wurde nur ungefähr gefunden.', { exact: false })).toBeVisible()
  await expect(page.getByText('OpenStreetMap', { exact: false })).toBeVisible()
  expect(await page.getByRole('link', { name: 'In Google Maps öffnen' }).getAttribute('href')).toContain('destination=Festplatz+5%2C+91522+Ansbach')

  // Ein Lkw nimmt eine andere Strecke und hat einen anderen Preis.
  await page.getByLabel('Fahrzeug').selectOption(truck)
  await expect(page.getByLabel('Preis je km (€ netto)')).toHaveValue('1,40')
  await expect(page.getByLabel('Einfache Strecke (km)')).toHaveValue('51,2')
  expect(last(state).body).toEqual({ from: 'Lagerweg 1, 90402 Nürnberg', to: 'Festplatz 5, 91522 Ansbach', truck: true })

  // Eigene Angaben gelten, auch nach einem Fahrzeugwechsel.
  await page.getByLabel('Einfache Strecke (km)').fill('50')
  await page.getByLabel('Preis je km (€ netto)').fill('1,1')
  await page.getByLabel('Fahrzeug').selectOption(van)
  await page.getByLabel('Hin- und Rückfahrt berechnen').uncheck()
  await expect(page.getByLabel('Preis je km (€ netto)')).toHaveValue('1,1')
  await page.getByLabel('Abfahrt *').fill('2026-10-01T08:00')
  await page.getByLabel('Ankunft *').fill('2026-10-01T12:00')
  await page.getByRole('button', { name: 'Tour anlegen' }).click()
  await expect(page.getByRole('heading', { name: 'Preis für den Kunden' })).toBeVisible()
  await expect(page.getByText('55,00 € netto')).toBeVisible()
  const { body } = last(state)
  expect(body).toMatchObject({ distance_km: 50, round_trip: false, km_rate_cents: 110, billable: true, pickup_address: 'Lagerweg 1, 90402 Nürnberg' })
  expect(body).not.toHaveProperty('route_minutes')
})

test('ohne Routendienst werden Kilometer von Hand eingetragen; nichts wird abgefragt', async ({ page }) => {
  const state = await fixture(page, { vehicles: vehicles(), tours: [tourRow(tourId, { vehicle_id: van, status: 'completed', km_start: 5000, km_end: 5095, pickup_address: 'Lager', delivery_address: 'Halle' })] })
  await page.goto(`/transport/tours/${tourId}`)
  await expect(page.getByText('Es fehlt noch die Strecke.')).toBeVisible()
  await expect(page.getByText('Erscheint nicht auf Angebot oder Rechnung.', { exact: false })).toBeVisible()
  await page.getByRole('button', { name: 'Preis bearbeiten' }).click()
  await expect(page.getByRole('button', { name: 'Strecke berechnen' })).toHaveCount(0)
  await page.getByLabel('Einfache Strecke (km)').fill('12,34')
  await expect(page.getByText('Bitte Kilometer bis 20.000', { exact: false })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Preis speichern' })).toBeDisabled()
  await page.getByRole('button', { name: 'Gefahrene 95 km übernehmen' }).click()
  await page.getByRole('button', { name: 'Preis speichern' }).click()
  await expect(page.getByText('76,00 € netto')).toBeVisible()
  await expect.poll(() => last(state)?.method).toBe('PATCH')
  expect(last(state)).toEqual({ method: 'PATCH', path: `/api/v1/transport-orders/${tourId}/pricing`, body: { distance_km: 95, round_trip: false, km_rate_cents: 80, billable: true } })
  await page.getByRole('button', { name: 'Preis bearbeiten' }).click()
  await page.getByLabel('Dem Kunden berechnen').uncheck()
  await page.getByRole('button', { name: 'Preis speichern' }).click()
  await expect(page.getByText('Diese Fahrt wird dem Kunden nicht berechnet.')).toBeVisible()
  expect(state.writes.some(write => write.path.endsWith('/route'))).toBe(false)
})

test('eine geänderte Adresse berechnet die Strecke neu, ein Fehler lässt Handeingabe zu', async ({ page }) => {
  const state = await fixture(page, { vehicles: vehicles(), routes: true, tours: [tourRow(tourId, { vehicle_id: van, pickup_address: 'Lagerweg 1, Nürnberg', delivery_address: 'Alt', distance_km: 10, route_minutes: 12, km_rate_cents: 80 })] })
  await page.goto(`/transport/tours/${tourId}`)
  await page.getByRole('button', { name: 'Bearbeiten', exact: true }).first().click()
  await expect(page.getByLabel('Einfache Strecke (km)')).toHaveValue('10')
  await page.getByLabel('Lieferadresse').fill('Nirgendwo')
  await expect(page.getByText('Die Zieladresse wurde nicht gefunden')).toBeVisible()
  await expect(page.getByLabel('Einfache Strecke (km)')).toHaveValue('')
  await page.getByLabel('Lieferadresse').fill('Festplatz 5, Ansbach')
  await expect(page.getByLabel('Einfache Strecke (km)')).toHaveValue('45,3')
  await page.getByRole('button', { name: /speichern/ }).first().click()
  await expect.poll(() => last(state)?.method).toBe('PUT')
  expect(last(state).body).toMatchObject({ distance_km: 45.3, route_minutes: 43, km_rate_cents: 80 })
})

test('Schlüssel für die Routenplanung wird geprüft gespeichert und nie angezeigt', async ({ page }) => {
  const state = await fixture(page, { role: 'admin' })
  await page.goto('/settings/route-planning')
  await expect(page.getByText('keine Namen', { exact: false })).toBeVisible()
  await page.getByLabel('Schlüssel', { exact: true }).fill('beispiel-schluessel-0001')
  await page.getByRole('button', { name: 'Prüfen und speichern' }).click()
  await expect(page.getByText('Der Schlüssel funktioniert und ist gespeichert.')).toBeVisible()
  await expect(page.getByLabel('Neuer Schlüssel')).toHaveValue('')
  expect(last(state)).toEqual({ method: 'PUT', path: '/api/v1/transport-orders/route-settings', body: { key: 'beispiel-schluessel-0001' } })
  await page.getByRole('button', { name: 'Schlüssel entfernen' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Entfernen' }).click()
  await expect(page.getByRole('heading', { name: 'Routenplanung einrichten' })).toBeVisible()
  expect(last(state).method).toBe('DELETE')
})

const trip = (values = {}) => tourRow(id('4'), { project_id: ids.project, distance_km: 45.3, km_rate_cents: 80, billed_km: 90.6, charge_cents: 7248, total_cost_cents: 3000, ...values })
const paged = (rows: unknown[]) => ({ data: rows, meta: { page: 1, per_page: 100, total: rows.length } })
/** Rechnungsmodul mit eingeschaltetem Transport. */
const withTours = (tours: unknown[], fail = false) => (_method: string, at: string) => {
  if (at === '/config/modules.enabled') return { data: ['finance', 'projects', 'warehouse', 'transport'] }
  if (at === '/transport-orders/route-settings') return { data: { configured: false } }
  if (at === '/transport-orders') return fail ? { status: 500, error: { code: 'X', message: 'Fehler' } } : paged(tours)
  if (at === '/vehicles') return { data: vehicles() }
  if (at === '/auth/branding/company') return { data: { name: 'Musterfirma', slug: 'muster', street: 'Lagerweg 1', zip: '90402', city: 'Nürnberg' } }
}

test('Rechnung aus dem Projekt enthält die Fahrt mit Kilometern und Preis, auch auf Englisch', async ({ page }) => {
  const { writes } = await finance(page, `/invoices/new?project=${ids.project}`, {}, 'admin', withTours([trip(), trip({ id: id('5'), billable: false, billed_km: null, charge_cents: null })]))
  await expect(page.getByText('Die Fahrten stehen als eigene Positionen am Ende.', { exact: false })).toBeVisible()
  const line = page.getByRole('group', { name: 'Position 2' })
  await expect(line.getByLabel('Beschreibung')).toHaveValue('Transport: Anlieferung am 01.10.2026 (Hin- und Rückfahrt, 2 × 45,3 km)')
  await expect(line.getByLabel('Menge')).toHaveValue('90,6')
  await expect(line.getByLabel('Einheit')).toHaveValue('km')
  await expect(line.getByText('Netto 72,48 €')).toBeVisible()
  await expect(page.getByRole('group', { name: 'Position 3' })).toHaveCount(0)

  await page.getByLabel('Sprache des Belegs').selectOption('en')
  await expect(line.getByLabel('Beschreibung')).toHaveValue('Transport: delivery on 1 Oct 2026 (round trip, 2 × 45.3 km)')
  await page.getByLabel('Sprache des Belegs').selectOption('de')
  await expect(line.getByLabel('Beschreibung')).toHaveValue('Transport: Anlieferung am 01.10.2026 (Hin- und Rückfahrt, 2 × 45,3 km)')
  await page.getByRole('button', { name: /Entwurf speichern|Speichern/ }).first().click()
  await expect.poll(() => writes.length).toBe(1)
  expect((writes[0].body.items as Record<string, unknown>[])[1]).toMatchObject({ quantity: 90.6, unit: 'km', unit_price: 80 })
})

test('Fahrt ohne Tour lässt sich im Angebot berechnen, eine Tour nur einmal übernehmen', async ({ page }) => {
  await finance(page, `/quotes/new?project=${ids.project}`, {}, 'admin', withTours([trip()]))
  await page.getByRole('button', { name: 'Position 2 entfernen' }).click()
  await page.getByRole('button', { name: '+ Fahrt hinzufügen' }).click()
  await page.getByRole('list', { name: 'Touren des Projekts' }).getByRole('button', { name: 'Übernehmen' }).click()
  await expect(page.getByText('Schon enthalten')).toBeVisible()
  const form = page.getByRole('group', { name: 'Fahrt berechnen' })
  await expect(form.getByLabel('Von')).toHaveValue('Lagerweg 1, 90402 Nürnberg')
  await expect(form.getByLabel('Nach')).toHaveValue('Beispielweg 1, 12345 Musterstadt')
  await form.getByLabel('Fahrzeug').selectOption(truck)
  await form.getByLabel('Einfache Strecke (km)').fill('20')
  await form.getByLabel('Hin- und Rückfahrt berechnen').uncheck()
  await page.getByRole('button', { name: 'Als Position hinzufügen' }).click()
  const line = page.getByRole('group', { name: 'Position 3' })
  await expect(line.getByLabel('Beschreibung')).toHaveValue('Transport: Anlieferung (einfache Fahrt, 20,0 km)')
  await expect(line.getByText('Netto 28,00 €')).toBeVisible()
})

test('ein Ausfall des Transports verhindert keine Rechnung', async ({ page }) => {
  await finance(page, `/invoices/new?project=${ids.project}`, {}, 'admin', withTours([], true))
  await expect(page.getByText('Die Fahrten des Projekts konnten nicht geladen werden', { exact: false })).toBeVisible()
  await expect(page.getByRole('group', { name: 'Position 1' }).getByLabel('Beschreibung')).toHaveValue(/Lautsprecher/)
})

test('Projektfinanzen trennen Preis für den Kunden und eigene Kosten', async ({ page }) => {
  await finance(page, `/projects/${ids.project}?tab=finance`, {}, 'admin', withTours([trip()]))
  const row = page.getByRole('row', { name: /Anlieferung/ })
  await expect(row).toContainText('72,48 €')
  await expect(row).toContainText('30,00 €')
})
