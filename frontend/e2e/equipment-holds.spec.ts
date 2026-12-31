import { test, expect, type Page } from '@playwright/test'
import { actor, equipment, equipmentRow, now, serve, tenant, type Row } from './core.fixture'

const repairRef = '11111111-1111-4111-8111-111111111111', orphanRef = '22222222-2222-4222-8222-222222222222'
const hold = (over: Row = {}): Row => ({ equipment_id: equipment, reference_id: repairRef, source: 'repair', quantity: 2, reason: 'Linse gebrochen', active: true, created_by: actor, created_at: now, ...over })
const task = { id: repairRef, equipment_id: equipment, task_type: 'repair', title: 'Linse', status: 'pending', priority: 'high', checklist: [], created_at: now, updated_at: now }

/** Hält die Sperren des Inventars und die Vorgänge der Werkstatt getrennt, wie die beiden Dienste. */
async function fixture(page: Page, { holds = [hold()], repairOpen = true, role = 'manager' }: { holds?: Row[]; repairOpen?: boolean; role?: string } = {}) {
  const state = { holds: [...holds], events: holds.map((item, index): Row => ({ id: `0000000${index}-aaaa-4aaa-8aaa-aaaaaaaaaaaa`, action: 'hold.set', actor_id: actor, created_at: now, hold: item })) }
  const release = (reference: string) => {
    const found = state.holds.find(item => item.reference_id === reference)
    if (found) state.events.unshift({ id: `9000000${state.events.length}-aaaa-4aaa-8aaa-aaaaaaaaaaaa`, action: 'hold.released', actor_id: actor, created_at: now, hold: { ...found, active: false } })
    state.holds = state.holds.filter(item => item !== found)
    return { ...hold({ reference_id: reference }), active: false }
  }
  const writes = await serve(page, ({ method, path, query }, reply) => {
    const base = `/api/v1/equipment/${equipment}`
    if (path === base) return reply.ok(equipmentRow({ holds: state.holds }))
    if (path === `${base}/stock`) return reply.ok({ equipment_id: equipment, stock_revision: 3, quantity_total: 4, quantity_available: 4, quantity_blocked: 0, quantity_outstanding: 0, quantity_in_transit: 0, prepared_remaining: 0,
      condition: 'operational', status: 'available', is_active: true, reconciliation_required: false, conflicts: [], holds: state.holds, quantity_held: state.holds.reduce((sum, item) => sum + Number(item.quantity), 0) })
    if (path === `${base}/holds`) return reply.ok(state.holds)
    if (path === `${base}/holds/history`) return reply.page(state.events)
    if (path.startsWith(`${base}/holds/`) && method === 'DELETE') return reply.ok(release(path.split('/').at(-1)!))
    if (path === '/api/v1/maintenance/holds') return reply.ok(query.get('equipment_id') === equipment && state.holds.some(item => item.reference_id === repairRef)
      ? [{ equipment_id: equipment, reference_id: repairRef, reason: 'open_repair', detail: 'Linse', needed: repairOpen, active: true, quantity: 2, saved: true }] : [])
    if (path.startsWith('/api/v1/maintenance/holds/') && method === 'DELETE') return repairOpen ? reply.fail(409, 'Die Sperre wird noch gebraucht.') : reply.ok(release(path.split('/').at(-1)!))
    if (path === `/api/v1/maintenance-tasks/${repairRef}`) return reply.ok({ ...task, status: repairOpen ? 'pending' : 'completed' })
    if (path.startsWith('/api/v1/maintenance-tasks/')) return reply.fail(404, 'Nicht gefunden')
    if (path === '/api/v1/users/') return reply.ok([{ id: actor, tenant_id: tenant, email: 'fixture@example.invalid', first_name: 'Alex', last_name: 'Beispiel', role: 'manager', is_active: true, last_login: null, created_at: now, updated_at: now }])
    if (path === '/api/v1/locations') return reply.page([])
    return undefined
  }, role)
  await page.goto(`/equipment/${equipment}`)
  return { panel: page.getByRole('region', { name: 'Verleihsperren' }), writes }
}

test('Sperren zeigen Quelle, Menge, Grund, Zeitpunkt, Person und Vorgang', async ({ page }) => {
  const { panel } = await fixture(page, { holds: [hold(), hold({ reference_id: orphanRef, quantity: 1, reason: 'Speichern gescheitert' })] })
  const row = panel.getByRole('row', { name: /Linse gebrochen/ })
  await expect(row).toContainText('Reparatur offen')
  await expect(row.getByRole('cell').nth(1)).toHaveText('2')
  await expect(row).toContainText('01.12.2026')
  await expect(row).toContainText('Alex Beispiel')
  await expect(row.getByRole('link', { name: 'Reparatur offen' })).toHaveAttribute('href', `/maintenance/tasks/${repairRef}`)
  await expect(panel.getByRole('row', { name: /Speichern gescheitert/ })).toContainText('Kein Vorgang gespeichert')
})

test('eine verwaiste Sperre lässt sich nach Warnung aufheben und steht im Verlauf', async ({ page }) => {
  const { panel, writes } = await fixture(page, { holds: [hold({ reference_id: orphanRef, reason: 'Speichern gescheitert' })] })
  await panel.getByRole('button', { name: 'Sperre aufheben' }).click()
  const dialog = page.getByRole('dialog', { name: 'Verleihsperre aufheben?' })
  await expect(dialog.getByRole('alert')).toContainText('kein Vorgang gespeichert')
  expect(writes).toHaveLength(0)
  await dialog.getByRole('button', { name: 'Trotzdem aufheben' }).click()
  await expect(panel.getByText('Keine aktive Verleihsperre.')).toBeVisible()
  expect(writes.map(write => `${write.method} ${write.path}`)).toEqual([`DELETE /api/v1/equipment/${equipment}/holds/${orphanRef}`])
  await panel.getByText('Verlauf der Verleihsperren').click()
  await expect(panel.getByRole('row', { name: /Sperre aufgehoben/ })).toContainText('Alex Beispiel')
  await expect(panel.getByRole('row', { name: /Sperre gesetzt/ })).toBeVisible()
  await page.reload()
  await expect(panel.getByText('Keine aktive Verleihsperre.')).toBeVisible()
})

test('offene Reparatur warnt deutlich und Abbrechen ändert nichts', async ({ page }) => {
  const { panel, writes } = await fixture(page)
  await panel.getByRole('button', { name: 'Sperre aufheben' }).click()
  const dialog = page.getByRole('dialog', { name: 'Verleihsperre aufheben?' })
  await expect(dialog.getByRole('alert')).toContainText('Die Reparatur ist noch nicht abgeschlossen.')
  await dialog.getByRole('button', { name: 'Abbrechen' }).click()
  await expect(panel.getByRole('row', { name: /Linse gebrochen/ })).toBeVisible()
  expect(writes).toHaveLength(0)
})

test('eine erledigte Reparatur wird über die Werkstatt freigegeben', async ({ page }) => {
  const { panel, writes } = await fixture(page, { repairOpen: false })
  await expect(panel.getByRole('link', { name: 'Erledigt' })).toBeVisible()
  await panel.getByRole('button', { name: 'Sperre aufheben' }).click()
  const dialog = page.getByRole('dialog', { name: 'Verleihsperre aufheben?' })
  await expect(dialog.getByRole('alert')).toHaveCount(0)
  await dialog.getByRole('button', { name: 'Sperre aufheben' }).click()
  await expect(panel.getByText('Keine aktive Verleihsperre.')).toBeVisible()
  expect(writes.map(write => `${write.method} ${write.path}${write.query}`)).toEqual([`DELETE /api/v1/maintenance/holds/${repairRef}?equipment_id=${equipment}`])
})

test('ohne Verwaltungsrolle bleiben Sperren sichtbar, aber nicht aufhebbar', async ({ page }) => {
  const { panel } = await fixture(page, { role: 'user' })
  await expect(panel.getByRole('row', { name: /Linse gebrochen/ })).toBeVisible()
  await expect(panel.getByRole('button', { name: 'Sperre aufheben' })).toHaveCount(0)
})

test('Geräteliste kennzeichnet gesperrte Geräte und filtert auf dem Server', async ({ page }) => {
  const queries: URLSearchParams[] = [], free = '99999999-9999-4999-8999-999999999999'
  await serve(page, ({ path, query }, reply) => {
    if (path !== '/api/v1/equipment') return undefined
    queries.push(query)
    const rows = [equipmentRow({ holds: [hold()], quantity_held: 2 }), equipmentRow({ id: free, name: 'Freies Gerät', sku: 'FREI' })]
    return reply.page(query.get('held') === 'true' ? rows.slice(0, 1) : rows)
  })
  await page.goto('/equipment/items')
  await expect(page.getByRole('row', { name: /LED Scheinwerfer/ })).toContainText('Verleihsperre: 2 Stück')
  await expect(page.getByRole('row', { name: /Freies Gerät/ })).not.toContainText('Verleihsperre')
  await page.getByLabel('Nur mit Verleihsperre').check()
  await expect(page.getByRole('row', { name: /Freies Gerät/ })).toHaveCount(0)
  await expect(page.getByRole('row', { name: /LED Scheinwerfer/ })).toBeVisible()
  expect(queries.at(-1)?.get('held')).toBe('true')
  expect(queries.at(-1)?.get('page')).toBe('1')
})
