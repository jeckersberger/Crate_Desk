import { test, expect, type Page } from '@playwright/test'
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const equipment = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75', second = '97fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const locationA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', locationB = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', checkId = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc'
const now = '2026-09-28T12:00:00Z'
async function fixture(page: Page, mode = '') {
  const writes: { path: string; body: Record<string, unknown> }[] = [], catalogPages: number[] = []
  let disconnected = false
  const resolutions = new Map<string, Record<string, unknown>>()
  let exists = mode !== 'create' && mode !== 'lost-create'
  let check = { id: checkId, tenant_id: tenant, status: 'in_progress', revision: 1, location_ids: [locationA] as (string | null)[], scope_mode: 'all', equipment_count: 2, line_count: 2, measured_line_count: 0, created_by: actor, created_at: now, completed_by: null as string | null, completed_at: null as string | null, notes: 'Monatsinventur – Testdaten' }
  const baseline = (id: string) => ({ equipment_id: id, stock_revision: 3, quantity_total: (id === equipment ? 8 : 2) + (mode === 'transit' ? 5 : 0), quantity_in_transit: mode === 'transit' ? 5 : 0, quantity_available: id === equipment ? 5 : 2, quantity_blocked: id === equipment ? 1 : 0, quantity_outstanding: id === equipment ? 2 : 0, prepared_remaining: 0, condition: 'good', status: 'available', is_active: true, reconciliation_required: false, conflicts: [], locations: [{ location_id: locationA, quantity_available: id === equipment ? 4 : 2, quantity_blocked: id === equipment ? 1 : 0 }, { location_id: locationB, quantity_available: id === equipment ? 1 : 0, quantity_blocked: 0 }], unassigned_available: 0, unassigned_blocked: 0 })
  let equipmentRows = [equipment, second].map(id => ({ equipment_id: id, name: id === equipment ? 'LED Scheinwerfer' : 'Lautsprecher', barcode: id === equipment ? 'LED-1' : 'SPK-2', frozen_at: now, baseline: baseline(id), rfid: { equipment_id: id, rfid_tag: id === equipment || mode === 'ambiguous-rfid' ? 'E200001' : 'E200002', rfid_revision: 1 }, current_stock_revision: mode === 'changed-stock' ? 4 : 3 }))
  const initialLines = () => equipmentRows.flatMap(e => check.location_ids.map(id => ({ equipment_id: e.equipment_id, location_id: id, expected_stock_revision: e.baseline.stock_revision, expected_available: id ? e.baseline.locations.find(l => l.location_id === id)?.quantity_available || 0 : 0, expected_blocked: id ? e.baseline.locations.find(l => l.location_id === id)?.quantity_blocked || 0 : 0, measured_available: null as number | null, measured_blocked: null as number | null, recorded_by: null as string | null, recorded_at: null as string | null, notes: '' })))
  let lines = initialLines(), completion: Record<string, unknown> | null = null
  const receipts = new Map<string, Record<string, unknown>>()
  await page.addInitScript(({ tenant, actor, mode }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ role: mode === 'viewer' ? 'viewer' : mode === 'user' ? 'user' : 'manager', sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, name: 'Lagerteam', email: 'test@example.invalid' } } }))
  }, { tenant, actor, mode })
  await page.route('**/api/v1/**', async route => {
    if (disconnected) return route.abort('internetdisconnected')
    const request = route.request(), url = new URL(request.url()), path = url.pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === '/api/v1/locations' && mode === 'catalog-error') return reply(null, 503)
    if (path === '/api/v1/locations') { const page = Number(url.searchParams.get('page')); catalogPages.push(page); return route.fulfill({ json: { data: [{ id: page === 1 ? locationA : locationB, code: page === 1 ? 'A-01' : 'B-02', tenant_id: tenant, is_active: true }], meta: { page, per_page: 1, total: 2 }, error: null } }) }
    if (path === '/api/v1/equipment') return route.fulfill({ json: { data: [{ id: equipment, name: 'LED Scheinwerfer' }, { id: second, name: 'Lautsprecher' }].map(e => ({ ...e, tenant_id: tenant, sku: '', barcode: '', serial_number: '', is_active: true })), meta: { page: 1, per_page: 25, total: 2 }, error: null } })
    if (path.startsWith('/api/v1/scan/resolve/')) return reply({ id: equipment, tenant_id: tenant, name: 'LED Scheinwerfer' })
    if (path === '/api/v1/inventory-checks') return route.fulfill({ json: { data: [{ id: checkId, tenant_id: tenant, notes: 'Alte Anwesenheitsprüfung', status: 'completed', started_at: now }], meta: { page: 1, per_page: 100, total: 1 }, error: null } })
    if (path === `/api/v1/inventory-checks/${checkId}`) return reply({ check: { id: checkId, tenant_id: tenant, notes: 'Alte Anwesenheitsprüfung', status: 'completed', started_at: now }, items: [] })
    if (path === '/api/v1/stock-counts' && request.method() === 'GET') return route.fulfill({ json: { data: exists ? [check] : [], meta: { page: 1, per_page: 100, ...(exists ? { total: 1 } : {}) }, error: null } })
    if (path === `/api/v1/stock-counts/${checkId}` && request.method() === 'GET') {
      if (mode === 'refresh-error' && writes.length || mode === 'refresh-completion' && check.status === 'completed') return reply(null, 503)
      return reply(mode === 'bad-read' ? { check, equipment: equipmentRows, lines: [] } : { check, equipment: equipmentRows, lines, completion })
    }
    if (path.includes('/operations/') && path.endsWith('/resolve')) {
      const body = request.postDataJSON(), command = body.command, op = command.operation_id
      writes.push({ path, body })
      let resolution = resolutions.get(op)
      if (!resolution) { const receipt = receipts.get(op) || null; resolution = { operation_id: op, count_id: checkId, actor_id: actor, tenant_id: tenant, action: command.action || 'create', outcome: receipt ? 'accepted' : 'cancelled', command_hash: 'a'.repeat(64), resolved_at: now, command, receipt }; resolutions.set(op, resolution) }
      if (mode === 'resolve-wrong') return reply({ ...resolution, command: { ...command, measured_available: 99 } })
      if (mode === 'resolve-lost' && writes.filter(w => w.path.endsWith('/resolve')).length === 1) return route.abort('failed')
      return reply(resolution)
    }
    if (path.startsWith('/api/v1/stock-counts') && request.method() === 'POST') {
      const body = request.postDataJSON(); writes.push({ path, body })
      if (mode.startsWith('resolve-') && writes.length === 1) return route.abort('failed')
      if (resolutions.get(body.operation_id)?.outcome === 'cancelled') return reply(null, 409)
      if (mode === 'stale' && writes.length === 1) { check = { ...check, revision: check.revision + 1 }; return route.fulfill({ status: 409, json: { error: { message: 'Inventur wurde zwischenzeitlich geändert.' } } }) }
      let result = receipts.get(body.operation_id)
      if (!result) {
        let changedLines = lines, changes: Record<string, unknown>[] = []
        if (path === '/api/v1/stock-counts') {
          exists = true; check = { ...check, notes: body.notes, location_ids: body.location_ids, scope_mode: body.equipment_ids ? 'subset' : 'all' }
          if (body.equipment_ids) equipmentRows = equipmentRows.filter(e => body.equipment_ids.includes(e.equipment_id))
          lines = initialLines(); changedLines = []; check = { ...check, equipment_count: equipmentRows.length, line_count: lines.length }
        } else {
          if (body.expected_revision !== check.revision) return route.fulfill({ status: 409, json: { error: { message: 'Inventur wurde zwischenzeitlich geändert.' } } })
          check = { ...check, revision: check.revision + 1 }
          if (body.action === 'measure') { lines = lines.map(l => l.equipment_id === body.equipment_id && l.location_id === body.location_id ? { ...l, measured_available: body.measured_available, measured_blocked: body.measured_blocked, notes: body.notes || '', recorded_by: actor, recorded_at: now } : l); changedLines = lines.filter(l => l.equipment_id === body.equipment_id && l.location_id === body.location_id); check = { ...check, measured_line_count: lines.filter(l => l.measured_available !== null).length } }
          if (body.action === 'recount_equipment') { equipmentRows = equipmentRows.map(e => e.equipment_id === body.equipment_id ? { ...e, baseline: { ...e.baseline, stock_revision: e.current_stock_revision } } : e); lines = lines.map(l => l.equipment_id === body.equipment_id ? { ...l, expected_stock_revision: 4, measured_available: null, measured_blocked: null, recorded_by: null, recorded_at: null } : l); changedLines = lines.filter(l => l.equipment_id === body.equipment_id); check = { ...check, measured_line_count: lines.filter(l => l.measured_available !== null).length } }
          if (body.action === 'cancel') { check = { ...check, status: 'cancelled' }; changedLines = [] }
          if (body.action === 'complete') {
            check = { ...check, status: 'completed', completed_by: actor, completed_at: now }
            changes = equipmentRows.map(e => { const before = e.baseline, after = structuredClone(before); after.stock_revision++; for (const l of lines.filter(l => l.equipment_id === e.equipment_id)) { after.quantity_available += Number(l.measured_available) - l.expected_available; after.quantity_blocked += Number(l.measured_blocked) - l.expected_blocked; const target = after.locations.find(p => p.location_id === l.location_id); if (target) { target.quantity_available = Number(l.measured_available); target.quantity_blocked = Number(l.measured_blocked) } else { after.unassigned_available = Number(l.measured_available); after.unassigned_blocked = Number(l.measured_blocked) } } after.quantity_total = after.quantity_available + after.quantity_blocked + after.quantity_outstanding + after.quantity_in_transit; return { equipment_id: e.equipment_id, before, after } }); changedLines = lines
          }
        }
        result = structuredClone({ operation_id: body.operation_id, action: body.action || 'create', count_id: checkId, actor_id: actor, accepted_at: now, reason: body.reason || '', check, lines: changedLines, changes })
        receipts.set(body.operation_id, result)
        if (body.action === 'complete') completion = result
      }
      if ((mode === 'lost' || mode === 'lost-create') && writes.length === 1 || mode === 'lost-second' && writes.length === 2) return route.abort('failed')
      if (mode === 'wrong-completion' && body.action === 'complete') { const broken = structuredClone(result); const changes = broken.changes as { before: { quantity_outstanding: number; quantity_total: number }; after: { quantity_outstanding: number; quantity_total: number } }[]; changes[0].before.quantity_outstanding++; changes[0].before.quantity_total++; changes[0].after.quantity_outstanding++; changes[0].after.quantity_total++; return reply(broken) }
      if (mode === 'wrong') return reply({ ...result, actor_id: second })
      return reply(result)
    }
    return reply([])
  })
  await page.goto('/inventory' + (exists ? '?count=' + checkId : ''))
  return { writes, catalogPages, disconnect: () => { disconnected = true }, reconnect: () => { disconnected = false } }
}
async function countRows(page: Page) {
  await page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true }).fill('0')
  await page.getByLabel('Gesperrt LED Scheinwerfer A-01', { exact: true }).fill('1')
  await page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true }).fill('4')
  await page.getByLabel('Gesperrt Lautsprecher A-01', { exact: true }).fill('0')
}
async function complete(page: Page) {
  await page.getByText('Equipment neu zählen oder Inventur abschließen', { exact: true }).click()
  await page.getByLabel('Abschlussgrund').fill('Zählung gemeinsam geprüft')
  await page.getByLabel('Ich habe alle Zählwerte').check()
  await page.getByRole('button', { name: 'Geprüfte Inventur abschließen' }).click()
}
test('scope uses all catalog pages and omission selects all equipment server side', async ({ page }) => {
  const { writes, catalogPages } = await fixture(page, 'create')
  await page.getByText('Neue Inventur starten', { exact: true }).click(); await page.getByLabel('Bezeichnung', { exact: true }).fill('Vollzählung')
  await page.getByRole('button', { name: 'Alle Lagerorte und nicht zugeordnet' }).click(); await page.getByRole('button', { name: 'Zählung anlegen' }).click()
  await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.')
  expect(writes[0].body.location_ids).toEqual([locationA, locationB, null]); expect(writes[0].body).not.toHaveProperty('equipment_ids'); expect(catalogPages).toContain(2)
  await expect(page.getByText('0 von 6 Positionen gezählt', { exact: false })).toBeVisible()
})
test('explicit zeros and excess quantities persist, complete, and survive reload with honest report', async ({ page }) => {
  const { writes } = await fixture(page)
  await expect(page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true })).toHaveValue('')
  await countRows(page)
  await page.setViewportSize({ width: 1440, height: 1050 }); await page.screenshot({ path: test.info().outputPath('cratedesk-count-desktop.png'), fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 }); await page.screenshot({ path: test.info().outputPath('cratedesk-count-mobile.png'), fullPage: true })
  await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.')
  expect(writes[0].body.measured_available).toBe(0); expect(writes[1].body.measured_available).toBe(4)
  await complete(page); await expect(page.getByRole('status')).toHaveText('Inventurabschluss bestätigt.')
  await page.reload(); await expect(page.getByRole('heading', { name: 'Gespeicherter Abschlussbeleg' })).toBeVisible()
  await expect(page.getByRole('cell', { name: '5 → 1', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Bericht drucken / als PDF speichern' })).toBeVisible()
})
for (const mode of ['lost', 'lost-second']) test(`${mode} batch survives reload and resends only unsettled immutable command`, async ({ page }) => {
  const { writes } = await fixture(page, mode); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click()
  await expect(page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' })).toBeEnabled(); await page.reload(); await page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' }).click()
  await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.')
  expect(writes).toHaveLength(3); expect(writes[mode === 'lost' ? 1 : 2]).toEqual(writes[mode === 'lost' ? 0 : 1])
})
test('wrong receipt remains pending and cannot claim success', async ({ page }) => { await fixture(page, 'wrong'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' })).toBeEnabled(); await expect(page.getByRole('status')).toHaveCount(0) })
test('unavailable durable storage prevents inventory booking', async ({ page }) => {
  const { writes } = await fixture(page)
  await countRows(page)
  await page.evaluate(() => {
    const original = Storage.prototype.setItem
    Storage.prototype.setItem = function (key, value) {
      if (key.startsWith('stock-count:') || key === '__cratedesk_durable_storage_probe__') throw new DOMException('Storage blocked', 'QuotaExceededError')
      return original.call(this, key, value)
    }
  })
  await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'dauerhafte Browserspeicher' })).toBeVisible()
  expect(writes).toHaveLength(0)
})
test('accepted batch with failed refresh cannot be rebooked', async ({ page }) => { const { writes } = await fixture(page, 'refresh-error'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.'); await expect(page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' })).toHaveCount(0); expect(writes).toHaveLength(2) })
test('stale saved draft remains available without silently rebasing', async ({ page }) => {
  await fixture(page, 'stale'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByText('Inventur wurde zwischenzeitlich geändert.', { exact: true })).toBeVisible(); await page.getByRole('button', { name: 'Inventurdaten neu laden' }).click(); await expect(page.getByText('Die Inventur wurde seit diesem lokalen Entwurf geändert.', { exact: false })).toBeVisible(); await expect(page.getByRole('button', { name: 'Zählwerte speichern (2)' })).toBeDisabled()
})
test('changed stock requires deliberate recount and uncounted rows block completion', async ({ page }) => {
  await fixture(page, 'changed-stock'); await expect(page.getByText('Physischer Bestand seit Sollaufnahme geändert:', { exact: false })).toBeVisible(); await page.getByText('Equipment neu zählen oder Inventur abschließen', { exact: true }).click(); await page.getByLabel('Abschlussgrund').fill('Geprüft'); await page.getByLabel('Ich habe alle Zählwerte').check(); await expect(page.getByRole('button', { name: 'Geprüfte Inventur abschließen' })).toBeDisabled()
  await page.getByLabel('Equipment für erneute Zählung').selectOption(equipment); await page.getByRole('button', { name: 'Equipment erneut zählen', exact: true }).click(); await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.')
})
for (const role of ['viewer', 'user']) test(`${role} cannot complete counts`, async ({ page }) => { await fixture(page, role); await expect(page.getByText('Neue Inventur starten', { exact: true })).toHaveCount(0); await expect(page.getByText('Equipment neu zählen oder Inventur abschließen', { exact: true })).toHaveCount(0); if (role === 'viewer') await expect(page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true })).toHaveCount(0) })
test('scan selects equipment without changing quantities and offline drafts survive reload', async ({ page }) => {
  const { writes } = await fixture(page); await page.getByLabel('Kennung scannen').fill('LED-1'); await page.getByRole('button', { name: 'Kennung prüfen' }).click(); await expect(page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true })).toHaveValue(''); expect(writes).toHaveLength(0)
  await expect(page.getByLabel('Kennung scannen')).toBeFocused()
  await page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true }).fill('3'); await page.reload(); await expect(page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true })).toHaveValue('3'); expect(writes).toHaveLength(0)
})
test('malformed reads never become empty successful counts', async ({ page }) => { await fixture(page, 'bad-read'); await expect(page.getByText('Inventurdaten sind unvollständig', { exact: false })).toBeVisible(); await expect(page.getByRole('button', { name: 'Zählwerte speichern', exact: false })).toHaveCount(0) })

test('completion receipt cannot alter issued custody even when its arithmetic balances', async ({ page }) => {
  await fixture(page, 'wrong-completion'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.'); await complete(page)
  await expect(page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' })).toBeEnabled(); await expect(page.getByRole('status')).toHaveCount(0)
})
test('accepted completion proof survives failed refresh and reload', async ({ page }) => {
  const { writes } = await fixture(page, 'refresh-completion'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.'); await complete(page)
  await expect(page.getByRole('status')).toHaveText('Inventurabschluss bestätigt.'); await page.reload()
  await expect(page.getByRole('region', { name: 'Gespeicherte Buchungsbestätigung' })).toContainText('Inventurabschluss')
  await expect(page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' })).toHaveCount(0); expect(writes).toHaveLength(3)
})
test('additional offline drafts remain editable while an earlier batch awaits confirmation', async ({ page }) => {
  const { writes } = await fixture(page, 'lost'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' })).toBeEnabled()
  await page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true }).fill('6'); await page.reload()
  await expect(page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true })).toHaveValue('6'); await page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' }).click(); await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.')
  expect(writes[2].body.measured_available).toBe(4); await expect(page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true })).toHaveValue('6')
  await expect(page.getByRole('button', { name: 'Zählwerte speichern (1)' })).toBeDisabled()
})
test('legacy history is readable and explicitly makes no quantitative claim', async ({ page }) => {
  await fixture(page); await page.getByText('Frühere Anwesenheitsprüfungen (Altprotokolle)', { exact: true }).click(); await page.getByRole('button', { name: 'Alte Anwesenheitsprüfung' }).click()
  await expect(page.getByText('Sie sind kein Nachweis gezählter Mengen', { exact: false })).toBeVisible(); await expect(page.getByRole('columnheader', { name: 'Damals erfasst' })).toBeVisible()
})

test('count completion preserves stock currently in transit', async ({ page }) => { const { writes } = await fixture(page, 'transit'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByRole('status')).toContainText('bestätigt'); await complete(page); await expect(page.getByRole('status')).toContainText('Inventurabschluss bestätigt'); expect(writes.filter(w => w.body.action === 'complete')).toHaveLength(1) })


test('cold restart with every API blocked keeps dated scope editable and queues exact offline measurements', async ({ page }) => {
  const f = await fixture(page); await countRows(page)
  await expect.poll(() => page.evaluate(() => Object.keys(localStorage).filter(k => k.includes(':working:')).length)).toBe(1)
  f.disconnect(); await page.reload()
  await expect(page.getByText('Offline-Arbeitskopie · gespeichert', { exact: false })).toBeVisible()
  await expect(page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true })).toHaveValue('0')
  await page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true }).fill('6')
  await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click()
  await expect(page.getByRole('button', { name: 'Buchungsstatus sicher klären' })).toBeEnabled()
  await page.reload(); await expect(page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true })).toHaveValue('6')
  await page.getByText('Equipment neu zählen oder Inventur abschließen', { exact: true }).click(); await expect(page.getByRole('button', { name: 'Geprüfte Inventur abschließen' })).toBeDisabled()
  await page.setViewportSize({ width: 1440, height: 1050 }); await page.screenshot({ path: test.info().outputPath('cratedesk-count-offline-desktop.png'), fullPage: true })
  await page.setViewportSize({ width: 390, height: 844 }); await page.screenshot({ path: test.info().outputPath('cratedesk-count-offline-mobile.png'), fullPage: true })
  expect(f.writes).toHaveLength(0)
})
test('accepted resolver consumes existing receipt and only sends untouched remainder', async ({ page }) => { const f = await fixture(page, 'lost'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await page.getByRole('button', { name: 'Buchungsstatus sicher klären' }).click(); await expect(page.getByRole('status')).toHaveText('Inventuränderung bestätigt.'); expect(f.writes.filter(w => w.body.operation_id === f.writes[0].body.operation_id)).toHaveLength(1); expect(f.writes.filter(w => w.body.action === 'measure')).toHaveLength(2) })
for (const mode of ['resolve-cancel', 'resolve-lost']) test(`${mode} server fence restores quantities and never sends dependent revision tail`, async ({ page }) => { const f = await fixture(page, mode); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await page.getByRole('button', { name: 'Buchungsstatus sicher klären' }).click(); if (mode === 'resolve-lost') { await expect(page.getByRole('button', { name: 'Buchungsstatus sicher klären' })).toBeEnabled(); await page.reload(); await page.getByRole('button', { name: 'Gespeicherte Inventurbuchung erneut senden' }).click() } await expect(page.getByRole('status')).toContainText('serverseitig geklärt und gesperrt'); await expect(page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true })).toHaveValue('4'); await expect(page.getByRole('button', { name: 'Buchungsstatus sicher klären' })).toHaveCount(0); expect(f.writes.filter(w => w.body.action === 'measure')).toHaveLength(1); if (mode === 'resolve-lost') expect(f.writes[1].body).toEqual(f.writes[2].body); await page.reload(); await expect(page.getByRole('region', { name: 'Gespeicherte Klärung' })).toContainText('dauerhaft gesperrt') })
test('mismatched resolution keeps immutable command pending', async ({ page }) => { await fixture(page, 'resolve-wrong'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await page.getByRole('button', { name: 'Buchungsstatus sicher klären' }).click(); await expect(page.getByText('Klärungsbeleg passt nicht', { exact: false })).toBeVisible(); await expect(page.getByRole('button', { name: 'Buchungsstatus sicher klären' })).toBeEnabled(); await expect(page.getByRole('status')).toHaveCount(0) })
test('consecutive keyboard scans clear and refocus without quantity changes even with pending command', async ({ page }) => { await fixture(page, 'lost'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); const input = page.getByLabel('Kennung scannen'); await input.fill('LED-1'); await input.press('Enter'); await expect(input).toHaveValue(''); await expect(input).toBeFocused(); await page.keyboard.type('SPK-2'); await page.keyboard.press('Enter'); await expect(input).toHaveValue(''); await expect(page.getByText('Lautsprecher – passende Zählpositionen ausgewählt.')).toBeVisible(); await expect(page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true })).toHaveValue('4') })
test('frozen RFID is identification only; unknown offline tag remains for correction', async ({ page }) => { const f = await fixture(page); await countRows(page); f.disconnect(); await page.reload(); await expect(page.getByText('Offline-Arbeitskopie · gespeichert', { exact: false })).toBeVisible(); await page.getByLabel('Kennungstyp').selectOption('rfid'); const input = page.getByLabel('Kennung scannen'); await input.fill('e200001'); await input.press('Enter'); await expect(input).toHaveValue(''); await expect(page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true })).toHaveValue('0'); await input.fill('UNKNOWN'); await input.press('Enter'); await expect(input).toHaveValue('UNKNOWN'); await expect(page.getByText('Kennung in der Arbeitskopie nicht eindeutig bekannt.', { exact: false })).toBeVisible() })

test('working scope survives failed location catalog without inventing labels', async ({ page }) => { const f = await fixture(page, 'catalog-error'); await expect(page.getByRole('heading', { name: 'Monatsinventur – Testdaten' })).toBeVisible(); await expect.poll(() => page.evaluate(() => Object.keys(localStorage).filter(k => k.includes(':working:')).length)).toBe(1); f.disconnect(); await page.reload(); await expect(page.getByText('Offline-Arbeitskopie · gespeichert', { exact: false })).toBeVisible(); await expect(page.getByLabel(`Einsatzbereit LED Scheinwerfer ${locationA}`, { exact: true })).toHaveValue('') })
test('working copy cannot cross actor or server boundary', async ({ page }) => { await fixture(page); await countRows(page); await expect.poll(() => page.evaluate(() => Object.keys(localStorage).filter(k => k.includes(':working:')).length)).toBe(1); const result = await page.evaluate(async ({ id, other }) => { const load = (p: string) => import(p), { countWorkingCopy } = await load('/src/services/countWorkingCopy.ts'), { api } = await load('/src/services/api.ts'), { useAuthStore } = await load('/src/stores/authStore.ts'); const own = !!countWorkingCopy.read(id), original = api.defaults.baseURL; api.defaults.baseURL = 'https://different.example.invalid'; const otherServer = countWorkingCopy.read(id); api.defaults.baseURL = original; useAuthStore.setState({ user: { id: other, name: 'Anderes Konto', email: 'other@example.invalid' } }); return { own, otherServer, otherActor: countWorkingCopy.read(id) } }, { id: checkId, other: second }); expect(result).toEqual({ own: true, otherServer: null, otherActor: null }) })
test('ambiguous frozen RFID does not select equipment or clear captured code', async ({ page }) => { await fixture(page, 'ambiguous-rfid'); await page.getByLabel('Kennungstyp').selectOption('rfid'); await page.getByLabel('Kennung scannen').fill('E200001'); await page.getByLabel('Kennung scannen').press('Enter'); await expect(page.getByText('Kennung ist im gespeicherten Zählumfang mehrdeutig.', { exact: false })).toBeVisible(); await expect(page.getByLabel('Kennung scannen')).toHaveValue('E200001'); await expect(page.getByLabel('Einsatzbereit LED Scheinwerfer A-01', { exact: true })).toHaveValue('') })
test('two tabs serialize resolver and retry so fenced command is never resent', async ({ page, context }) => {
  await fixture(page, 'resolve-cancel'); await countRows(page); await page.getByRole('button', { name: 'Zählwerte speichern (2)' }).click(); await expect(page.getByRole('button', { name: 'Buchungsstatus sicher klären' })).toBeEnabled()
  let entered = false, release: (() => void) | undefined; const gate = new Promise<void>(resolve => { release = resolve })
  await page.route('**/stock-counts/operations/*/resolve', async route => { entered = true; await gate; await route.fallback() })
  const other = await context.newPage(); let secondWrites = 0; await other.route('**/api/v1/**', async route => { if (route.request().method() === 'POST') secondWrites++; await route.fulfill({ json: { data: [], error: null } }) }); await other.goto('/inventory')
  const resolving = page.evaluate(async () => { const load = (p: string) => import(p); return (await load('/src/services/stockCounts.ts')).stockCounts.resolve() })
  await expect.poll(() => entered).toBe(true)
  const retrying = other.evaluate(async () => { const load = (p: string) => import(p); return (await load('/src/services/stockCounts.ts')).stockCounts.retry() })
  // Ohne HTTPS gibt es keine Auskunft über Wartende; dann muss die zweite Anfrage einen Moment lang ausbleiben.
  if (await other.evaluate(() => isSecureContext)) await expect.poll(() => other.evaluate(async () => (await navigator.locks.query()).pending?.length || 0)).toBe(1)
  else await other.waitForTimeout(1_000)
  expect(secondWrites).toBe(0); release!(); expect(await resolving).toBeNull(); expect(await retrying).toBeNull(); expect(secondWrites).toBe(0); await other.close()
})

test('offline entry without count URL discovers only scoped validated local copies', async ({ page }) => { const f = await fixture(page); await countRows(page); await expect.poll(() => page.evaluate(() => Object.keys(localStorage).filter(k => k.includes(':working:')).length)).toBe(1); f.disconnect(); await page.goto('/inventory'); const local = page.getByRole('region', { name: 'Lokale Arbeitskopien' }); await expect(local).toContainText('Unvollständige lokale Liste'); await local.getByRole('button', { name: 'Lokale Zählung fortsetzen' }).click(); await expect(page.getByText('Offline-Arbeitskopie · gespeichert', { exact: false })).toBeVisible(); await expect(page.getByLabel('Einsatzbereit Lautsprecher A-01', { exact: true })).toHaveValue('4') })
