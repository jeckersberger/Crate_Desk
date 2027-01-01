import { test, expect, type Page } from '@playwright/test'
import type { TransferDetail, TransferLine, TransferResult } from '../src/types/stockTransfers'
const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d', equipment = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const a = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', b = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', id = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc', lineId = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd', now = '2026-09-28T12:00:00Z'
async function fixture(page: Page, mode = '') {
  const writes: Record<string, unknown>[] = [], catalogPages: number[] = [], historyPages: number[] = [], receipts = new Map<string, TransferResult>()
  let exists = mode !== 'create'
  const line: TransferLine = { id: lineId, equipment_id: equipment, equipment_name: 'LED Scheinwerfer', barcode: 'LED-1', from_location_id: a, to_location_id: b, stock_class: 'available', quantity: 6, quantity_dispatched: 0, received_available: 0, received_blocked: 0, returned_available: 0, returned_blocked: 0, quantity_lost: 0, quantity_in_transit: 0 }
  const detail: TransferDetail = { transfer: { id, tenant_id: tenant, status: 'planned', revision: 1, line_count: 1, created_by: actor, created_at: now, dispatched_by: null, dispatched_at: null, completed_by: null, completed_at: null, notes: 'Außenlager Material' }, lines: [line], equipment: [{ equipment_id: equipment, stock: { equipment_id: equipment, stock_revision: 3, quantity_total: 12, quantity_available: 8, quantity_blocked: 1, quantity_outstanding: 3, quantity_in_transit: 0, prepared_remaining: 0, condition: 'good', status: 'available', is_active: true, reconciliation_required: false, conflicts: [], locations: [{ location_id: a, quantity_available: 8, quantity_blocked: 1 }], unassigned_available: 0, unassigned_blocked: 0 } }], last_receipt: null }
  await page.addInitScript(({ tenant, actor, mode }) => { localStorage.setItem('cratedesk_onboarding_done', 'true'); if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ role: mode === 'viewer' ? 'viewer' : mode === 'user' ? 'user' : 'manager', sub: actor, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, email: 'fixture@example.invalid', name: 'Lagerteam' } } })) }, { tenant, actor, mode })
  await page.route('**/api/v1/**', async route => {
    const req = route.request(), url = new URL(req.url()), path = url.pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    const paged = (data: unknown[], total: number, page = 1) => route.fulfill({ json: { data, meta: { page, per_page: 1, ...(total ? { total } : {}) }, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === '/api/v1/locations') { const page = Number(url.searchParams.get('page')); catalogPages.push(page); return paged([{ id: page === 1 ? a : b, code: page === 1 ? 'A-01' : 'B-02', tenant_id: tenant, is_active: !(mode === 'inactive' && page === 2) }], 2, page) }
    if (path === '/api/v1/equipment') return reply([{ id: equipment, name: 'LED Scheinwerfer' }])
    if (path.endsWith('/stock')) return reply(detail.equipment[0].stock)
    if (path === '/api/v1/warehouse/transfers') return reply([{ id, tenant_id: tenant, notes: 'Altpläne', status: 'completed', source_warehouse_id: a, target_warehouse_id: b }])
    if (path === '/api/v1/stock-transfers' && req.method() === 'GET') return mode === 'bad-read' ? reply({ invalid: true }) : paged(exists ? [detail.transfer] : [], exists ? 1 : 0)
    if (path.endsWith('/history')) { const p = Number(url.searchParams.get('page')); historyPages.push(p); const rows = [...receipts.values()]; return paged(rows.slice(p - 1, p), rows.length, p) }
    if (path === `/api/v1/stock-transfers/${id}` && req.method() === 'GET') return mode === 'refresh-error' && writes.length ? reply(null, 503) : reply(detail)
    if (path.startsWith('/api/v1/stock-transfers') && req.method() === 'POST') {
      const r = req.postDataJSON(); writes.push(r)
      if (mode === 'stale' && writes.length === 1) { detail.equipment[0].stock.stock_revision++; return route.fulfill({ status: 409, json: { error: { message: 'Bestandsstand geändert. Neu prüfen.' } } }) }
      let receipt = receipts.get(r.operation_id)
      if (!receipt) {
        const before = structuredClone(detail.equipment[0].stock), stock = detail.equipment[0].stock
        if (!r.action) { exists = true; detail.transfer.notes = r.notes; detail.lines = r.items.map((l: object, n: number) => ({ ...line, ...l, id: n === 0 ? lineId : 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee' })); detail.transfer.line_count = detail.lines.length }
        else { detail.transfer.revision++
          if (r.action === 'cancel') { detail.transfer.status = 'cancelled'; detail.transfer.completed_by = actor; detail.transfer.completed_at = now }
          else {
            stock.stock_revision++
            if (r.action === 'dispatch') { detail.transfer.status = 'in_transit'; detail.transfer.dispatched_by = actor; detail.transfer.dispatched_at = now; for (const l of detail.lines) { l.quantity_dispatched = l.quantity; l.quantity_in_transit = l.quantity; stock.quantity_available -= l.quantity; stock.locations[0].quantity_available -= l.quantity; stock.quantity_in_transit += l.quantity } }
            else for (const i of r.items) { const l = detail.lines.find(l => l.id === i.line_id)!; const n = r.action === 'resolve_loss' ? i.quantity : i.quantity_available + i.quantity_blocked; l.quantity_in_transit -= n; stock.quantity_in_transit -= n
              if (r.action === 'resolve_loss') { l.quantity_lost += n; stock.quantity_total -= n }
              else { const loc = r.action === 'receive' ? b : a; if (!stock.locations.some(p => p.location_id === loc)) stock.locations.push({ location_id: loc, quantity_available: 0, quantity_blocked: 0 }); const p = stock.locations.find(p => p.location_id === loc)!; p.quantity_available += i.quantity_available; p.quantity_blocked += i.quantity_blocked; stock.quantity_available += i.quantity_available; stock.quantity_blocked += i.quantity_blocked; if (r.action === 'receive') { l.received_available += i.quantity_available; l.received_blocked += i.quantity_blocked } else { l.returned_available += i.quantity_available; l.returned_blocked += i.quantity_blocked } }
            }
            if (detail.lines.every(l => l.quantity_in_transit === 0)) { detail.transfer.status = 'completed'; detail.transfer.completed_by = actor; detail.transfer.completed_at = now }
          }
        }
        receipt = structuredClone({ operation_id: r.operation_id, action: r.action || 'create', transfer_id: id, actor_id: actor, accepted_at: now, reason: r.reason || '', transfer: detail.transfer, lines: detail.lines, changes: r.action && r.action !== 'cancel' ? [{ equipment_id: equipment, before, after: stock }] : [] }) as TransferResult
        receipts.set(r.operation_id, receipt); detail.last_receipt = receipt
      }
      if (mode === 'lost' && writes.length === 1) return route.abort('failed')
      if (mode === 'wrong-status') { const bad = structuredClone(receipt); bad.changes[0].after.status = 'retired'; return reply(bad) }
      if (mode === 'wrong-header') return reply({ ...receipt, transfer: { ...receipt.transfer, dispatched_by: b } })
      if (mode === 'wrong') { const bad = structuredClone(receipt); bad.changes[0].after.quantity_outstanding++; bad.changes[0].after.quantity_total++; return reply(bad) }
      return reply(receipt)
    }
    return reply([])
  })
  await page.goto('/warehouse/transfers' + (exists ? `?transfer=${id}` : ''))
  return { writes, detail, catalogPages, historyPages }
}
async function confirm(page: Page, button: string) { await page.getByLabel('Grund / Übergabevermerk').fill('Übergabe gezählt und geprüft'); await page.getByLabel('Ich habe Mengen, Lagerorte').check(); await page.getByRole('button', { name: button, exact: true }).click() }
async function dispatch(page: Page) { await confirm(page, 'Versand bestätigen'); await expect(page.getByLabel('Transferaktion')).toHaveValue('receive') }
async function receive(page: Page, available: string, blocked: string) { await page.getByLabel('Einsatzbereit LED Scheinwerfer', { exact: true }).fill(available); await page.getByLabel('Gesperrt LED Scheinwerfer', { exact: true }).fill(blocked); await confirm(page, 'Wareneingang bestätigen') }
test('plan uses catalog pages and exact physical locations without changing stock', async ({ page }) => { const { writes, catalogPages } = await fixture(page, 'create'); await page.getByText('Neuen Lagertransfer planen', { exact: true }).click(); await page.getByLabel('Transferbezeichnung').fill('Tour Material'); await page.getByLabel('Equipment auswählen', { exact: true }).selectOption(equipment); await page.getByLabel('Quelllagerort').selectOption(a); await page.getByLabel('Ziellagerort').selectOption(b); await page.getByLabel('Transfermenge').fill('6'); await page.getByRole('button', { name: 'Position hinzufügen' }).click(); await page.getByRole('button', { name: 'Transferplan speichern' }).click(); await expect(page.getByRole('status')).toContainText('Transfer geplant'); expect(writes[0]).toMatchObject({ items: [{ equipment_id: equipment, from_location_id: a, to_location_id: b, quantity: 6, stock_class: 'available' }] }); expect(catalogPages).toContain(2) })
test('dispatch partial damaged receipt then return completes with custody conserved and paginated audit', async ({ page }) => { const { detail, historyPages } = await fixture(page); await dispatch(page); expect(detail.equipment[0].stock.quantity_in_transit).toBe(6); await receive(page, '2', '1'); await expect.poll(() => detail.lines[0].quantity_in_transit).toBe(3); await expect(page.getByLabel('Transferaktion')).toBeVisible(); await page.setViewportSize({ width: 1440, height: 1050 }); await page.screenshot({ path: test.info().outputPath('cratedesk-transfers-desktop.png'), fullPage: true }); await page.setViewportSize({ width: 390, height: 844 }); await page.screenshot({ path: test.info().outputPath('cratedesk-transfers-mobile.png'), fullPage: true }); await page.getByLabel('Transferaktion').selectOption('return_to_source'); await page.getByLabel('Einsatzbereit LED Scheinwerfer', { exact: true }).fill('3'); await page.getByLabel('Gesperrt LED Scheinwerfer', { exact: true }).fill('0'); await confirm(page, 'Rücknahme bestätigen'); await expect(page.getByLabel('Transferaktion')).toHaveCount(0); expect(detail.transfer.status).toBe('completed'); expect(detail.equipment[0].stock).toMatchObject({ quantity_total: 12, quantity_available: 7, quantity_blocked: 2, quantity_outstanding: 3, quantity_in_transit: 0 }); await expect.poll(() => historyPages).toContain(3) })
test('manager resolves remaining loss explicitly and total decreases only by loss', async ({ page }) => { const { detail } = await fixture(page); await dispatch(page); await receive(page, '4', '0'); await page.getByLabel('Transferaktion').selectOption('resolve_loss'); await page.getByLabel('Verloren LED Scheinwerfer').fill('2'); await confirm(page, 'Verlust bestätigen'); await expect(page.getByLabel('Transferaktion')).toHaveCount(0); expect(detail.equipment[0].stock).toMatchObject({ quantity_total: 10, quantity_outstanding: 3, quantity_in_transit: 0 }); expect(detail.lines[0].quantity_lost).toBe(2) })
test('lost response reload retries same operation and stock revisions', async ({ page }) => { const { writes } = await fixture(page, 'lost'); await confirm(page, 'Versand bestätigen'); await expect(page.getByRole('button', { name: 'Gespeicherte Transferbuchung erneut senden' })).toBeEnabled(); await page.reload(); await page.getByRole('button', { name: 'Gespeicherte Transferbuchung erneut senden' }).click(); await expect(page.getByRole('status')).toContainText('Versendet bestätigt'); expect(writes).toHaveLength(2); expect(writes[1]).toEqual(writes[0]) })
test('unavailable durable storage prevents transfer booking', async ({ page }) => {
  await page.addInitScript(() => {
    const original = Storage.prototype.setItem
    Storage.prototype.setItem = function (key, value) {
      if (key.startsWith('stock-transfer:') || key === '__cratedesk_durable_storage_probe__') throw new DOMException('Storage blocked', 'QuotaExceededError')
      return original.call(this, key, value)
    }
  })
  const { writes } = await fixture(page)
  await expect(page.getByRole('alert').filter({ hasText: 'dauerhafte Browserspeicher' })).toBeVisible()
  await expect(page.getByLabel('Grund / Übergabevermerk')).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Versand bestätigen', exact: true })).toBeDisabled()
  expect(writes).toHaveLength(0)
})
test('wrong custody receipt never confirms or removes pending command', async ({ page }) => { await fixture(page, 'wrong'); await confirm(page, 'Versand bestätigen'); await expect(page.getByRole('button', { name: 'Gespeicherte Transferbuchung erneut senden' })).toBeEnabled(); await expect(page.getByRole('status')).toHaveCount(0) })
test('accepted command survives failed refresh and reload without another mutation', async ({ page }) => { const { writes } = await fixture(page, 'refresh-error'); await confirm(page, 'Versand bestätigen'); await expect(page.getByLabel('Gespeicherte Transferbestätigung')).toContainText('Versendet'); await page.reload(); await expect(page.getByLabel('Gespeicherte Transferbestätigung')).toContainText('Versendet'); await expect(page.getByRole('button', { name: 'Gespeicherte Transferbuchung erneut senden' })).toHaveCount(0); expect(writes).toHaveLength(1) })
test('stale stock rejection requires deliberate refresh and a new checked command', async ({ page }) => { const { writes } = await fixture(page, 'stale'); await confirm(page, 'Versand bestätigen'); await expect(page.getByRole('alert').filter({ hasText: 'Bestandsstand geändert' })).toBeVisible(); await page.getByRole('button', { name: 'Transferdaten neu laden' }).click(); await dispatch(page); expect(writes).toHaveLength(2); expect(writes[1].operation_id).not.toEqual(writes[0].operation_id); expect(writes[1].expected_stock_revisions).toEqual([{ equipment_id: equipment, expected_revision: 4 }]) })
test('blank damaged quantity and excessive receipt cannot be submitted', async ({ page }) => { await fixture(page); await dispatch(page); await page.getByLabel('Einsatzbereit LED Scheinwerfer', { exact: true }).fill('2'); await page.getByLabel('Grund / Übergabevermerk').fill('Gezählt'); await page.getByLabel('Ich habe Mengen, Lagerorte').check(); await expect(page.getByRole('button', { name: 'Wareneingang bestätigen' })).toBeDisabled(); await page.getByLabel('Gesperrt LED Scheinwerfer', { exact: true }).fill('5'); await page.getByLabel('Ich habe Mengen, Lagerorte').check(); await expect(page.getByRole('button', { name: 'Wareneingang bestätigen' })).toBeDisabled() })
test('inactive destination cannot receive stock', async ({ page }) => { await fixture(page, 'inactive'); await dispatch(page); await page.getByLabel('Einsatzbereit LED Scheinwerfer', { exact: true }).fill('6'); await page.getByLabel('Gesperrt LED Scheinwerfer', { exact: true }).fill('0'); await page.getByLabel('Grund / Übergabevermerk').fill('Gezählt'); await page.getByLabel('Ich habe Mengen, Lagerorte').check(); await expect(page.getByRole('button', { name: 'Wareneingang bestätigen' })).toBeDisabled() })
test('viewer reads without writes and user cannot plan cancel or resolve loss', async ({ page }) => { await fixture(page, 'viewer'); await expect(page.getByRole('heading', { name: 'Außenlager Material' })).toBeVisible(); await expect(page.getByLabel('Transferaktion')).toHaveCount(0); await expect(page.getByText('Neuen Lagertransfer planen', { exact: true })).toHaveCount(0) })
test('warehouse user can dispatch and receive but cannot cancel or resolve loss', async ({ page }) => { await fixture(page, 'user'); await expect(page.getByLabel('Transferaktion').locator('option[value=cancel]')).toHaveCount(0); await dispatch(page); await expect(page.getByLabel('Transferaktion').locator('option[value=resolve_loss]')).toHaveCount(0) })
test('cancel is available only before dispatch and has no stock delta', async ({ page }) => { const { detail } = await fixture(page); await page.getByLabel('Transferaktion').selectOption('cancel'); await confirm(page, 'Stornierung bestätigen'); await expect(page.getByLabel('Transferaktion')).toHaveCount(0); expect(detail.equipment[0].stock.quantity_available).toBe(8); expect(detail.transfer.status).toBe('cancelled') })
test('unknown list read is not reported as empty successful list', async ({ page }) => { await fixture(page, 'bad-read'); await expect(page.getByRole('alert').filter({ hasText: 'Transferliste' })).toBeVisible(); await expect(page.getByText('Noch keine Lagertransfers geplant.')).toHaveCount(0) })
test('legacy plans remain read-only with no physical confirmation claim', async ({ page }) => { await fixture(page); await page.getByText('Ältere Transferpläne (nur lesbar)', { exact: true }).click(); await expect(page.getByText('Altpläne', { exact: true })).toBeVisible(); await expect(page.getByText('Ihre alten Statusangaben', { exact: false })).toBeVisible() })
test('pending transfer from another tenant is not replayed', async ({ page }) => { const { writes } = await fixture(page, 'lost'); await confirm(page, 'Versand bestätigen'); await expect(page.getByRole('button', { name: 'Gespeicherte Transferbuchung erneut senden' })).toBeEnabled(); await page.evaluate(() => { const saved = JSON.parse(localStorage.getItem('auth-storage')!); saved.state.tenantId = 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee'; saved.state.token = `fixture.${btoa(JSON.stringify({ role: 'manager', sub: saved.state.user.id, tenant_id: saved.state.tenantId }))}.fixture`; localStorage.setItem('auth-storage', JSON.stringify(saved)) }); await page.reload(); await expect(page.getByRole('button', { name: 'Gespeicherte Transferbuchung erneut senden' })).toHaveCount(0); expect(writes).toHaveLength(1) })

for (const mode of ['wrong-status', 'wrong-header']) test(`malformed ${mode} receipt remains pending`, async ({ page }) => { await fixture(page, mode); await confirm(page, 'Versand bestätigen'); await expect(page.getByRole('button', { name: 'Gespeicherte Transferbuchung erneut senden' })).toBeEnabled(); await expect(page.getByRole('status')).toHaveCount(0) })

test('blocked transit cannot become available through receipt or return', async ({ page }) => {
  const { detail } = await fixture(page); await dispatch(page)
  const rejected = await page.evaluate(async ({ detail, tenant, actor }) => {
    const load = (path: string) => import(path), { validateTransferRequest } = await load('/src/services/transferProof.ts')
    detail.lines[0].stock_class = 'blocked'
    return ['receive', 'return_to_source'].every(action => {
      try { validateTransferRequest({ server: location.origin, tenant, actor, before: detail, uncertain: false, request: { operation_id: crypto.randomUUID(), action, expected_revision: detail.transfer.revision, reason: 'Prüfung', items: [{ line_id: detail.lines[0].id, quantity_available: 1, quantity_blocked: 0 }], expected_stock_revisions: [{ equipment_id: detail.equipment[0].equipment_id, expected_revision: detail.equipment[0].stock.stock_revision }] } }); return false } catch { return true }
    })
  }, { detail, tenant, actor })
  expect(rejected).toBe(true)
})

test('stock parser keeps historical missing transit at zero and rejects malformed present transit', async ({ page }) => {
  const { detail } = await fixture(page)
  const result = await page.evaluate(async stock => {
    const load = (path: string) => import(path), { parseStock } = await load('/src/types/equipmentStock.ts')
    const old = { ...stock } as Record<string, unknown>; delete old.quantity_in_transit
    let rejected = 0
    for (const quantity_in_transit of [null, -1, '0', 1.5, 2]) { try { parseStock({ ...old, quantity_in_transit }, stock.equipment_id) } catch { rejected++ } }
    return { historical: parseStock(old, stock.equipment_id).quantity_in_transit, rejected }
  }, detail.equipment[0].stock)
  expect(result).toEqual({ historical: 0, rejected: 5 })
})
