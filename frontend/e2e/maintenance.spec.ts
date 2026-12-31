import { expect, test, type Page } from '@playwright/test'
import { STORAGE_KEY } from '../src/components/DashboardWidgets/types'
import { mockApi, signIn, tenantId, type Reply, type Role } from './platform.fixture'

const speaker = '7477bdfd-ed85-418b-86b9-b5f86ebbdc95'
const cable = '8477bdfd-ed85-418b-86b9-b5f86ebbdc95'
const member = '9477bdfd-ed85-418b-86b9-b5f86ebbdc95'
const taskId = 'a477bdfd-ed85-418b-86b9-b5f86ebbdc95'
const planId = 'b477bdfd-ed85-418b-86b9-b5f86ebbdc95'
const testId = 'c477bdfd-ed85-418b-86b9-b5f86ebbdc95'
const now = '2026-10-05T08:00:00Z'
const evil = '<img src=x onerror="document.title=1">Kabel 50 m'

// Felder, die der Dienst liest (services/maintenance/internal/application/*_service.go).
const ACCEPTED: Record<string, string[]> = {
  'POST maintenance-tasks': ['id', 'hold_quantity', 'schedule_id', 'equipment_id', 'task_type', 'title', 'description', 'priority', 'assigned_to', 'due_date', 'cost', 'notes', 'checklist'],
  'PUT maintenance-tasks': ['title', 'description', 'task_type', 'status', 'priority', 'assigned_to', 'due_date', 'cost', 'notes', 'checklist', 'reason', 'updated_at'],
  'PATCH maintenance-tasks': ['checklist', 'completion_notes', 'cost', 'updated_at'],
  'POST maintenance-schedules': ['equipment_id', 'name', 'interval_days', 'next_due_at', 'is_active', 'notes', 'checklist'],
  'PUT maintenance-schedules': ['name', 'interval_days', 'next_due_at', 'is_active', 'notes', 'checklist', 'updated_at'],
  'POST maintenance': ['id', 'hold_quantity', 'equipment_id', 'check_date', 'next_check_date', 'result', 'test_standard', 'performed_by', 'measuring_device', 'visual_inspection_ok', 'functional_test_ok',
    'protection_conductor_resistance', 'insulation_resistance', 'leakage_current', 'protection_conductor_limit', 'limit_reason', 'notes'],
  'PUT maintenance': ['quantity'],
}

type Row = Record<string, unknown>
interface Write { method: string; path: string; body: Row }

const task = (extra: Row = {}): Row => ({
  id: taskId, equipment_id: speaker, task_type: 'repair', title: 'Gehäuse prüfen', description: 'Riss an der Rückseite', status: 'pending', priority: 'high',
  due_date: '2026-10-01', cost: 0, checklist: [{ text: 'Schrauben prüfen', done: false }, { text: 'Hörtest', done: false }], created_at: now, updated_at: now, ...extra,
})
const plan = (extra: Row = {}): Row => ({
  id: planId, equipment_id: speaker, name: 'Jahreswartung', interval_days: 365, next_due_at: '2027-03-01', is_active: true, checklist: ['Reinigen'], created_at: now, updated_at: now, ...extra,
})
const lock = (extra: Row = {}): Row => ({
  equipment_id: speaker, reason: 'open_repair', reference_id: taskId, detail: 'Gehäuse prüfen', since: '2026-10-05', needed: true, active: false, quantity: 0, saved: true, ...extra,
})
const passedTest = (extra: Row = {}): Row => ({
  id: testId, equipment_id: cable, check_date: '2026-10-05', next_check_date: '2027-10-05', result: 'passed', test_standard: 'vde_0702', performed_by: 'Petra Prüferin',
  visual_inspection_ok: true, functional_test_ok: true, insulation_resistance: 20.5, created_at: now, ...extra,
})

/** Zustandsbehafteter Ersatz mit den Antwortformen des Wartungs- und Inventardienstes. */
async function backend(page: Page, options: { role?: Role; tasks?: Row[]; plans?: Row[]; tests?: Row[]; locks?: Row[]; damages?: Row[]; verified?: () => boolean; fail?: (method: string, path: string) => Reply | undefined } = {}) {
  const tasks = options.tasks ?? [], plans = options.plans ?? [], tests = options.tests ?? [], locks = options.locks ?? [], damages = options.damages ?? []
  const writes: Write[] = [], searches: string[] = [], logs: Row[] = []
  const devices: Row[] = [
    { id: speaker, name: 'Aktivbox', sku: 'BOX-1', serial_number: 'SN-77', status: 'available', quantity_total: 4 },
    { id: cable, name: evil, sku: 'KAB-50', status: 'available', quantity_total: 1 },
  ]
  const paged = (rows: Row[], url: URL): Reply => {
    const current = Number(url.searchParams.get('page') ?? 1), size = Number(url.searchParams.get('per_page') ?? 50)
    return { data: rows.slice((current - 1) * size, current * size), meta: { page: current, per_page: size, total: rows.length } }
  }
  await signIn(page, options.role ?? 'manager')
  await mockApi(page, (request, url) => {
    const path = url.pathname.replace('/api/v1/', ''), method = request.method()
    const failure = options.fail?.(method, path)
    if (failure) return failure
    const [resource, first, second] = path.split('/')
    const body = method === 'GET' ? {} : (request.postDataJSON() ?? {}) as Row
    if (method !== 'GET' && ['maintenance-tasks', 'maintenance-schedules', 'maintenance'].includes(resource)) {
      writes.push({ method, path, body })
      expect(Object.keys(body).filter(key => !ACCEPTED[`${method} ${resource}`]?.includes(key)), `${method} ${path}`).toEqual([])
    }
    if (path === 'config/modules.enabled') return { data: ['warehouse', 'maintenance'] }
    if (path === 'crew') return { data: [{ id: member, first_name: 'Mia', last_name: 'Technik', is_active: true }], meta: { page: 1, per_page: 100, total: 1 } }
    if (path === 'equipment') {
      const search = url.searchParams.get('search') ?? ''
      if (search) searches.push(search)
      return paged(devices.filter(item => String(item.name).toLowerCase().includes(search.toLowerCase())), url)
    }
    if (path === 'equipment/damages') return { data: damages.filter(row => !tasks.some(item => item.id === row.operation_id)) }
    if (resource === 'equipment' && !second) { const found = devices.find(item => item.id === first); return found ? { data: { tenant_id: tenantId, condition: 'good', category_id: '', tags: [], created_at: now, updated_at: now, ...found } } : { status: 404, error: { code: 'NOT_FOUND', message: 'Nicht gefunden' } } }

    if (path === 'maintenance/dashboard') return { data: { stats: {
      total_plans: plans.length, active_plans: plans.length, plans_due: 0, tasks_open: 7, tasks_overdue: 2, repairs_pending: 3, repairs_in_progress: 1, tests_this_month: 4, tests_total: 90, tests_overdue: 5,
    }, locks, locks_verified: options.verified?.() ?? true } }
    if (path === 'maintenance/echeck/limits') return { data: { protection_conductor_max_ohm: 0.3, protection_conductor_custom_max_ohm: 1, insulation_min_mohm: 1, leakage_current_max_ma: 3.5 } }
    if (path === 'maintenance/echeck') {
      if (method === 'GET') return paged(tests.filter(row => !url.searchParams.get('equipment_id') || row.equipment_id === url.searchParams.get('equipment_id')), url)
      const saved = { ...body, created_at: now }
      tests.unshift(saved)
      if (body.result === 'failed') locks.push(lock({ equipment_id: body.equipment_id, reason: 'failed_echeck', reference_id: body.id, detail: body.notes, active: true, quantity: body.hold_quantity ?? 1 }))
      return { status: 201, data: saved }
    }
    if (path === 'maintenance/holds') return { data: locks.filter(row => row.equipment_id === url.searchParams.get('equipment_id')) }
    if (path.startsWith('maintenance/holds/')) {
      const found = locks.find(row => row.reference_id === second)!
      if (method === 'DELETE') { locks.splice(locks.indexOf(found), 1); return { data: null } }
      Object.assign(found, { active: true, quantity: body.quantity ?? devices.find(item => item.id === found.equipment_id)?.quantity_total })
      return { data: found }
    }
    if (resource === 'maintenance-tasks') {
      const state = url.searchParams.get('state'), found = tasks.find(row => row.id === first)
      if (second === 'logs') return paged(logs, url)
      if (method === 'POST') { const saved = task({ checklist: [], ...body, status: 'pending' }); tasks.push(saved); return { status: 201, data: saved } }
      if (!first) return paged(tasks.filter(row => (!state || (state === 'open') === ['pending', 'in_progress'].includes(String(row.status))) && (!url.searchParams.get('schedule_id') || row.schedule_id === url.searchParams.get('schedule_id'))), url)
      if (!found) return { status: 404, error: { code: 'NOT_FOUND', message: 'Aufgabe nicht gefunden' } }
      if (method === 'GET') return { data: { ...found } }
      if (body.updated_at !== found.updated_at) return { status: 409, error: { code: 'CONFLICT', message: 'Die Aufgabe wurde inzwischen geändert. Bitte neu laden.' } }
      const action = second === 'complete' ? 'completed' : ({ in_progress: 'started', pending: 'paused', cancelled: 'cancelled' } as Row)[String(body.status)] ?? 'updated'
      logs.unshift({ id: crypto.randomUUID(), action, notes: body.reason ?? '', created_at: now })
      const changes = Object.fromEntries(Object.entries(body).filter(([key]) => key !== 'reason'))
      Object.assign(found, changes, second === 'complete' ? { status: 'completed', completed_at: now } : {}, { updated_at: new Date(Date.parse(String(found.updated_at)) + 1000).toISOString() })
      return { data: { ...found } }
    }
    if (resource === 'maintenance-schedules') {
      if (method === 'POST') { const saved = plan({ ...body }); plans.push(saved); return { status: 201, data: saved } }
      if (!first) return paged(plans, url)
      if (method === 'PUT') { Object.assign(plans[0], body, { updated_at: '2026-10-05T09:00:00Z' }) }
      return { data: { ...plans[0] } }
    }
    return undefined
  })
  return { writes, searches, tasks, plans, locks }
}

async function fillECheck(page: Page, device: string, visual: string) {
  await page.getByLabel('Equipment').selectOption(device)
  await page.getByLabel('Prüfnorm').selectOption('vde_0702')
  await page.getByLabel('Prüfer *').fill('Petra Prüferin')
  await page.getByLabel('Sichtprüfung').selectOption({ label: visual })
  await page.getByLabel('Funktionsprüfung').selectOption({ label: 'In Ordnung' })
}

test('E-Check: durchgefallene Sichtprüfung wird vollständig gespeichert und sperrt das Gerät', async ({ page }) => {
  const { writes } = await backend(page)
  await page.goto('/maintenance/new-echeck')
  await page.getByRole('button', { name: 'E-Check speichern' }).click()
  await expect(page.getByText('Bitte das Ergebnis der Sichtprüfung angeben.')).toBeVisible()
  await expect(page.getByText('Bitte das Prüfergebnis auswählen.')).toBeVisible()
  expect(writes).toEqual([])

  await fillECheck(page, speaker, 'Nicht in Ordnung')
  await page.getByLabel('Prüfdatum').fill('2026-10-05')
  await page.getByLabel('Isolationswiderstand').fill('20,5')
  await page.getByLabel('Bemerkungen').fill('Gehäuse gerissen')
  await expect(page.getByLabel('Prüfergebnis')).toBeDisabled()
  await expect(page.getByLabel('Prüfergebnis')).toHaveValue('failed')
  await page.getByRole('button', { name: 'E-Check speichern' }).click()

  const saved = page.getByRole('alert').filter({ hasText: 'für den Verleih gesperrt' })
  await expect(saved).toBeVisible()
  expect(writes).toHaveLength(1)
  expect(writes[0].body).toEqual({
    id: expect.stringMatching(/^[0-9a-f-]{36}$/), hold_quantity: 4,
    equipment_id: speaker, check_date: '2026-10-05', result: 'failed', test_standard: 'vde_0702', performed_by: 'Petra Prüferin', measuring_device: '',
    visual_inspection_ok: false, functional_test_ok: true, insulation_resistance: 20.5, limit_reason: '', notes: 'Gehäuse gerissen',
  })
  const panel = page.getByRole('region', { name: 'Verleihsperre' })
  await expect(panel).toContainText('Gehäuse gerissen')
  await expect(panel).toContainText('4 von 4 Stück gesperrt')
  await expect(panel.getByRole('button', { name: 'Sperre aufheben' })).toHaveCount(0)
  await panel.getByLabel('Gesperrte Stückzahl').fill('1')
  await panel.getByRole('button', { name: 'Menge ändern' }).click()
  await expect(panel).toContainText('1 von 4 Stück gesperrt')
  expect(writes[1]).toEqual({ method: 'PUT', path: `maintenance/holds/${writes[0].body.id}`, body: { quantity: 1 } })
})

test('E-Check: Ausfall des Inventars behält die Eingaben, die Wiederholung nutzt dieselbe Kennung', async ({ page }) => {
  let down = true
  const attempts: Row[] = []
  page.on('request', request => { if (request.method() === 'POST' && request.url().endsWith('/maintenance/echeck')) attempts.push(request.postDataJSON() as Row) })
  const { writes } = await backend(page, { fail: (method, path) => down && method === 'POST' && path === 'maintenance/echeck'
    ? { status: 503, error: { code: 'SERVICE_UNAVAILABLE', message: 'Das Inventar ist gerade nicht erreichbar. Es wurde nichts gespeichert.' } } : undefined })
  await page.goto('/maintenance/new-echeck')
  await fillECheck(page, speaker, 'Nicht in Ordnung')
  await page.getByLabel('Bemerkungen').fill('Kabel offen')
  await page.getByLabel('Gesperrte Stückzahl').fill('5')
  await page.getByRole('button', { name: 'E-Check speichern' }).click()
  await expect(page.getByText('Bitte 1 bis 4 Stück angeben.')).toBeVisible()
  expect(attempts).toEqual([])
  await page.getByLabel('Gesperrte Stückzahl').fill('2')
  await page.getByRole('button', { name: 'E-Check speichern' }).click()
  await expect(page.locator('form').getByRole('alert').filter({ hasText: 'Es wurde nichts gespeichert.' })).toBeVisible()
  await expect(page.getByLabel('Bemerkungen')).toHaveValue('Kabel offen')
  await expect(page.getByLabel('Prüfer *')).toHaveValue('Petra Prüferin')
  await expect(page.getByLabel('Gesperrte Stückzahl')).toHaveValue('2')
  down = false
  await page.getByRole('button', { name: 'E-Check speichern' }).click()
  await expect(page.getByRole('region', { name: 'Verleihsperre' })).toContainText('2 von 4 Stück gesperrt')
  expect(attempts).toHaveLength(2)
  expect(attempts[1]).toEqual(attempts[0])
  expect(writes[0].body.id).toBe(attempts[0].id)
})

test('E-Check: bedingt bestanden sperrt nicht, zeigt aber die Auflagen', async ({ page }) => {
  const { writes } = await backend(page)
  await page.goto('/maintenance/new-echeck')
  await fillECheck(page, speaker, 'In Ordnung')
  await page.getByLabel('Prüfergebnis').selectOption('conditional')
  await expect(page.getByLabel('Gesperrte Stückzahl')).toHaveCount(0)
  await page.getByLabel('Bemerkungen').fill('Nur in Innenräumen')
  await page.getByRole('button', { name: 'E-Check speichern' }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'Auflagen: Nur in Innenräumen' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Verleihsperre' })).toHaveCount(0)
  expect(writes[0].body).not.toHaveProperty('hold_quantity')
})

test('E-Check: Messwerte außerhalb der Richtwerte erlauben kein milderes Ergebnis', async ({ page }) => {
  const { writes } = await backend(page)
  await page.goto('/maintenance/new-echeck')
  await fillECheck(page, cable, 'In Ordnung')
  await expect(page.getByText('Den maßgeblichen Wert legt die prüfende Fachkraft fest.', { exact: false })).toBeVisible()
  const conductor = page.getByLabel('Schutzleiterwiderstand'), result = page.getByLabel('Prüfergebnis')
  await conductor.fill('0,3')
  await expect(result).toBeEnabled()
  await conductor.fill('0,45')
  await expect(page.getByText('Außerhalb des Richtwerts (höchstens 0,3 Ohm)')).toBeVisible()
  await expect(result).toHaveValue('failed')
  await expect(result.locator('option', { hasText: /^Bestanden$/ })).toHaveCount(0)

  await page.getByLabel('Abweichender Schutzleiter-Grenzwert').fill('0,6')
  await result.selectOption('passed')
  await page.getByRole('button', { name: 'E-Check speichern' }).click()
  await expect(page.getByText('Bitte begründen, zum Beispiel mit der Leitungslänge.')).toBeVisible()
  expect(writes).toEqual([])
  await page.getByLabel('Begründung des Grenzwerts').fill('50 m Leitung')
  await page.getByRole('button', { name: 'E-Check speichern' }).click()
  await expect(page.getByText('Das Prüfprotokoll wurde gespeichert.')).toBeVisible()
  expect(writes[0].body).toMatchObject({ result: 'passed', protection_conductor_resistance: 0.45, protection_conductor_limit: 0.6, limit_reason: '50 m Leitung' })
})

test('Prüfplakette setzt Gerätenamen als Text', async ({ page }) => {
  await backend(page, { tests: [passedTest(), passedTest({ id: taskId, equipment_id: speaker, result: 'pending', test_standard: null, visual_inspection_ok: null })] })
  await page.context().addInitScript(() => { window.print = () => undefined })
  await page.goto('/maintenance')
  await page.getByRole('tab', { name: 'E-Checks' }).click()
  await expect(page.getByRole('row', { name: /Aktivbox/ })).toContainText('Sicht: nicht erfasst')
  const [popup] = await Promise.all([page.waitForEvent('popup'), page.getByRole('button', { name: 'Prüfplakette' }).click()])
  await expect(popup.locator('body')).toContainText(evil)
  await expect(popup.locator('body')).toContainText('05.10.2027')
  await expect(popup.locator('img')).toHaveCount(0)
  await expect(popup).toHaveTitle('Elektrische Prüfung')
})

test('Aufgabe starten, Checkliste speichern, bearbeiten und abschließen', async ({ page }) => {
  const { writes } = await backend(page, { tasks: [task()] })
  await page.goto('/workshop')
  await page.getByRole('link', { name: 'Gehäuse prüfen' }).click()
  await expect(page.getByText('01.10.2026 (überfällig)')).toBeVisible()
  await page.getByRole('button', { name: 'Starten' }).click()
  await expect(page.getByText('In Bearbeitung')).toBeVisible()
  await expect(page.getByText('Gestartet')).toBeVisible()
  await page.getByLabel('Schrauben prüfen').click()
  await expect(page.getByText('1 von 2 Prüfpunkten erledigt')).toBeVisible()

  await page.getByRole('button', { name: 'Bearbeiten' }).click()
  await page.getByLabel('Zugewiesen an').selectOption(member)
  await page.getByLabel('Fällig am').fill('2026-12-31')
  await page.getByRole('button', { name: 'Änderungen speichern' }).click()
  await expect(page.getByRole('dialog')).toBeHidden()
  await expect(page.getByText('Mia Technik')).toBeVisible()

  await page.getByRole('button', { name: 'Abschließen' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Aufgabe abschließen' }).click()
  await expect(dialog.getByText('Bitte begründen, warum Prüfpunkte offen bleiben.')).toBeVisible()
  await dialog.getByLabel('Was wurde gemacht?').fill('Rückwand getauscht')
  await dialog.getByLabel('Kosten in Euro').fill('49,9')
  await dialog.getByRole('button', { name: 'Aufgabe abschließen' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByText('49,90')).toBeVisible()
  await expect(page.getByText('Rückwand getauscht')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Starten' })).toHaveCount(0)

  expect(writes.map(write => `${write.method} ${write.path}`)).toEqual([...Array(3).fill(`PUT maintenance-tasks/${taskId}`), `PATCH maintenance-tasks/${taskId}/complete`])
  expect(writes[0].body).toEqual({ status: 'in_progress', updated_at: now })
  expect(writes[1].body.checklist).toEqual([{ text: 'Schrauben prüfen', done: true }, { text: 'Hörtest', done: false }])
  expect(writes[2].body).toMatchObject({ assigned_to: member, due_date: '2026-12-31', checklist: [{ text: 'Schrauben prüfen', done: true }, { text: 'Hörtest', done: false }] })
  expect(writes[3].body).toMatchObject({ completion_notes: 'Rückwand getauscht', cost: 4990 })
})

test('Aufgabe pausieren, abbrechen und fremde Änderung melden', async ({ page }) => {
  const { writes, tasks } = await backend(page, { tasks: [task({ status: 'in_progress', checklist: [] })] })
  await page.goto(`/maintenance/tasks/${taskId}`)
  await expect(page.getByText(/NaN/)).toHaveCount(0)
  await page.getByRole('button', { name: 'Pausieren' }).click()
  await expect(page.getByRole('button', { name: 'Starten' })).toBeVisible()
  tasks[0].updated_at = '2026-10-06T08:00:00Z'
  await page.getByRole('button', { name: 'Starten' }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'inzwischen geändert' }).first()).toBeVisible()
  await page.getByRole('button', { name: 'Abbrechen' }).click()
  await page.getByLabel('Grund', { exact: true }).fill('Doppelt gemeldet')
  await page.getByRole('button', { name: 'Aufgabe abbrechen' }).click()
  await expect(page.getByRole('button', { name: 'Wieder öffnen' })).toBeVisible()
  await expect(page.getByText('Doppelt gemeldet')).toBeVisible()
  expect(writes.at(-1)?.body).toEqual({ status: 'cancelled', reason: 'Doppelt gemeldet', updated_at: '2026-10-06T08:00:00Z' })
})

test.describe('Kalendertage', () => {
  test.use({ timezoneId: 'America/Los_Angeles' })
  test('Vorlagen der Branche füllen den Wartungsplan aus', async ({ page }) => {
    await backend(page)
    await page.route('**/api/v1/config/industry_profile', route => route.fulfill({ json: { data: { key: 'industry_profile', tenant_id: tenantId, value: 'construction' }, error: null } }))
    await page.goto('/maintenance')
    await page.getByRole('tab', { name: 'Wartungspläne' }).click()
    await page.getByRole('button', { name: 'Wartungsplan anlegen' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Name des Plans').fill('Eigener Name')
    await dialog.getByLabel('Vorlage').selectOption({ label: 'Kranprüfung' })
    await expect(dialog.getByLabel('Name des Plans')).toHaveValue('Kranprüfung')
    await expect(dialog.getByLabel('Intervall in Tagen')).toHaveValue('365')
    await expect(dialog.getByLabel('Checkliste')).toHaveValue(/Prüfbuch eintragen/)
  })

  test('Wartungsplan anlegen, bearbeiten und deaktivieren', async ({ page }) => {
    const { writes, searches } = await backend(page)
    await page.goto('/maintenance')
    await page.getByRole('tab', { name: 'Wartungspläne' }).click()
    await page.getByRole('button', { name: 'Wartungsplan anlegen' }).click()
    const dialog = page.getByRole('dialog')
    await dialog.getByLabel('Gerät suchen').fill('aktiv')
    await expect.poll(() => searches).toContain('aktiv')
    await dialog.getByLabel('Equipment').selectOption(speaker)
    await dialog.getByLabel('Name des Plans').fill('Halbjahrescheck')
    await dialog.getByLabel('Rhythmus').selectOption('182')
    await dialog.getByLabel('Nächste Fälligkeit').fill('2027-01-15')
    await dialog.getByLabel('Checkliste').fill('Reinigen\n\nLüfter prüfen')
    await dialog.getByRole('button', { name: 'Wartungsplan erstellen' }).click()

    await expect(page.getByRole('heading', { name: 'Halbjahrescheck' })).toBeVisible()
    await expect(page.getByText('15.01.2027')).toBeVisible()
    expect(writes[0].body).toEqual({ equipment_id: speaker, name: 'Halbjahrescheck', interval_days: 182, next_due_at: '2027-01-15', is_active: true, notes: '', checklist: ['Reinigen', 'Lüfter prüfen'] })
    await page.getByRole('button', { name: 'Bearbeiten' }).click()
    await dialog.getByLabel('Intervall in Tagen').fill('90')
    await dialog.getByRole('button', { name: 'Änderungen speichern' }).click()
    await expect(page.getByText('90 Tage')).toBeVisible()
    expect(writes[1].body).toMatchObject({ interval_days: 90, next_due_at: '2027-01-15', updated_at: now })
    await page.getByRole('button', { name: 'Deaktivieren' }).click()
    await expect(page.getByText('Inaktiv, erzeugt keine Aufgaben')).toBeVisible()
    expect(writes[2].body).toEqual({ is_active: false, updated_at: '2026-10-05T09:00:00Z' })
  })
})

test('Werkstatt zeigt Sperrliste, echte Kennzahlen und führt zur Inventur', async ({ page }) => {
  await backend(page, { tasks: [task()], locks: [lock()] })
  await page.goto('/workshop')
  const locks = page.getByRole('region', { name: 'Noch nicht gesperrt' })
  await expect(locks).toContainText('Aktivbox')
  await expect(locks.getByRole('link', { name: 'Offene Reparatur' })).toHaveAttribute('href', `/maintenance/tasks/${taskId}`)
  await expect(page.getByRole('link', { name: 'Zur Inventur' })).toHaveAttribute('href', '/inventory')
  await page.goto('/maintenance')
  await expect(page.locator('.module-stats .module-card', { hasText: 'E-Checks diesen Monat' })).toContainText('4')
})

test('Am Scanner gemeldeter Schaden wird in der Werkstatt mit einem Klick zum Auftrag', async ({ page }) => {
  const project = 'd477bdfd-ed85-418b-86b9-b5f86ebbdc95'
  const returned = 'e477bdfd-ed85-418b-86b9-b5f86ebbdc95', stored = 'f477bdfd-ed85-418b-86b9-b5f86ebbdc95'
  const { writes } = await backend(page, { damages: [
    { operation_id: returned, equipment_id: speaker, equipment_name: 'Aktivbox', origin: 'return', quantity: 2, notes: 'Fader klemmt', project_id: project, reported_at: now },
    { operation_id: stored, equipment_id: cable, equipment_name: evil, origin: 'warehouse', quantity: 1, notes: 'Kabelbruch', reported_at: now },
  ] })
  await page.goto('/workshop')
  const card = page.getByRole('region', { name: 'Gemeldete Schäden ohne Auftrag' })
  const speakerDamage = card.getByRole('article', { name: 'Schaden Aktivbox' })
  await expect(speakerDamage).toContainText('2 Stück beschädigt zurückgenommen und gesperrt.')
  await expect(speakerDamage).toContainText('Fader klemmt')
  await expect(speakerDamage.getByRole('link', { name: 'Projekt öffnen' })).toHaveAttribute('href', `/projects/${project}`)
  await expect(card).toContainText('1 Stück als beschädigt gemeldet und gesperrt.')
  await expect(card).toContainText(evil)
  await speakerDamage.getByRole('button', { name: 'Werkstattauftrag anlegen' }).click()
  await expect(speakerDamage.getByLabel('Titel')).toHaveValue('Schaden bei Rücknahme: Aktivbox')
  await speakerDamage.getByRole('button', { name: 'Auftrag anlegen' }).click()
  await expect(speakerDamage).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Schaden bei Rücknahme: Aktivbox' })).toHaveAttribute('href', `/maintenance/tasks/${returned}`)
  expect(writes).toHaveLength(1)
  expect(writes[0].body).toMatchObject({ id: returned, equipment_id: speaker, task_type: 'repair', description: 'Fader klemmt', hold_quantity: 2 })
})

test('Ohne Verwaltungsrolle bleiben gemeldete Schäden lesbar', async ({ page }) => {
  await backend(page, { role: 'user', damages: [{ operation_id: testId, equipment_id: speaker, equipment_name: 'Aktivbox', origin: 'return', quantity: 1, notes: '', reported_at: now }] })
  await page.goto('/workshop')
  const card = page.getByRole('region', { name: 'Gemeldete Schäden ohne Auftrag' })
  await expect(card).toContainText('Aktivbox')
  await expect(card.getByRole('button')).toHaveCount(0)
})

test('Erledigte Aufgaben erscheinen seitenweise und beim Wartungsplan', async ({ page }) => {
  const tasks = Array.from({ length: 27 }, (_, index) => task({
    id: `${String(index).padStart(8, '0')}-ed85-418b-86b9-b5f86ebbdc95`, title: `Erledigt ${index + 1}`, task_type: 'maintenance', status: 'completed', completed_at: now, schedule_id: planId, schedule_due_on: '2026-10-01',
  }))
  await backend(page, { tasks, plans: [plan()] })
  await page.goto('/maintenance')
  await expect(page.getByText('Keine offenen Einträge.')).toBeVisible()
  await page.getByLabel('Erledigte und abgebrochene anzeigen').check()
  await expect(page.getByRole('link', { name: 'Erledigt 25' })).toBeVisible()
  await expect(page.getByText('Seite 1 von 2 (27 Einträge)')).toBeVisible()
  await page.getByRole('button', { name: 'Weiter', exact: true }).click()
  await expect(page.getByRole('link', { name: 'Erledigt 27' })).toBeVisible()
  await page.goto(`/maintenance/plans/${planId}`)
  await expect(page.getByRole('link', { name: 'Erledigt 1', exact: true })).toBeVisible()
})

test('Dashboard und Geräteseite zeigen Wartungen und E-Checks', async ({ page }) => {
  let failing = false
  await backend(page, { tasks: [task()], fail: (_, path) => path === 'maintenance-tasks' && failing ? { status: 503, error: { code: 'UNAVAILABLE', message: 'Dienst nicht erreichbar' } }
    : path === `maintenance/echeck/${speaker}` ? { data: [passedTest({ equipment_id: speaker, result: 'failed', visual_inspection_ok: false })] } : undefined })
  await page.addInitScript(key => localStorage.setItem(key, JSON.stringify([{ id: 'w', type: 'upcoming-maintenance', collapsed: false }])), STORAGE_KEY)
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Gehäuse prüfen' })).toBeVisible()
  failing = true
  await page.reload()
  await expect(page.getByText('Wartungen konnten nicht geladen werden.', { exact: false })).toBeVisible()
  await page.goto(`/equipment/${speaker}`)
  await expect(page.getByText('Der letzte E-Check wurde nicht bestanden.', { exact: false })).toBeVisible()
  await expect(page.getByRole('table').filter({ hasText: 'Petra Prüferin' })).toContainText('Isolation: 20,5 MOhm')
})

test('Altbestand: Alle sperren meldet Teilerfolge und lässt sich wiederholen', async ({ page }) => {
  let down = true
  const { writes } = await backend(page, { locks: [lock(), lock({ equipment_id: cable, reason: 'failed_echeck', reference_id: testId })],
    fail: (method, path) => down && method === 'PUT' && path.endsWith(testId) ? { status: 503, error: { code: 'SERVICE_UNAVAILABLE', message: 'Das Inventar ist gerade nicht erreichbar.' } } : undefined })
  await page.goto('/workshop')
  const open = page.getByRole('region', { name: 'Noch nicht gesperrt' }), locked = page.getByRole('region', { name: 'Für den Verleih gesperrt' })
  await expect(open.getByRole('row')).toHaveCount(3)
  await expect(locked).toHaveCount(0)
  expect(writes).toEqual([])
  await open.getByRole('button', { name: 'Alle sperren' }).click()
  await page.getByRole('button', { name: 'Jetzt sperren' }).click()
  await expect(page.getByRole('alert').filter({ hasText: '1 gesperrt, 1 nicht gesperrt' })).toContainText('Das Inventar ist gerade nicht erreichbar.')
  await expect(locked).toContainText('4 Stück gesperrt')
  await expect(open.getByRole('row')).toHaveCount(2)
  down = false
  await open.getByRole('button', { name: 'Alle sperren' }).click()
  await page.getByRole('button', { name: 'Jetzt sperren' }).click()
  await expect(open).toHaveCount(0)
  await expect(locked.getByRole('row')).toHaveCount(3)
  expect(writes.map(write => write.body)).toEqual([{}, {}])
})

test('Fehlgeschlagenes Aufheben wird erneut angeboten', async ({ page }) => {
  let down = true
  const { locks } = await backend(page, { tasks: [task({ status: 'completed', completed_at: now, hold_active: true })], locks: [lock({ needed: false, active: true, quantity: 4 })],
    fail: method => down && method === 'DELETE' ? { status: 503, error: { code: 'SERVICE_UNAVAILABLE', message: 'Die Verleihsperre bleibt bestehen.' } } : undefined })
  await page.goto(`/maintenance/tasks/${taskId}`)
  const panel = page.getByRole('region', { name: 'Verleihsperre' })
  await expect(panel).toContainText('Der Grund ist entfallen')
  await panel.getByRole('button', { name: 'Sperre aufheben' }).click()
  await expect(panel.getByRole('alert')).toContainText('Die Verleihsperre bleibt bestehen.')
  expect(locks).toHaveLength(1)
  await page.goto('/workshop')
  await expect(page.getByRole('region', { name: 'Für den Verleih gesperrt' })).toContainText('Grund entfallen')
  down = false
  await page.getByRole('button', { name: 'Sperre aufheben' }).click()
  await expect(page.getByRole('region', { name: 'Für den Verleih gesperrt' })).toHaveCount(0)
  expect(locks).toEqual([])
})

test('Sperre ohne Vorgang lässt sich in der Werkstatt aufheben, nicht abgeglichener Stand ist erkennbar', async ({ page }) => {
  let verified = false
  const { locks } = await backend(page, { verified: () => verified, locks: [lock({ needed: false, active: true, quantity: 1, saved: false })] })
  await page.goto('/workshop')
  const notice = page.getByRole('alert').filter({ hasText: 'zuletzt bekannte Stand' }), locked = page.getByRole('region', { name: 'Für den Verleih gesperrt' })
  await expect(notice).toBeVisible()
  await expect(locked).toContainText('Kein Vorgang gespeichert')
  await expect(locked.getByRole('link', { name: 'Offene Reparatur' })).toHaveCount(0)
  verified = true
  await locked.getByRole('button', { name: 'Sperre aufheben' }).click()
  await expect(locked).toHaveCount(0)
  await expect(notice).toHaveCount(0)
  expect(locks).toEqual([])
})

test('Reparatur eines Mengenartikels sperrt die gewählte Stückzahl', async ({ page }) => {
  const { writes } = await backend(page)
  await page.goto('/workshop')
  await page.getByRole('button', { name: 'Reparatur melden' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Equipment').selectOption(speaker)
  await expect(dialog.getByLabel('Gesperrte Stückzahl')).toHaveValue('4')
  await dialog.getByLabel('Gesperrte Stückzahl').fill('1')
  await dialog.getByLabel('Titel').fill('Hochtöner')
  await dialog.getByLabel('Defektbeschreibung').fill('Kein Ton')
  await dialog.getByRole('button', { name: 'Reparatur erstellen' }).click()
  await expect(dialog).toBeHidden()
  expect(writes[0].body).toMatchObject({ equipment_id: speaker, task_type: 'repair', hold_quantity: 1, id: expect.any(String) })
})

test('Ohne Schreibrecht fehlen die Aktionen, Ladefehler bleiben sichtbar', async ({ page }) => {
  let failing = false
  await backend(page, { role: 'user', tasks: [task()], locks: [lock()], fail: (_, path) => failing && path === 'maintenance-tasks' ? { status: 500, error: { code: 'INTERNAL', message: 'pq: kaputt' } } : undefined })
  await page.goto(`/maintenance/tasks/${taskId}`)
  await expect(page.getByRole('button', { name: 'Bericht drucken' })).toBeVisible()
  for (const name of ['Starten', 'Abschließen', 'Bearbeiten', 'Abbrechen', 'Für Verleih sperren']) await expect(page.getByRole('button', { name })).toHaveCount(0)
  await expect(page.getByLabel('Hörtest')).toBeDisabled()
  await expect(page.getByRole('region', { name: 'Verleihsperre' })).toContainText('Noch nicht gesperrt.')
  failing = true
  await page.goto('/maintenance')
  await expect(page.getByRole('alert').filter({ hasText: 'Aufgaben konnten nicht geladen werden.' })).toBeVisible()
  await expect(page.getByText('Keine offenen Einträge.')).toHaveCount(0)
  await expect(page.getByText('pq: kaputt')).toHaveCount(0)
})
