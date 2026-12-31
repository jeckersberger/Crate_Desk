import { pick } from './picker.fixture'
import { expect, test, type Page } from '@playwright/test'

// Die Antworten entsprechen den JSON-Feldern aus services/insurance/internal/domain
// (Cent, YYYY-MM-DD, leere Zeiger fehlen, total=0 fehlt).
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const device = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75', project = 'b87162b9-395f-4d02-9cf9-31e64aa7dd48'
const policyId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', claimId = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc'
const now = '2026-03-10T09:00:00.123456Z'

type Row = Record<string, unknown>
interface Options { role?: string; policies?: Row[]; claims?: Row[]; fail?: string }

const day = (offset: number) => { const date = new Date(); date.setDate(date.getDate() + offset); return date.toLocaleDateString('sv-SE') }
const policy = (values: Row = {}): Row => ({
  id: policyId, tenant_id: tenant, name: 'Elektronikversicherung', provider: 'Muster Versicherung', policy_number: 'EL-1', coverage_type: 'equipment',
  coverage_amount: 5_000_000_000, deductible: 50_000, premium: 123_456, start_date: day(-300), end_date: day(30), is_active: true, notes: '', created_at: now, updated_at: now, ...values,
})
const claim = (values: Row = {}): Row => ({
  id: claimId, policy_id: policyId, tenant_id: tenant, equipment_name: '', project_name: '', claim_number: '', description: 'Display gebrochen', damage_type: 'damage',
  damage_amount: 250_000, claim_amount: 0, status: 'reported', incident_date: '2026-03-09', filed_at: now, notes: '', insurer_notes: '', rejection_reason: '', created_at: now, updated_at: now, ...values,
})

async function open(page: Page, path: string, { role = 'manager', policies = [policy()], claims = [], fail = '' }: Options = {}) {
  const writes: { method: string; path: string; body: Row | null }[] = [], equipment: Row[] = []
  const history: Row[] = claims.map(row => ({ id: crypto.randomUUID(), claim_id: row.id, tenant_id: tenant, from_status: '', to_status: row.status, notes: '', changed_by_email: 'lager@example.invalid', changed_at: now }))
  const state = { fail }
  await page.addInitScript(({ tenant, actor, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: `fixture.${btoa(JSON.stringify({ role, sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true,
      user: { id: actor, name: 'Lagerteam', email: 'lager@example.invalid' },
    } }))
  }, { tenant, actor, role })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname.replace('/api/v1', ''), method = request.method()
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    const refuse = (status: number, message: string) => route.fulfill({ status, json: { data: null, error: { code: 'X', message } } })
    const paged = (rows: Row[]) => {
      const number = Number(url.searchParams.get('page')), size = Number(url.searchParams.get('per_page'))
      return route.fulfill({ json: { data: rows.slice((number - 1) * size, number * size), meta: { page: number, per_page: size, ...(rows.length ? { total: rows.length } : {}) }, error: null } })
    }
    if (path === '/setup/status') return reply({ is_completed: true })
    if (path === '/config/modules.enabled') return reply(['insurance'])
    if (state.fail && path.startsWith(state.fail)) return refuse(500, 'An internal server error occurred')
    if (path === '/equipment') return paged([{ id: device, tenant_id: tenant, name: 'LED-Scheinwerfer', sku: 'LED-1', barcode: '', serial_number: 'SN-7', is_active: true }].filter(row => row.name.toLowerCase().includes((url.searchParams.get('search') || '').toLowerCase())))
    if (path === `/equipment/${device}`) return reply({ id: device, tenant_id: tenant, name: 'LED-Scheinwerfer', sku: 'LED-1', status: 'available', condition: 'good', replacement_value: 189_999, created_at: now, updated_at: now })
    if (path === '/projects') return paged([{ id: project, tenant_id: tenant, name: 'Stadtfest', status: 'confirmed' }])

    const body = ['POST', 'PUT', 'PATCH'].includes(method) ? request.postDataJSON() as Row : null
    if (path.startsWith('/insurance') && method !== 'GET') writes.push({ method, path, body })
    if (path === '/insurance-summary') return reply({ policies_total: policies.length, policies_active: 1, policies_expiring: 1, policies_expired: 0, annual_premium: 123_456, insured_equipment: equipment.length, claims_open: claims.length, claims_reported: 1, claims_this_year: 1, damage_this_year: 250_000, approved_outstanding: 0, paid_this_year: 0 })
    if (path === '/insurance-policies') {
      if (method === 'GET') return paged(policies)
      policies.unshift(policy({ ...body, id: 'dddddddd-dddd-4ddd-8ddd-dddddddddddd', start_date: body!.start_date || undefined, end_date: body!.end_date || undefined }))
      return reply(policies[0], 201)
    }
    const policyMatch = /^\/insurance-policies\/([^/]+)(\/equipment(?:\/([^/]+))?)?$/.exec(path)
    if (policyMatch) {
      const row = policies.find(item => item.id === policyMatch[1])
      if (!row) return refuse(404, 'Police nicht gefunden')
      if (policyMatch[3]) { equipment.splice(equipment.findIndex(item => item.id === policyMatch[3]), 1); return route.fulfill({ status: 204 }) }
      if (policyMatch[2]) {
        if (method === 'GET') return paged(equipment)
        if (equipment.some(item => item.equipment_id === body!.equipment_id)) return refuse(409, 'Das Gerät ist dieser Police bereits zugeordnet')
        equipment.push({ id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', policy_id: row.id, tenant_id: tenant, equipment_name: 'LED-Scheinwerfer', added_at: now, ...body })
        return reply(equipment[0], 201)
      }
      if (method === 'PUT') Object.assign(row, body, { start_date: body!.start_date || undefined, end_date: body!.end_date || undefined })
      return reply(row)
    }
    if (path === '/insurance-claims') {
      if (method === 'GET') return paged(claims)
      claims.push(claim({ ...body, equipment_name: body!.equipment_id ? 'LED-Scheinwerfer' : '', project_name: body!.project_id ? 'Stadtfest' : '', equipment_id: body!.equipment_id || undefined, project_id: body!.project_id || undefined }))
      return reply(claims[0], 201)
    }
    const row = claims.find(item => path.startsWith(`/insurance-claims/${item.id}`))
    if (row) {
      if (path.endsWith('/history')) return reply(history)
      if (method === 'PUT') Object.assign(row, body, { equipment_id: (body!.equipment_id ?? row.equipment_id) || undefined, project_id: (body!.project_id ?? row.project_id) || undefined })
      if (method === 'PATCH') {
        history.push({ id: crypto.randomUUID(), claim_id: row.id, tenant_id: tenant, from_status: row.status, to_status: body!.status, notes: body!.notes || '', changed_by_email: 'lager@example.invalid', changed_at: now, ...(body!.amount === undefined ? {} : { amount: body!.amount }) })
        row.status = body!.status
        row.rejection_reason = body!.status === 'rejected' ? body!.notes : ''
        const target = { claim_submitted: 'claim_amount', claim_approved: 'approved_amount', closed: 'paid_amount' }[String(body!.status)]
        if (target) row[target] = body!.amount
      }
      return reply(row)
    }
    return path.startsWith('/insurance') ? refuse(404, 'Schadensfall nicht gefunden') : reply([])
  })
  await page.goto(path)
  return { writes, policies, claims, state }
}

test('Police anlegen sendet Cent und Datumswerte und bleibt nach dem Neuladen sichtbar', async ({ page }) => {
  const { writes } = await open(page, '/insurance', { policies: [] })
  await expect(page.getByText('Noch keine Policen')).toBeVisible()
  await page.getByRole('button', { name: '+ Neue Police' }).click()
  await page.getByRole('button', { name: 'Police speichern' }).click()
  await expect(page.getByRole('alert')).toContainText('Bezeichnung, Versicherer und Policennummer sind erforderlich.')
  await page.getByLabel('Bezeichnung *').fill('Betriebshaftpflicht')
  await page.getByLabel('Versicherungsart').selectOption('liability')
  await page.getByLabel('Versicherer *').fill('Muster Versicherung')
  await page.getByLabel('Policennummer *').fill('HV-2026')
  await page.getByLabel('Beginn').fill('2026-01-01')
  await page.getByLabel('Ende', { exact: true }).fill('2026-12-31')
  await page.getByLabel('Deckungssumme (€)').fill('50000000')
  await page.getByLabel('Selbstbeteiligung (€)').fill('500')
  await page.getByLabel('Jahresprämie (€)').fill('1234.29')
  await page.getByRole('button', { name: 'Police speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Betriebshaftpflicht', level: 1 })).toBeVisible()
  expect(writes).toEqual([{ method: 'POST', path: '/insurance-policies', body: {
    name: 'Betriebshaftpflicht', provider: 'Muster Versicherung', policy_number: 'HV-2026', coverage_type: 'liability', start_date: '2026-01-01', end_date: '2026-12-31',
    coverage_amount: 5_000_000_000, deductible: 50_000, premium: 123_429, is_active: true, notes: '',
  } }])
  await page.reload()
  await expect(page.getByText('50.000.000,00 €')).toBeVisible()
  await expect(page.getByText('01.01.2026')).toBeVisible()
})

test('Übersicht zeigt Summen des Dienstes und bald ablaufende Policen; bearbeiten erhält Werte', async ({ page }) => {
  const { writes } = await open(page, '/insurance')
  await expect(page.getByLabel('Übersicht')).toContainText('1.234,56 €')
  await expect(page.getByLabel('Bald ablaufende Policen')).toContainText('in 30 Tagen')
  await page.getByLabel('Bald ablaufende Policen').getByRole('button', { name: 'Elektronikversicherung' }).click()
  await page.getByRole('button', { name: 'Police bearbeiten' }).click()
  await expect(page.getByLabel('Jahresprämie (€)')).toHaveValue('1234.56')
  await page.getByLabel('Police ist in Kraft').uncheck()
  await page.getByRole('button', { name: 'Police speichern' }).click()
  await expect(page.getByText('Beendet', { exact: true })).toBeVisible()
  expect(writes[0]).toMatchObject({ method: 'PUT', path: `/insurance-policies/${policyId}`, body: { is_active: false, premium: 123_456, coverage_amount: 5_000_000_000, end_date: day(30) } })
})

test('Gerät zuordnen, doppelte Zuordnung melden und wieder entfernen', async ({ page }) => {
  const { writes } = await open(page, `/insurance?policy=${policyId}`)
  await expect(page.getByText('Dieser Police ist noch kein Gerät zugeordnet.')).toBeVisible()
  const add = async () => {
    await pick(page, 'Gerät', 'LED-Scheinwerfer')
    await page.getByRole('button', { name: /Wiederbeschaffungswert übernehmen/ }).click()
    await page.getByRole('button', { name: 'Gerät zuordnen' }).click()
  }
  await add()
  await expect(page.getByRole('cell', { name: 'LED-Scheinwerfer', exact: true })).toBeVisible()
  expect(writes[0]).toEqual({ method: 'POST', path: `/insurance-policies/${policyId}/equipment`, body: { equipment_id: device, insured_value: 189_999 } })
  await add()
  await expect(page.getByRole('alert')).toContainText('bereits zugeordnet')
  await page.getByRole('button', { name: 'LED-Scheinwerfer entfernen' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Entfernen' }).click()
  await expect(page.getByText('Dieser Police ist noch kein Gerät zugeordnet.')).toBeVisible()
  expect(writes[2]).toEqual({ method: 'DELETE', path: `/insurance-policies/${policyId}/equipment/eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee`, body: null })
})

test('Schadensfall mit Gerät, Projekt und Beträgen melden', async ({ page }) => {
  const { writes } = await open(page, `/insurance/new-claim?policy=${policyId}`)
  await page.getByLabel('Schadensdatum *').fill(day(-1))
  await pick(page, 'Gerät', 'LED-Scheinwerfer')
  await pick(page, 'Projekt', 'Stadtfest')
  await page.getByLabel('Schadensart').selectOption('water_damage')
  await page.getByLabel('Schadenshöhe (€)').fill('2500.10')
  await page.getByRole('button', { name: /2.000,10 € als geforderten Betrag übernehmen/ }).click()
  await page.getByRole('button', { name: 'Schadensfall melden' }).click()
  await expect(page.getByRole('alert')).toContainText('Die Beschreibung ist erforderlich.')
  await page.getByLabel('Beschreibung *').fill('Regen im Verstärker')
  await page.getByRole('button', { name: 'Schadensfall melden' }).click()
  await expect(page).toHaveURL(new RegExp(`/insurance/claims/${claimId}$`))
  await expect(page.getByRole('link', { name: 'Stadtfest' })).toBeVisible()
  expect(writes).toEqual([{ method: 'POST', path: '/insurance-claims', body: {
    policy_id: policyId, equipment_id: device, project_id: project, claim_number: '', incident_date: day(-1), damage_type: 'water_damage',
    description: 'Regen im Verstärker', damage_amount: 250_010, claim_amount: 200_010, notes: '',
  } }])
})

test('kompletter Ablauf bis zur Auszahlung mit nachvollziehbarem Verlauf', async ({ page }) => {
  const { writes } = await open(page, `/insurance/claims/${claimId}`, { claims: [claim()] })
  const step = async (name: string, amount?: string, notes?: string) => {
    await page.getByRole('button', { name, exact: true }).click()
    const dialog = page.getByRole('dialog')
    if (amount) await dialog.getByLabel(/Betrag/).fill(amount)
    if (notes) await dialog.getByLabel('Vermerk für den Verlauf').fill(notes)
    await dialog.getByRole('button', { name: 'Status ändern' }).click()
    await expect(dialog).toHaveCount(0)
  }
  await step('Begutachtung abschließen', undefined, 'Totalschaden')
  await step('Dokumentation abschließen')
  await step('Reparatur freigeben')
  await page.getByRole('button', { name: 'Bei Versicherung einreichen', exact: true }).click()
  await page.getByRole('button', { name: 'Status ändern' }).click()
  await expect(page.getByRole('alert')).toContainText('Der Betrag ist erforderlich.')
  await page.getByLabel('Geforderter Betrag (€) *').fill('2000')
  await page.getByRole('button', { name: 'Status ändern' }).click()
  await step('Bewilligung erfassen', '1800.50')
  await expect(page.getByRole('button', { name: 'Ablehnung erfassen' })).toHaveCount(0)
  await step('Auszahlung erfassen und abschließen')
  await expect(page.getByRole('heading', { name: 'Nächster Schritt' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Schadensfall bearbeiten' })).toHaveCount(0)
  expect(writes.map(write => [write.method, write.path, write.body])).toEqual([
    { status: 'assessed', notes: 'Totalschaden' }, { status: 'documented' }, { status: 'repair_approved' },
    { status: 'claim_submitted', amount: 200_000 }, { status: 'claim_approved', amount: 180_050 }, { status: 'closed', amount: 180_050 },
  ].map(body => ['PATCH', `/insurance-claims/${claimId}/status`, body]))
  await page.reload()
  await expect(page.getByText('Gemeldet → Begutachtet')).toBeVisible()
  await expect(page.getByText('Totalschaden')).toBeVisible()
  await expect(page.getByText('Bewilligt → Abgeschlossen')).toBeVisible()

  await page.getByLabel('Rückmeldung der Versicherung').fill('Zahlung angekündigt')
  await page.getByRole('button', { name: 'Notizen speichern' }).click()
  await expect(page.getByRole('button', { name: 'Notizen speichern' })).toBeDisabled()
  expect(writes[6]).toEqual({ method: 'PUT', path: `/insurance-claims/${claimId}`, body: { insurer_notes: 'Zahlung angekündigt', notes: '' } })
})

test('Ablehnung verlangt eine Begründung und kann erneut geprüft werden', async ({ page }) => {
  const { writes } = await open(page, `/insurance/claims/${claimId}`, { claims: [claim({ status: 'claim_submitted', claim_amount: 200_000 })] })
  await page.getByRole('button', { name: 'Ablehnung erfassen' }).click()
  await page.getByRole('button', { name: 'Status ändern' }).click()
  await expect(page.getByRole('alert')).toContainText('Begründung der Ablehnung ist erforderlich')
  expect(writes).toHaveLength(0)
  await page.getByLabel('Begründung *').fill('Grobe Fahrlässigkeit')
  await page.getByRole('button', { name: 'Status ändern' }).click()
  await expect(page.getByText('Abgelehnt:')).toBeVisible()
  await page.getByRole('button', { name: 'Erneut prüfen' }).click()
  await page.getByRole('button', { name: 'Status ändern' }).click()
  await expect(page.getByRole('button', { name: 'Dokumentation abschließen' })).toBeVisible()
  expect(writes.map(write => write.body)).toEqual([{ status: 'rejected', notes: 'Grobe Fahrlässigkeit' }, { status: 'assessed' }])
})

test('Schadensfall bearbeiten behält Zuordnungen und sendet keinen Status', async ({ page }) => {
  const { writes } = await open(page, `/insurance/claims/${claimId}`, { claims: [claim({ equipment_id: 'ffffffff-ffff-4fff-8fff-ffffffffffff', equipment_name: 'Altes Mischpult' })] })
  await page.getByRole('button', { name: 'Schadensfall bearbeiten' }).click()
  await expect(page.getByLabel('Gerät', { exact: true })).toHaveValue('Altes Mischpult')
  await page.getByLabel('Schadennummer der Versicherung').fill('S-4711')
  await page.getByRole('button', { name: 'Schadensfall speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Schadensfall S-4711' })).toBeVisible()
  expect(writes).toEqual([{ method: 'PUT', path: `/insurance-claims/${claimId}`, body: {
    equipment_id: 'ffffffff-ffff-4fff-8fff-ffffffffffff', project_id: '', claim_number: 'S-4711', incident_date: '2026-03-09', damage_type: 'damage',
    description: 'Display gebrochen', damage_amount: 250_000, claim_amount: 0,
  } }])
})

test('Fehler werden gezeigt statt leerer Listen und lassen sich wiederholen', async ({ page }) => {
  const { state } = await open(page, '/insurance?tab=open', { claims: [claim()], fail: '/insurance-claims' })
  await expect(page.getByText('Schadensfälle konnten nicht geladen werden')).toBeVisible({ timeout: 15_000 })
  await expect(page.getByText('Keine offenen Schadensfälle')).toHaveCount(0)
  state.fail = ''
  await page.getByRole('button', { name: 'Erneut versuchen' }).click()
  await expect(page.getByRole('heading', { name: 'Schadensfall vom 09.03.2026' })).toBeVisible()
})

test('mehr als 100 Policen werden vollständig geladen', async ({ page }) => {
  const policies = Array.from({ length: 130 }, (_, index) => policy({ id: `aaaaaaaa-aaaa-4aaa-8aaa-${String(index).padStart(12, '0')}`, name: `Police ${index}` }))
  await open(page, '/insurance', { policies })
  await expect(page.getByRole('button', { name: 'Policen (130)' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Police 129', exact: true })).toBeVisible()
})

test('ohne Schreibrecht nur Ansicht', async ({ page }) => {
  await open(page, `/insurance/claims/${claimId}`, { role: 'user', claims: [claim()] })
  await expect(page.getByRole('heading', { name: 'Statusverlauf' })).toBeVisible()
  await expect(page.getByRole('heading', { name: 'Nächster Schritt' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: /bearbeiten|speichern/ })).toHaveCount(0)
  await page.goto('/insurance/new-claim')
  await expect(page.getByText('Schadensfälle können nur Administratoren und Manager melden.')).toBeVisible()
  await page.goto('/insurance')
  await expect(page.getByRole('heading', { name: 'Elektronikversicherung' })).toBeVisible()
  await expect(page.getByRole('button', { name: /Neue/ })).toHaveCount(0)
})
