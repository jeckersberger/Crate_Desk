import { test, expect, type Page } from '@playwright/test'

// Verbindungen zwischen zwei CrateDesk: Einladen, Annehmen, Prüfen, Trennen. Der Dienst ist nachgebildet.
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const south = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', north = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', east = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd'
const now = '2026-12-01T12:00:00Z', later = '2026-12-08T12:00:00Z'
const BASE = '/api/v1/federation-connections'
const CODE = 'CRATEDESK1-MFRGGZDFMZTWQ2LKNNWG23TPOBYXE43UOV3HO6DZPJQWEY3EMVTGO2DJ'
type Row = Record<string, unknown>
const partnerRow = (id: string, partner_name: string, status = 'active'): Row => ({ id, tenant_id: tenant, partner_name, contact_name: '', email: '', phone: '', address: '', partner_url: '', status, notes: '', created_at: now, updated_at: now })
const connectionRow = (id: string, over: Row = {}): Row => ({ id, state: 'connected', since: now, check_code: '1234 5678 9012 3456', peer_name: 'Lichtverleih Süd', peer_address: 'https://sued.example.invalid', disconnected_by: '', last_seen_at: now, waiting: 0, last_error: '', ...over })
const ownProfile = (over: Row = {}): Row => ({ name: 'Eigene Firma', address: 'https://eigen.example.invalid', address_mode: 'default', default_address: 'https://eigen.example.invalid', problem: '', can_reset: false, ...over })

interface Setup { role?: string; partners?: Row[]; connections?: Row[]; invitations?: Row[]; profile?: Row; check?: Row; refuse?: Record<string, string>; brokenList?: boolean }

async function service(page: Page, { role = 'admin', partners = [partnerRow(south, 'Lichtverleih Süd')], connections = [], invitations = [], profile = ownProfile(), check = { ok: true, message: 'Beide Richtungen funktionieren.' }, refuse = {}, brokenList }: Setup = {}) {
  const state = { partners, connections, invitations, profile, refuse, writes: [] as { method: string; path: string; body: Row }[], asked: [] as string[] }
  await page.addInitScript(({ tenant, actor, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ role, sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, email: 'fixture@example.invalid', name: 'Dispo' } } }))
  }, { tenant, actor, role })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), path = new URL(request.url()).pathname, method = request.method()
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    const fail = (status: number, message: string) => route.fulfill({ status, json: { data: null, error: { code: 'ERROR', message } } })
    const list = (rows: Row[]) => route.fulfill({ json: { data: rows, meta: { page: 1, per_page: 100, ...(rows.length ? { total: rows.length } : {}) }, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(['federation'])
    if (path === '/api/v1/tenants/current') return reply({ id: tenant, name: 'Eigene Firma GmbH', slug: 'eigen' })
    if (path === '/api/v1/federation-partners') return list(state.partners)
    if (path === '/api/v1/federation-requests' || path === '/api/v1/federation-loans') return list([])
    if (!path.startsWith(BASE)) return reply([])

    const step = path.slice(BASE.length), id = step.split('/')[1]
    if (method === 'GET') {
      state.asked.push(step)
      if (role === 'user' || role === 'viewer') return fail(403, 'Dafür fehlt die Berechtigung.')
      if (step === '') return brokenList ? fail(500, 'kaputt') : list(state.connections)
      return step === '/profile' ? reply(state.profile) : list(state.invitations)
    }
    const body = request.postDataJSON() as Row
    state.writes.push({ method, path: step, body })
    if (state.refuse[step]) return fail(409, state.refuse[step])
    if (step === '/profile') {
      const mode = body.address_mode
      state.profile = ownProfile({ name: body.name, address_mode: mode, address: mode === 'custom' ? body.address : mode === 'none' ? '' : state.profile.default_address, default_address: state.profile.default_address })
      return reply(state.profile)
    }
    if (step === '/profile/reset') { state.profile = ownProfile(); return reply(state.profile) }
    if (step === '/invitations') {
      const row = { id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', partner_id: body.partner_id, partner_name: state.partners.find(item => item.id === body.partner_id)?.partner_name ?? '', created_at: now, expires_at: later }
      state.invitations.push(row)
      return reply({ ...row, code: CODE }, 201)
    }
    if (step.endsWith('/revoke')) { state.invitations = state.invitations.filter(item => item.id !== step.split('/')[2]); return reply({ id: step.split('/')[2] }) }
    if (step === '/preview') return reply({ name: 'Lichtverleih Süd', address: 'https://sued.example.invalid' })
    if (step === '/connect') {
      const partner = body.partner_id ?? north
      if (!body.partner_id) state.partners.push(partnerRow(north, 'Lichtverleih Süd'))
      state.connections = [...state.connections.filter(item => item.id !== partner), connectionRow(String(partner))]
      return reply({ id: partner })
    }
    if (step.endsWith('/test')) return reply(check)
    const row = state.connections.find(item => item.id === id)!
    Object.assign(row, { state: 'disconnected', disconnected_by: 'us' })
    return reply({ id })
  })
  return state
}
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name })
const card = (page: Page, name: string) => page.getByRole('article', { name })
const open = async (page: Page) => { await page.goto('/federation'); await page.getByRole('tab', { name: 'Partnerfirmen' }).click() }

test('Partner einladen: Code erzeugen, kopieren und wieder zurückziehen', async ({ page, context }) => {
  test.skip(!!process.env.E2E_HTTP, 'Ohne HTTPS lässt sich die Zwischenablage nicht auslesen')
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const state = await service(page)
  await open(page)
  await expect(card(page, 'Lichtverleih Süd').getByText('Nicht verbunden')).toBeVisible()
  await page.getByRole('button', { name: 'Partner einladen' }).click()
  const invite = dialog(page, 'Partner einladen')
  await expect(invite.getByText('Der Partner sieht Sie als „Eigene Firma“ unter https://eigen.example.invalid.')).toBeVisible()
  await invite.getByLabel('Wen möchten Sie einladen?').selectOption({ label: 'Lichtverleih Süd' })
  await invite.getByRole('button', { name: 'Code erzeugen' }).click()
  await expect(invite.getByLabel('Einladungscode')).toHaveValue(CODE)
  await expect(invite.getByText('Der Code wird nur jetzt angezeigt.')).toBeVisible()
  await invite.getByRole('button', { name: 'Code kopieren' }).click()
  await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(CODE)
  expect(state.writes).toEqual([{ method: 'POST', path: '/invitations', body: { partner_id: south } }])

  await invite.getByRole('button', { name: 'Schließen', exact: true }).click()
  await expect(page.getByText(CODE)).toHaveCount(0)
  const waiting = page.getByRole('region', { name: 'Offene Einladungen' })
  await expect(waiting.getByText('Lichtverleih Süd')).toBeVisible()
  await waiting.getByRole('button', { name: 'Zurückziehen' }).click()
  await expect(waiting).toBeHidden()
})

test('ohne eigenen Namen wird er zuerst abgefragt, vorgeschlagen aus den Firmendaten', async ({ page }) => {
  const state = await service(page, { profile: ownProfile({ name: '' }) })
  await open(page)
  await card(page, 'Lichtverleih Süd').getByRole('button', { name: 'Zum Verbinden einladen' }).click()
  const invite = dialog(page, 'Partner einladen')
  await expect(invite.getByLabel('Eigener Firmenname *')).toHaveValue('Eigene Firma GmbH')
  await invite.getByRole('button', { name: 'Weiter' }).click()
  await expect(invite.getByLabel('Wen möchten Sie einladen?')).toHaveValue(south)
  expect(state.writes).toEqual([{ method: 'PUT', path: '/profile', body: { name: 'Eigene Firma GmbH', address_mode: 'default', address: '' } }])
})

test('ohne erreichbare Adresse erklärt der Dialog, dass die andere Firma einladen soll', async ({ page }) => {
  const state = await service(page, { profile: ownProfile({ address: '', address_mode: 'none', default_address: '' }) })
  await open(page)
  await page.getByRole('button', { name: 'Partner einladen' }).click()
  const invite = dialog(page, 'Partner einladen')
  await expect(invite.getByText('Einladen kann nur ein CrateDesk, das von außen erreichbar ist.')).toBeVisible()
  await expect(invite.getByRole('button', { name: 'Code erzeugen' })).toHaveCount(0)
  await invite.getByRole('button', { name: 'Einladung einfügen' }).click()
  await expect(dialog(page, 'Einladung einfügen').getByLabel('Einladungscode')).toBeVisible()
  expect(state.writes).toHaveLength(0)
})

test('Einladung einfügen: erst Vorschau, dann verbinden und Prüfzahl zeigen', async ({ page }) => {
  const state = await service(page)
  await open(page)
  await page.getByRole('button', { name: 'Einladung einfügen' }).click()
  const join = dialog(page, 'Einladung einfügen')
  await expect(join.getByRole('button', { name: 'Prüfen' })).toBeDisabled()
  await join.getByLabel('Einladungscode').fill(`  ${CODE}\n`)
  await join.getByRole('button', { name: 'Prüfen' }).click()
  await expect(join.getByText('https://sued.example.invalid')).toBeVisible()
  expect(state.writes).toEqual([{ method: 'POST', path: '/preview', body: { code: CODE } }]) // noch nicht verbunden
  await expect(join.getByLabel('Zu welcher Partnerfirma gehört sie?')).toHaveValue(south) // gleicher Name
  await join.getByRole('button', { name: 'Verbinden', exact: true }).click()
  await expect(join.getByText('Es ist noch nichts freigegeben')).toBeVisible()
  await expect(join.getByText('1234 5678 9012 3456')).toBeVisible()
  expect(state.writes[1]).toEqual({ method: 'POST', path: '/connect', body: { code: CODE, partner_id: south } })
  await join.getByRole('button', { name: 'Fertig' }).click()
  await expect(card(page, 'Lichtverleih Süd').getByText('Verbunden', { exact: true })).toBeVisible()
})

test('eine Einladung kann eine neue Partnerfirma anlegen', async ({ page }) => {
  const state = await service(page, { partners: [] })
  await open(page)
  await page.getByRole('button', { name: 'Einladung einfügen' }).click()
  const join = dialog(page, 'Einladung einfügen')
  await join.getByLabel('Einladungscode').fill(CODE)
  await join.getByRole('button', { name: 'Prüfen' }).click()
  await expect(join.getByLabel('Zu welcher Partnerfirma gehört sie?')).toHaveValue('')
  await join.getByRole('button', { name: 'Verbinden', exact: true }).click()
  await join.getByRole('button', { name: 'Fertig' }).click()
  expect(state.writes[1].body).toEqual({ code: CODE, partner_id: null })
  await expect(card(page, 'Lichtverleih Süd').getByText('1234 5678 9012 3456')).toBeVisible()
})

test('Ablehnungen bleiben im Dialog stehen und gelten nicht als Erfolg', async ({ page }) => {
  const used = 'Diese Einladung wurde schon benutzt. Bitte rufen Sie die andere Firma an.'
  const state = await service(page, { refuse: { '/preview': 'Diese Einladung ist abgelaufen.', '/connect': used, '/invitations': 'Es sind schon viele Einladungen offen.' } })
  await open(page)
  await page.getByRole('button', { name: 'Einladung einfügen' }).click()
  const join = dialog(page, 'Einladung einfügen')
  await join.getByLabel('Einladungscode').fill(CODE)
  await join.getByRole('button', { name: 'Prüfen' }).click()
  await expect(join.getByRole('alert')).toHaveText('Diese Einladung ist abgelaufen.')
  delete state.refuse['/preview']
  await join.getByRole('button', { name: 'Prüfen' }).click()
  await join.getByRole('button', { name: 'Verbinden', exact: true }).click()
  await expect(join.getByRole('alert')).toHaveText(used)
  await expect(join.getByText('noch nichts freigegeben')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await page.getByRole('button', { name: 'Partner einladen' }).click()
  await dialog(page, 'Partner einladen').getByRole('button', { name: 'Code erzeugen' }).click()
  await expect(dialog(page, 'Partner einladen').getByRole('alert')).toHaveText('Es sind schon viele Einladungen offen.')
})

test('die Karten zeigen jeden Zustand; Prüfen und Trennen wirken', async ({ page }) => {
  const state = await service(page, {
    partners: [partnerRow(south, 'Lichtverleih Süd'), partnerRow(north, 'Tonverleih Nord'), partnerRow(east, 'Bühnenbau Ost', 'inactive')],
    connections: [connectionRow(south), connectionRow(north, { state: 'unreachable', waiting: 3, last_error: 'Der Partner antwortet nicht.', peer_name: 'Nord Audio', peer_address: '' }), connectionRow(east, { state: 'paused' })],
    check: { ok: false, message: 'Wir erreichen den Partner, er uns aber nicht.' },
  })
  await open(page)
  const nord = card(page, 'Tonverleih Nord'), sued = card(page, 'Lichtverleih Süd')
  await expect(nord.getByText(/^Nicht erreichbar seit 01\.12\.2026/)).toBeVisible()
  await expect(nord.getByText('3 Nachrichten warten auf Zustellung.')).toBeVisible()
  await expect(nord.getByText('Grund: Der Partner antwortet nicht.')).toBeVisible()
  await expect(nord.getByText('Meldet sich als „Nord Audio“')).toBeVisible()
  await expect(card(page, 'Bühnenbau Ost').getByText('Die Verbindung ruht')).toBeVisible()
  await expect(card(page, 'Bühnenbau Ost').getByRole('button', { name: 'Verbindung prüfen' })).toHaveCount(0)

  await sued.getByRole('button', { name: 'Verbindung prüfen' }).click()
  await expect(sued.getByRole('alert')).toHaveText('Wir erreichen den Partner, er uns aber nicht.')
  await sued.getByRole('button', { name: 'Trennen' }).click()
  await dialog(page, 'Verbindung trennen?').getByRole('button', { name: 'Abbrechen' }).click()
  expect(state.writes.map(write => write.path)).toEqual([`/${south}/test`])
  await sued.getByRole('button', { name: 'Trennen' }).click()
  await dialog(page, 'Verbindung trennen?').getByRole('button', { name: 'Trennen', exact: true }).click()
  await expect(sued.getByText(/^Getrennt am .*, von uns$/)).toBeVisible()
  await expect(sued.getByText('1234 5678 9012 3456')).toHaveCount(0)
  expect(state.writes.at(-1)).toEqual({ method: 'POST', path: `/${south}/disconnect`, body: {} })
})

test('Leitung sieht und prüft, Mitarbeitende sehen nur Kontaktdaten', async ({ page, browser }) => {
  await service(page, { role: 'manager', connections: [connectionRow(south)] })
  await open(page)
  await expect(card(page, 'Lichtverleih Süd').getByText('1234 5678 9012 3456')).toBeVisible()
  await expect(card(page, 'Lichtverleih Süd').getByRole('button', { name: 'Verbindung prüfen' })).toBeVisible()
  for (const name of ['Trennen', 'Partner einladen', 'Einladung einfügen', 'Eigene Angaben']) await expect(page.getByRole('button', { name })).toHaveCount(0)

  const other = await (await browser.newContext()).newPage()
  const state = await service(other, { role: 'user', connections: [connectionRow(south)] })
  await other.goto(new URL('/federation', page.url()).href)
  await other.getByRole('tab', { name: 'Partnerfirmen' }).click()
  await expect(card(other, 'Lichtverleih Süd')).toBeVisible()
  await expect(card(other, 'Lichtverleih Süd').getByRole('region', { name: 'Verbindung' })).toHaveCount(0)
  await expect(other.getByRole('alert')).toHaveCount(0)
  expect(state.asked).toEqual([])
  await other.context().close()
})

test('verlorener Schlüssel: Erklärung und bewusster Neuanfang', async ({ page }) => {
  const state = await service(page, { profile: ownProfile({ problem: 'Der gespeicherte Schlüssel dieser Firma lässt sich nicht öffnen.', can_reset: true }) })
  await open(page)
  await page.getByRole('button', { name: 'Eigene Angaben' }).click()
  const profile = dialog(page, 'Eigene Angaben')
  await expect(profile.getByRole('alert')).toContainText('lässt sich nicht öffnen')
  await expect(profile.getByRole('button', { name: 'Neu anfangen' })).toBeDisabled()
  await profile.getByLabel('Ja, alle Verbindungen beenden und neu anfangen').check()
  await profile.getByRole('button', { name: 'Neu anfangen' }).click()
  await expect(profile.getByLabel('Eigener Firmenname *')).toHaveValue('Eigene Firma')
  await profile.getByLabel('Andere Adresse').check()
  await profile.getByRole('button', { name: 'Speichern' }).click()
  await expect(profile.getByRole('alert')).toHaveText('Bitte die Adresse eintragen oder eine andere Auswahl treffen.')
  await profile.getByLabel('Adresse *', { exact: true }).fill('https://lager.example.invalid')
  await profile.getByRole('button', { name: 'Speichern' }).click()
  await expect(profile).toBeHidden()
  expect(state.writes.map(write => write.path)).toEqual(['/profile/reset', '/profile'])
  expect(state.writes[1].body).toEqual({ name: 'Eigene Firma', address_mode: 'custom', address: 'https://lager.example.invalid' })
})

test('Partnerfirmen bleiben nutzbar, wenn der Verbindungsstand fehlt', async ({ page }) => {
  await service(page, { brokenList: true })
  await open(page)
  await expect(page.getByRole('alert')).toContainText('Der Stand der Verbindungen konnte nicht geladen werden.', { timeout: 15_000 })
  await expect(card(page, 'Lichtverleih Süd').getByRole('button', { name: 'Bearbeiten' })).toBeVisible()
  await expect(card(page, 'Lichtverleih Süd').getByText('Nicht verbunden')).toHaveCount(0)
})
