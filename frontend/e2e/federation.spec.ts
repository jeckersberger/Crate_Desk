import { manualEntry, matching } from './loans.fixture'
import { pick } from './picker.fixture'
import { test, expect, type Page } from '@playwright/test'

const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d', project = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const partnerId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', now = '2026-12-01T12:00:00Z'
type Row = Record<string, unknown>
const uuid = (n: number) => `${String(n).padStart(8, '0')}-bbbb-4bbb-8bbb-bbbbbbbbbbbb`
const transitions: Record<string, string[]> = { pending: ['approved', 'rejected', 'canceled'], approved: ['received', 'canceled'], received: ['returned'] }
// Genau die Felder aus PartnerInput, SubRentalInput, UpdateSubRentalInput und ChangeStatusInput des Dienstes.
const partnerFields = ['address', 'contact_name', 'email', 'notes', 'partner_name', 'partner_url', 'phone', 'status']
const rentalFields = ['end_date', 'equipment_id', 'item_description', 'notes', 'partner_id', 'project_id', 'quantity', 'start_date', 'total_cost']
const partnerRow = (over: Row = {}): Row => ({ id: partnerId, tenant_id: tenant, partner_name: 'Lichtverleih Süd', contact_name: 'Frau Beispiel', email: 'info@example.invalid', phone: '+49 000 0', address: 'Musterweg 1', partner_url: '', status: 'active', notes: '', created_at: now, updated_at: now, ...over })
const rentalRow = (over: Row = {}): Row => ({ id: uuid(1), tenant_id: tenant, partner_id: partnerId, partner_name: 'Lichtverleih Süd', item_description: 'Traverse 3 m', quantity: 12, project_id: null, project_name: '', status: 'pending', start_date: '2027-03-28', end_date: '2027-03-30', total_cost: null, notes: '', revision: 1, created_at: now, updated_at: now, ...over })

interface Setup { role?: string; partners?: Row[]; rentals?: Row[]; failPartnerSave?: boolean; brokenList?: boolean }

/** Zustandsbehafteter Ersatz für den Dienst: speichert und prüft wie das Backend. */
async function service(page: Page, { role = 'manager', partners = [partnerRow()], rentals = [], failPartnerSave, brokenList }: Setup = {}) {
  const state = { partners, rentals, writes: [] as { method: string; path: string; body: Row }[], failPartnerSave, brokenList }
  const events = new Map<unknown, Row[]>()
  await page.addInitScript(({ tenant, actor, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ role, sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, email: 'fixture@example.invalid', name: 'Dispo' } } }))
  }, { tenant, actor, role })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname, method = request.method()
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    const fail = (status: number, message: string) => route.fulfill({ status, json: { data: null, error: { code: 'ERROR', message } } })
    // Der Dienst liefert höchstens per_page Einträge und lässt total=0 weg.
    const list = (rows: Row[]) => {
      const current = Number(url.searchParams.get('page')), size = Number(url.searchParams.get('per_page'))
      return route.fulfill({ json: { data: rows.slice((current - 1) * size, current * size), meta: { page: current, per_page: size, ...(rows.length ? { total: rows.length } : {}) }, error: null } })
    }
    if (path === '/api/v1/setup/status') return reply({ is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(['federation', 'shortages'])
    if (path === '/api/v1/projects') return list([{ id: project, tenant_id: tenant, name: 'Stadtfest', status: 'active', start_date: '2027-05-01', end_date: '2027-05-03' }])
    if (path === '/api/v1/equipment') return list([])

    const body = method === 'GET' ? {} : request.postDataJSON() as Row
    if (method !== 'GET' && path.startsWith('/api/v1/federation')) {
      state.writes.push({ method, path, body: { ...body } })
      const id = path.split('/')[4], fields = Object.keys(body).sort().join()
      if (path.startsWith('/api/v1/federation-partners')) {
        if (fields !== partnerFields.join()) return fail(400, 'Die übermittelten Daten sind ungültig.')
        if (state.failPartnerSave) return fail(400, 'Die E-Mail-Adresse ist ungültig.')
        if (!id) { const row = partnerRow({ ...body, id: uuid(50 + state.partners.length) }); state.partners.push(row); return reply(row, 201) }
        const row = state.partners.find(item => item.id === id)!
        Object.assign(row, body)
        return reply(row)
      }
      const row = state.rentals.find(item => item.id === id)
      const expected = path.endsWith('/status') ? ['expected_revision', 'note', 'status'] : row ? [...rentalFields, 'expected_revision'].sort() : rentalFields
      if (fields !== expected.join()) return fail(400, 'Die übermittelten Daten sind ungültig.')
      const record = (from: string, to: string, note: string) => events.set((row ?? body).id, [...(events.get((row ?? body).id) ?? []), { id: uuid(900 + state.writes.length), from_status: from, to_status: to, note, actor_id: actor, actor_name: 'fixture@example.invalid', created_at: now }])
      const names = { partner_name: state.partners.find(item => item.id === body.partner_id)?.partner_name, project_name: body.project_id ? 'Stadtfest' : '' }
      if (!row) {
        body.id = uuid(100 + state.rentals.length)
        const created = rentalRow({ ...body, ...names })
        state.rentals.push(created); record('', 'pending', '')
        return reply({ ...created, events: events.get(created.id) }, 201)
      }
      if (body.expected_revision !== row.revision) return fail(409, 'Die Zumietung wurde zwischenzeitlich geändert.')
      if (path.endsWith('/status')) {
        if (!transitions[row.status as string]?.includes(body.status as string)) return fail(409, 'Dieser Statuswechsel ist nicht möglich.')
        if (body.status === 'approved' && row.total_cost === null) return fail(409, 'Bitte zuerst einen Preis eintragen.')
        record(row.status as string, body.status as string, body.note as string)
        row.status = body.status
      } else Object.assign(row, Object.fromEntries(rentalFields.map(field => [field, body[field]])), names)
      row.revision = Number(row.revision) + 1
      return reply({ ...row, events: events.get(row.id) })
    }
    if (path === '/api/v1/federation-partners') return list(state.partners)
    if (path === '/api/v1/federation-requests') return list(state.rentals)
    if (path === '/api/v1/federation-loans') return state.brokenList ? list([{ id: 'x' }]) : list(matching(state.rentals.map(manualEntry), url.searchParams))
    if (path.startsWith('/api/v1/federation-requests/')) { const row = state.rentals.find(item => path.endsWith(String(item.id)))!; return reply({ ...row, ...(events.has(row.id) ? { events: events.get(row.id) } : {}) }) }
    return reply([])
  })
  return state
}
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name })

test('Partnerfirma wird angelegt, geändert und bleibt nach dem Neuladen', async ({ page }) => {
  const state = await service(page, { partners: [] })
  await page.goto('/federation')
  await page.getByRole('tab', { name: 'Partnerfirmen' }).click()
  await expect(page.getByText('Noch keine Partnerfirmen')).toBeVisible()
  await page.getByRole('button', { name: 'Partnerfirma anlegen' }).click()
  const form = dialog(page, 'Partnerfirma anlegen')
  await form.getByRole('button', { name: 'Speichern' }).click()
  await expect(form.getByRole('alert')).toHaveText('Bitte einen Firmennamen angeben.')
  expect(state.writes).toHaveLength(0)
  await form.getByLabel('Firma *').fill('Tonverleih Nord')
  await form.getByLabel('Ansprechpartner').fill('Herr Muster')
  await form.getByLabel('E-Mail').fill('ton@example.invalid')
  await form.getByRole('button', { name: 'Speichern' }).click()
  await expect(form).toBeHidden()
  expect(state.writes[0]).toEqual({ method: 'POST', path: '/api/v1/federation-partners', body: { partner_name: 'Tonverleih Nord', contact_name: 'Herr Muster', email: 'ton@example.invalid', phone: '', address: '', partner_url: '', status: 'active', notes: '' } })

  const card = page.getByRole('article', { name: 'Tonverleih Nord' })
  await card.getByRole('button', { name: 'Bearbeiten' }).click()
  await dialog(page, 'Partnerfirma bearbeiten').getByLabel('Status').selectOption('blocked')
  await dialog(page, 'Partnerfirma bearbeiten').getByRole('button', { name: 'Speichern' }).click()
  await expect(card.getByText('Gesperrt')).toBeVisible()
  expect(state.writes[1]).toMatchObject({ method: 'PUT', body: { status: 'blocked', partner_name: 'Tonverleih Nord' } })
  await page.reload()
  await page.getByRole('tab', { name: 'Partnerfirmen' }).click()
  await expect(card.getByText('Gesperrt')).toBeVisible()
})

test('ein Fehler des Dienstes wird angezeigt und nicht als Erfolg gemeldet', async ({ page }) => {
  await service(page, { failPartnerSave: true })
  await page.goto('/federation')
  await page.getByRole('tab', { name: 'Partnerfirmen' }).click()
  await page.getByRole('button', { name: 'Partnerfirma anlegen' }).click()
  const form = dialog(page, 'Partnerfirma anlegen')
  await form.getByLabel('Firma *').fill('Test')
  await form.getByRole('button', { name: 'Speichern' }).click()
  await expect(form.getByRole('alert')).toHaveText('Die E-Mail-Adresse ist ungültig.')
  await expect(page.getByText('Partnerfirma angelegt')).toHaveCount(0)
})

test('Zumietung läuft von der Anlage bis zur Rückgabe', async ({ page }) => {
  const state = await service(page)
  await page.goto('/federation')
  await page.getByRole('button', { name: 'Zumietung anlegen' }).click()
  const form = dialog(page, 'Zumietung anlegen')
  await form.getByLabel('Partnerfirma *').selectOption({ label: 'Lichtverleih Süd' })
  await form.getByLabel('Material *').fill('Traverse 3 m')
  await form.getByLabel('Menge *').fill('12')
  await pick(form, 'Projekt', 'Stadtfest')
  await expect(form.getByLabel('Von *')).toHaveValue('2027-05-01') // aus dem Projekt übernommen
  await form.getByLabel('Bis *').fill('2027-05-04')
  await form.getByRole('button', { name: 'Zumietung speichern' }).click()
  await expect.poll(() => state.writes[0]?.body).toEqual({ partner_id: partnerId, item_description: 'Traverse 3 m', quantity: 12, equipment_id: null, project_id: project, start_date: '2027-05-01', end_date: '2027-05-04', total_cost: null, notes: '' })

  const detail = dialog(page, 'Zumietung')
  await expect(detail.getByText('01.05.2027 – 04.05.2027')).toBeVisible()
  await expect(detail.getByText('CrateDesk sendet die Anfrage nicht selbst.')).toBeVisible()
  await expect(detail.getByRole('link', { name: 'E-Mail-Entwurf öffnen' })).toHaveAttribute('href', /^mailto:info%40example\.invalid\?subject=.*Traverse/)
  await expect(detail.getByRole('button', { name: 'Als bestätigt markieren' })).toBeDisabled() // Preis fehlt

  await detail.getByRole('button', { name: 'Bearbeiten' }).click()
  const edit = dialog(page, 'Zumietung bearbeiten')
  await edit.getByLabel('Gesamtpreis netto (€)').fill('249,5')
  await edit.getByRole('button', { name: 'Zumietung speichern' }).click()
  await expect(detail.getByText('249,50 €')).toBeVisible()
  expect(state.writes[1]).toMatchObject({ method: 'PUT', body: { total_cost: 24950, expected_revision: 1 } })

  await detail.getByLabel('Bemerkung zum nächsten Schritt').fill('Telefonisch zugesagt')
  await detail.getByRole('button', { name: 'Als bestätigt markieren' }).click()
  await detail.getByRole('button', { name: 'Material erhalten' }).click()
  await detail.getByRole('button', { name: 'Material zurückgegeben' }).click()
  await expect(detail.getByRole('list', { name: 'Verlauf' }).getByRole('listitem')).toHaveCount(4)
  await expect(detail.getByText('Telefonisch zugesagt')).toBeVisible()
  await expect(detail.getByRole('button', { name: 'Bearbeiten' })).toHaveCount(0)
  expect(state.writes.slice(2).map(write => write.body)).toEqual([
    { status: 'approved', note: 'Telefonisch zugesagt', expected_revision: 2 },
    { status: 'received', note: '', expected_revision: 3 },
    { status: 'returned', note: '', expected_revision: 4 },
  ])
  await page.reload()
  await page.getByLabel('Status').selectOption('done')
  await expect(page.getByRole('row', { name: /Traverse 3 m.*Stadtfest.*249,50/ })).toBeVisible()
})

test('ein veralteter Stand wird gemeldet und neu geladen', async ({ page }) => {
  const state = await service(page, { rentals: [rentalRow({ total_cost: 5000 })] })
  await page.goto('/federation')
  await page.getByRole('button', { name: '12 × Traverse 3 m öffnen' }).click()
  const detail = dialog(page, 'Zumietung')
  await expect(detail.getByRole('button', { name: 'Stornieren' })).toBeVisible()
  Object.assign(state.rentals[0], { revision: 2, status: 'approved' })
  await detail.getByRole('button', { name: 'Stornieren' }).click()
  await expect(detail.getByRole('alert')).toHaveText('Die Zumietung wurde zwischenzeitlich geändert.')
  await expect(detail.getByRole('button', { name: 'Material erhalten' })).toBeVisible()
})

test('alle Seiten werden geladen und Kennzahlen daraus berechnet', async ({ page }) => {
  const rentals = Array.from({ length: 130 }, (_, n) => rentalRow({ id: uuid(n + 1), item_description: `Material ${n + 1}` }))
  Object.assign(rentals[129], { status: 'received', total_cost: 100, start_date: '2020-01-01', end_date: '2020-01-02' })
  await service(page, { rentals })
  await page.goto('/federation')
  await expect(page.locator('.module-stats')).toHaveText(/Offene Anfragen129.*Material bei uns1Rückgabe überfällig1/)
  await page.getByLabel('Status').selectOption('overdue')
  await expect(page.getByRole('row')).toHaveCount(2)
  await expect(page.getByRole('row', { name: /Material 130/ })).toBeVisible()
})

test('Betrachter sehen Zumietungen ohne Schreibaktionen', async ({ page }) => {
  await service(page, { role: 'viewer', rentals: [rentalRow()] })
  await page.goto('/federation')
  await expect(page.getByRole('button', { name: 'Zumietung anlegen' })).toHaveCount(0)
  await page.getByRole('button', { name: '12 × Traverse 3 m öffnen' }).click()
  await expect(dialog(page, 'Zumietung').getByText('Preis offen')).toBeVisible()
  await expect(dialog(page, 'Zumietung').getByRole('button', { name: 'Stornieren' })).toHaveCount(0)
})

test('unvollständige Antworten führen zu einer Fehleranzeige statt zu leeren Daten', async ({ page }) => {
  const state = await service(page, { brokenList: true, rentals: [rentalRow()] })
  await page.goto('/federation')
  const retry = page.getByRole('button', { name: 'Erneut versuchen' })
  await expect(retry).toBeVisible({ timeout: 15_000 })
  state.brokenList = false
  await retry.click()
  await expect(page.getByRole('row', { name: /Traverse 3 m/ })).toBeVisible()
})

test('die Engpass-Seite legt echte Zumietungen mit echten Partnern an', async ({ page }) => {
  const state = await service(page, { partners: [partnerRow(), partnerRow({ id: uuid(7), partner_name: 'Gesperrte Firma', status: 'blocked' })] })
  await page.goto('/shortages')
  await page.getByRole('button', { name: 'Zumietung anlegen' }).click()
  const form = dialog(page, 'Zumietung anlegen')
  await expect(form.getByLabel('Partnerfirma *').getByRole('option')).toHaveText(['Bitte wählen', 'Lichtverleih Süd'])
  await form.getByLabel('Partnerfirma *').selectOption(partnerId)
  await form.getByLabel('Material *').fill('Movinghead')
  await form.getByLabel('Von *').fill('2027-01-01')
  await form.getByLabel('Bis *').fill('2027-01-02')
  await form.getByRole('button', { name: 'Zumietung speichern' }).click()
  await expect(page.getByRole('row', { name: /Movinghead.*Lichtverleih Süd/ })).toBeVisible()
  expect(state.writes).toHaveLength(1)
  expect(state.writes[0].path).toBe('/api/v1/federation-requests')
})
