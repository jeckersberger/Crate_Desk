import { pick } from './picker.fixture'
import { test, expect, type Page } from '@playwright/test'

const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d', project = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const definitionId = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', instanceId = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc', now = '2026-12-01T12:00:00Z'
type Row = Record<string, unknown>
const uuid = (n: number) => `${String(n).padStart(8, '0')}-bbbb-4bbb-8bbb-bbbbbbbbbbbb`
const step = (name: string, notify = false): Row => ({ name, description: '', ...(notify ? { notify_user_id: actor, notify_user_name: 'Alex Beispiel' } : {}) })
const definitionRow = (over: Row = {}): Row => ({ id: definitionId, tenant_id: tenant, name: 'Rücknahme', description: 'Nach der Show', steps: [step('Zählen'), step('Prüfen', true)], is_active: true, instance_count: 0, created_at: now, updated_at: now, ...over })
const entry = (n: number, action: string, at = 0, comment = ''): Row => ({ id: uuid(n), step: at, action, performed_by: actor, performed_by_name: 'fixture@example.invalid', comment, created_at: now })
const instanceRow = (over: Row = {}): Row => ({ id: instanceId, definition_id: definitionId, definition_name: 'Rücknahme', tenant_id: tenant, reference_type: '', reference_label: 'Stadtfest', steps: [step('Zählen'), step('Prüfen', true)], current_step: 0, status: 'active', revision: 1, notes: '', started_by: actor, started_by_name: 'fixture@example.invalid', started_at: now, actions: [entry(1, 'started')], ...over })

interface Setup { role?: string; definitions?: Row[]; instances?: Row[]; notifyFails?: boolean }

/** Zustandsbehafteter Ersatz für den Dienst: speichert und prüft wie das Backend. */
async function service(page: Page, { role = 'manager', definitions = [definitionRow()], instances = [], notifyFails }: Setup = {}) {
  const state = { definitions, instances, writes: [] as { method: string; path: string; body: Row | null }[], notifyFails }
  await page.addInitScript(({ tenant, actor, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ role, sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, email: 'fixture@example.invalid', name: 'Dispo' } } }))
  }, { tenant, actor, role })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname, method = request.method()
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    const fail = (status: number, message: string) => route.fulfill({ status, json: { data: null, error: { code: 'ERROR', message } } })
    const list = (rows: Row[]) => route.fulfill({ json: { data: rows, meta: { page: 1, per_page: Number(url.searchParams.get('per_page')), ...(rows.length ? { total: rows.length } : {}) }, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(['workflow'])
    if (path === '/api/v1/projects') return list([{ id: project, tenant_id: tenant, name: 'Stadtfest', status: 'active', start_date: '2027-05-01', end_date: '2027-05-03' }])
    if (path === '/api/v1/users/') return reply([{ id: actor, tenant_id: tenant, email: 'fixture@example.invalid', first_name: 'Alex', last_name: 'Beispiel', role: 'manager', is_active: true, last_login: null, created_at: now, updated_at: now }])
    if (path === '/api/v1/workflow-templates') return reply([{ name: 'Elektroprüfung', description: 'Fällige Prüfungen', steps: [step('Fällige Geräte zusammengestellt'), step('Prüfung durchgeführt')] }])
    if (path.startsWith('/api/v1/workflow') && method !== 'GET') {
      const body = request.postDataJSON() as Row | null
      state.writes.push({ method, path, body })
      const exact = (...fields: string[]) => Object.keys(body ?? {}).sort().join() === fields.sort().join()
      const bad = () => fail(400, 'Die übermittelten Daten sind ungültig.')
      const named = (steps: Row[]) => steps.map(({ notify_user_id, ...rest }) => ({ ...rest, ...(notify_user_id ? { notify_user_id, notify_user_name: 'Alex Beispiel' } : {}) }))
      if (path === '/api/v1/workflow-definitions/from-template') {
        if (!exact('template_name')) return bad()
        const row = definitionRow({ id: uuid(60), name: body!.template_name, steps: [step('Fällige Geräte zusammengestellt'), step('Prüfung durchgeführt')] })
        state.definitions.push(row); return reply(row, 201)
      }
      if (path.startsWith('/api/v1/workflow-definitions')) {
        if (!exact('name', 'description', 'steps') && !(method === 'PUT' && exact('is_active'))) return bad()
        if ((body!.steps as Row[] | undefined)?.some(item => Object.keys(item).sort().join() !== 'description,name,notify_user_id')) return bad()
        const change = { ...body, ...(body!.steps ? { steps: named(body!.steps as Row[]) } : {}) }
        if (method === 'POST') { const row = definitionRow({ id: uuid(61), ...change }); state.definitions.push(row); return reply(row, 201) }
        const row = state.definitions.find(item => path.endsWith(String(item.id)))!
        return reply(Object.assign(row, change))
      }
      if (path === '/api/v1/workflow-instances') {
        if (!exact('definition_id', 'reference_type', 'reference_id', 'reference_label', 'notes')) return bad()
        if ((body!.reference_type === 'project') !== (body!.reference_id !== null) || body!.reference_id && body!.reference_label) return fail(400, 'Ungültige Zuordnung.')
        const row = instanceRow({ reference_type: body!.reference_type, reference_label: body!.reference_id ? 'Stadtfest' : body!.reference_label, notes: body!.notes })
        state.instances.push(row); return reply(row, 201)
      }
      const row = state.instances[0], steps = row.steps as Row[], history = row.actions as Row[]
      const mine = role === 'user' && path.endsWith('/action') && body?.action === 'complete' && steps[Number(row.current_step)]?.notify_user_id === actor
      if (role !== 'admin' && role !== 'manager' && !mine) return fail(403, 'Keine Berechtigung.')
      const notify = () => { if (row.status === 'active' && steps[Number(row.current_step)]?.notify_user_id) history.push(entry(history.length + 200, state.notifyFails ? 'notify_failed' : 'notified', Number(row.current_step), 'Alex Beispiel')) }
      if (path.endsWith('/notify')) { notify(); return reply(row) }
      if (!exact('action', 'comment', 'expected_revision')) return bad()
      if (body!.expected_revision !== row.revision) return fail(409, 'Der Ablauf wurde zwischenzeitlich geändert.')
      const current = Number(row.current_step)
      if (body!.action === 'complete') { history.push(entry(history.length + 200, 'complete', current, String(body!.comment))); row.current_step = current + 1; if (current + 1 === steps.length) Object.assign(row, { status: 'completed', completed_at: now }) }
      else if (body!.action === 'reopen') { history.push(entry(history.length + 200, 'reopen', current - 1)); Object.assign(row, { current_step: current - 1, status: 'active', completed_at: undefined }) }
      else if (body!.action === 'cancel') { history.push(entry(history.length + 200, 'cancel', current, String(body!.comment))); Object.assign(row, { status: 'cancelled', completed_at: now }) }
      else return fail(400, 'Unbekannte Aktion.')
      row.revision = Number(row.revision) + 1
      if (body!.action === 'complete') notify()
      return reply(row)
    }
    if (path === '/api/v1/workflow-definitions') return list(state.definitions)
    if (path === '/api/v1/workflow-instances') return list(state.instances.map(row => ({ ...row, actions: undefined })))
    if (path.startsWith('/api/v1/workflow-instances/')) return reply(state.instances[0])
    return reply([])
  })
  return state
}
const dialog = (page: Page, name: string) => page.getByRole('dialog', { name })

test('Definition mit Schritten anlegen, umsortieren und wieder laden', async ({ page }) => {
  const state = await service(page, { definitions: [] })
  await page.goto('/workflows')
  await page.getByRole('tab', { name: 'Definitionen' }).click()
  await page.getByRole('button', { name: 'Definition anlegen' }).click()
  const form = dialog(page, 'Definition anlegen')
  await form.getByLabel('Name *').fill('Verladung')
  await form.getByRole('button', { name: 'Definition speichern' }).click()
  await expect(form.getByRole('alert')).toHaveText('Jeder Schritt braucht eine Bezeichnung.')
  expect(state.writes).toHaveLength(0)
  await form.getByRole('button', { name: 'Schritt hinzufügen' }).click()
  await form.getByLabel('Bezeichnung *').nth(0).fill('Laden')
  await form.getByLabel('Bezeichnung *').nth(1).fill('Packen')
  await form.getByLabel('Zuständig (wird in CrateDesk benachrichtigt)').nth(0).selectOption({ label: 'Alex Beispiel' })
  await form.getByRole('button', { name: 'Schritt 2 nach oben' }).click()
  await form.getByRole('button', { name: 'Definition speichern' }).click()
  await expect(form).toBeHidden()
  expect(state.writes).toEqual([{ method: 'POST', path: '/api/v1/workflow-definitions', body: { name: 'Verladung', description: '', steps: [{ name: 'Packen', description: '', notify_user_id: null }, { name: 'Laden', description: '', notify_user_id: actor }] } }])
  await page.reload()
  await page.getByRole('tab', { name: 'Definitionen' }).click()
  await expect(page.getByRole('article', { name: 'Verladung' }).getByRole('listitem')).toHaveText(['Packen', 'Laden (benachrichtigt Alex Beispiel)'])
})

test('Vorlage übernehmen und Definition deaktivieren', async ({ page }) => {
  const state = await service(page, { definitions: [] })
  await page.goto('/workflows')
  await page.getByRole('tab', { name: 'Definitionen' }).click()
  await page.getByRole('button', { name: 'Aus Vorlage' }).click()
  await dialog(page, 'Vorlage übernehmen').getByRole('button', { name: 'Übernehmen' }).click()
  const card = page.getByRole('article', { name: 'Elektroprüfung' })
  await card.getByRole('button', { name: 'Deaktivieren' }).click()
  await expect(card.getByText('Deaktiviert', { exact: true })).toBeVisible()
  await expect(card.getByRole('button', { name: 'Starten' })).toHaveCount(0)
  expect(state.writes.map(write => write.body)).toEqual([{ template_name: 'Elektroprüfung' }, { is_active: false }])
})

test('Ablauf für ein Projekt starten, abhaken, wieder öffnen und abschließen', async ({ page }) => {
  const state = await service(page)
  await page.goto('/workflows')
  await page.getByRole('button', { name: 'Ablauf starten' }).click()
  const start = dialog(page, 'Ablauf starten')
  await start.getByLabel('Definition *').selectOption({ label: 'Rücknahme' })
  await pick(start, 'Projekt', 'Stadtfest')
  await start.getByRole('button', { name: 'Ablauf starten' }).click()
  await expect.poll(() => state.writes[0]?.body).toEqual({ definition_id: definitionId, reference_type: 'project', reference_id: project, reference_label: '', notes: '' })

  const detail = dialog(page, 'Rücknahme')
  await detail.getByLabel('Bemerkung').fill('Vollständig')
  await detail.getByRole('button', { name: '„Zählen“ erledigt' }).click()
  await expect(detail.getByText('Benachrichtigung zugestellt: Prüfen')).toBeVisible()
  await expect(detail.getByText('Vollständig')).toBeVisible()
  await detail.getByRole('button', { name: 'Letzten Schritt wieder öffnen' }).click()
  await detail.getByRole('button', { name: '„Zählen“ erledigt' }).click()
  await detail.getByRole('button', { name: '„Prüfen“ erledigt' }).click()
  await expect(detail.getByText('Abgeschlossen')).toBeVisible()
  expect(state.writes.slice(1).map(write => write.body)).toEqual([
    { action: 'complete', comment: 'Vollständig', expected_revision: 1 },
    { action: 'reopen', comment: '', expected_revision: 2 },
    { action: 'complete', comment: '', expected_revision: 3 },
    { action: 'complete', comment: '', expected_revision: 4 },
  ])
  await page.reload()
  await page.getByLabel('Status').selectOption('completed')
  await expect(page.getByRole('row', { name: /Rücknahme.*Stadtfest.*2 von 2 erledigt/ })).toBeVisible()
})

test('eine fehlgeschlagene Benachrichtigung wird offen angezeigt und kann wiederholt werden', async ({ page }) => {
  const state = await service(page, { instances: [instanceRow({ current_step: 1 })], notifyFails: true })
  await page.goto('/workflows')
  await page.getByRole('button', { name: 'Rücknahme Stadtfest öffnen' }).click()
  const detail = dialog(page, 'Rücknahme')
  await detail.getByRole('button', { name: 'Erneut benachrichtigen' }).click()
  await expect(detail.getByText('Benachrichtigung fehlgeschlagen: Prüfen')).toBeVisible()
  state.notifyFails = false
  await detail.getByRole('button', { name: 'Erneut benachrichtigen' }).click()
  await expect(detail.getByText('Benachrichtigung zugestellt: Prüfen')).toBeVisible()
  expect(state.writes.map(write => write.path)).toEqual(Array(2).fill(`/api/v1/workflow-instances/${instanceId}/notify`))
})

test('Abbrechen verlangt eine Bestätigung und speichert den Grund', async ({ page }) => {
  const state = await service(page, { instances: [instanceRow()] })
  await page.goto('/workflows')
  await page.getByRole('button', { name: 'Rücknahme Stadtfest öffnen' }).click()
  const detail = dialog(page, 'Rücknahme')
  await detail.getByLabel('Bemerkung').fill('Kunde sagt ab')
  await detail.getByRole('button', { name: 'Ablauf abbrechen' }).click()
  const confirm = dialog(page, 'Ablauf abbrechen?')
  await expect(confirm).toContainText('Kunde sagt ab')
  expect(state.writes).toHaveLength(0)
  await confirm.getByRole('button', { name: 'Ablauf abbrechen' }).click()
  await expect(detail.getByText('Abgebrochen', { exact: true })).toBeVisible()
  await expect(detail.getByLabel('Bemerkung')).toHaveCount(0)
  expect(state.writes[0].body).toEqual({ action: 'cancel', comment: 'Kunde sagt ab', expected_revision: 1 })
})

test('ein veralteter Stand wird gemeldet und neu geladen', async ({ page }) => {
  const state = await service(page, { instances: [instanceRow()] })
  await page.goto('/workflows')
  await page.getByRole('button', { name: 'Rücknahme Stadtfest öffnen' }).click()
  const detail = dialog(page, 'Rücknahme')
  await expect(detail.getByRole('button', { name: '„Zählen“ erledigt' })).toBeVisible()
  Object.assign(state.instances[0], { revision: 2, current_step: 1 })
  await detail.getByRole('button', { name: '„Zählen“ erledigt' }).click()
  await expect(detail.getByRole('alert')).toHaveText('Der Ablauf wurde zwischenzeitlich geändert.')
  await expect(detail.getByRole('button', { name: '„Prüfen“ erledigt' })).toBeVisible()
})

test('Betrachter sehen Abläufe ohne Schreibaktionen', async ({ page }) => {
  await service(page, { role: 'viewer', instances: [instanceRow()] })
  await page.goto('/workflows')
  await expect(page.getByRole('button', { name: 'Ablauf starten' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Rücknahme Stadtfest öffnen' }).click()
  await expect(dialog(page, 'Rücknahme').getByRole('list', { name: 'Schritte' }).getByRole('listitem')).toHaveCount(2)
  await expect(dialog(page, 'Rücknahme').getByRole('button', { name: /erledigt|abbrechen/ })).toHaveCount(0)
})

test('die zuständige Person hakt nur ihren eigenen aktuellen Schritt ab', async ({ page }) => {
  const state = await service(page, { role: 'user', instances: [instanceRow({ steps: [step('Zählen'), step('Prüfen', true), step('Abrechnen')] })] })
  await page.goto('/workflows')
  await expect(page.getByRole('row', { name: /Rücknahme.*Zählen/ })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Ablauf starten' })).toHaveCount(0)
  const open = page.getByRole('button', { name: 'Rücknahme Stadtfest öffnen' }), detail = dialog(page, 'Rücknahme')
  const actions = detail.getByRole('button', { name: /erledigt|abbrechen|wieder öffnen|benachrichtigen/ })
  await open.click()
  await expect(detail.getByRole('list', { name: 'Schritte' }).getByRole('listitem')).toHaveCount(3)
  await expect(actions).toHaveCount(0) // Schritt 1 ist niemandem zugeordnet

  Object.assign(state.instances[0], { current_step: 1, revision: 2 })
  await page.reload()
  await open.click()
  await expect(actions).toHaveText(['„Prüfen“ erledigt'])
  await detail.getByLabel('Bemerkung').fill('Kabel ersetzt')
  await actions.click()
  await expect(detail.getByText('Erledigt: Prüfen')).toBeVisible()
  await expect(actions).toHaveCount(0) // der nächste Schritt gehört wieder anderen
  expect(state.writes.map(write => write.body)).toEqual([{ action: 'complete', comment: 'Kabel ersetzt', expected_revision: 2 }])
})

test('ein zugeordneter Betrachter kann seinen Schritt nicht abhaken', async ({ page }) => {
  await service(page, { role: 'viewer', instances: [instanceRow({ current_step: 1 })] })
  await page.goto('/workflows')
  await page.getByRole('button', { name: 'Rücknahme Stadtfest öffnen' }).click()
  await expect(dialog(page, 'Rücknahme').getByText('An der Reihe')).toBeVisible()
  await expect(dialog(page, 'Rücknahme').getByRole('button', { name: /erledigt/ })).toHaveCount(0)
})
