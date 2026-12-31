import { createHash } from 'node:crypto'
import type { Page } from '@playwright/test'
export const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d', caseId = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc', now = '2026-09-28T12:00:00Z'
export const equipmentId = (n: number) => `10000000-0000-4000-8000-${String(n).padStart(12, '0')}`
export const seal = <T extends object>(value: T) => { const manifest_json = JSON.stringify(value); return { ...value, manifest_json, sha256: createHash('sha256').update(manifest_json).digest('hex') } }
export const identity = (n: number) => ({ equipment_id: equipmentId(n), name: `Artikel ${String(n).padStart(3, '0')}`, barcode: `BC-${n}`, rfid: { equipment_id: equipmentId(n), rfid_tag: null, rfid_revision: 0 } })
export const snapshot = () => seal({ case: { id: caseId, tenant_id: tenant, name: 'Testdaten · Mikrofonkoffer', barcode: 'CASE-001', description: 'Funkmikrofone und Ersatzkabel', is_active: true, revision: 4, created_at: now, updated_at: now }, items: [{ ...identity(1), quantity: 2 }, { ...identity(2), quantity: 3 }] })
export async function fixture(page: Page, mode = '') {
  const writes: Record<string, unknown>[] = [], resolutions: Record<string, unknown>[] = [], searches: URL[] = []
  let current = snapshot(), last: Record<string, unknown> | null = null, blocked = false
  const makeReport = (body: Record<string, unknown>) => {
    const lines = (body.measurements as { equipment_id: string; quantity: number | null }[]).map(m => { const expected = current.items.find(i => i.equipment_id === m.equipment_id), n = Number(m.equipment_id.slice(-12)), quantity = expected?.quantity || 0; return { ...identity(n), expected_quantity: quantity, actual_quantity: m.quantity, missing_quantity: m.quantity === null ? 0 : Math.max(0, quantity - m.quantity), extra_quantity: m.quantity === null ? 0 : Math.max(0, m.quantity - quantity) } }).sort((a, b) => a.equipment_id.localeCompare(b.equipment_id))
    const observations = body.observations as { equipment_id: string | null }[]
    return seal({ id: equipmentId(999), operation_id: body.operation_id, tenant_id: tenant, case_id: caseId, actor_id: actor, accepted_at: now, status: current.items.length && lines.every(l => l.actual_quantity !== null && !l.missing_quantity && !l.extra_quantity) && observations.every(o => current.items.some(i => i.equipment_id === o.equipment_id)) ? 'complete' : 'incomplete', snapshot: current, lines, observations, notes: body.notes })
  }
  await page.addInitScript(({ tenant, actor, mode }) => { localStorage.setItem('cratedesk_onboarding_done', 'true'); if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `test.${btoa(JSON.stringify({ role: mode === 'viewer' ? 'viewer' : 'manager', tenant_id: tenant, sub: actor }))}.test`, tenantId: tenant, isAuthenticated: true, user: { id: actor, name: 'Test Lager', email: 'test@example.invalid' } } })) }, { tenant, actor, mode })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname, reply = (data: unknown) => route.fulfill({ json: { data, error: null } })
    if (blocked) return route.abort('failed')
    if (path === '/api/v1/setup/status') return reply({ is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === '/api/v1/equipment') { searches.push(url); const all = Array.from({ length: 30 }, (_, i) => ({ id: equipmentId(i + 1), tenant_id: tenant, name: identity(i + 1).name, barcode: `BC-${i + 1}`, sku: '', serial_number: '', is_active: true })), q = url.searchParams.get('search') || '', rows = all.filter(r => `${r.name} ${r.barcode}`.includes(q)), p = Number(url.searchParams.get('page')), size = Number(url.searchParams.get('per_page')); return route.fulfill({ json: { data: rows.slice((p - 1) * size, p * size), meta: { page: p, per_page: size, total: rows.length }, error: null } }) }
    if (path === '/api/v1/flightcases/catalog') { const p = Number(url.searchParams.get('page')), many = mode === 'pagination', rows = many ? Array.from({ length: 21 }, (_, i) => ({ ...current.case, id: i === 20 ? caseId : equipmentId(500 + i), name: `Testkoffer ${i + 1}` })) : [current.case]; return route.fulfill({ json: { data: rows.slice((p - 1) * 20, p * 20), meta: { page: p, per_page: 20, total: rows.length }, error: null } }) }
    if (path === '/api/v1/flightcases/resolve') return url.searchParams.get('barcode') === current.case.barcode ? reply(current) : route.fulfill({ status: 404, json: { error: 'Nicht gefunden' } })
    if (path.startsWith('/api/v1/scan/resolve/')) { const barcode = decodeURIComponent(path.split('/').pop()!); return barcode === 'BC-3' ? reply({ id: equipmentId(3), tenant_id: tenant, name: identity(3).name, barcode }) : route.fulfill({ status: 404, json: { error: 'Nicht gefunden' } }) }
    if (path.endsWith('/snapshot')) { if (mode === 'read-error') return route.fulfill({ status: 503, json: { error: 'nicht verfügbar' } }); if (mode === 'wrong-hash') return reply({ ...current, sha256: '0'.repeat(64) }); return reply(current) }
    if (path.includes('/operations/')) {
      const body = request.postDataJSON(); resolutions.push(body); if (mode === 'resolve-lost' && resolutions.length === 1) return route.abort('failed')
      const cancelled = mode.startsWith('resolve-') && mode !== 'resolve-accepted', result = { operation_id: body.command.operation_id, case_id: body.case_id, tenant_id: mode === 'resolve-wrong' ? equipmentId(900) : tenant, actor_id: actor, action: body.action, outcome: cancelled ? 'cancelled' : 'accepted', resolved_at: now, command: body.command, receipt: cancelled ? null : last }
      return reply(result)
    }
    if (request.method() === 'POST' && path.endsWith('/checks')) { const body = request.postDataJSON(); writes.push(body); if (!last) last = makeReport(body); if (mode.startsWith('resolve-') || mode === 'lost' && writes.length === 1) return route.abort('failed'); if (mode === 'wrong-receipt') return reply(makeReport({ ...body, operation_id: equipmentId(999) })); return reply(last) }
    if (request.method() === 'POST' && (path.endsWith('/commands') || path.endsWith('/create-commands'))) { const body = request.postDataJSON(); writes.push(body); const action = body.action || 'create', is_active = action !== 'archive'; if (action !== 'archive') current = seal({ case: { ...current.case, name: body.name, barcode: body.barcode, description: body.description, revision: current.case.revision + 1, is_active }, items: body.items.map((i: { equipment_id: string; quantity: number }) => ({ ...identity(Number(i.equipment_id.slice(-12))), quantity: i.quantity })) }); else current = seal({ ...{ case: { ...current.case, revision: current.case.revision + 1, is_active }, items: current.items } }); last = { operation_id: body.operation_id, actor_id: actor, action, accepted_at: now, snapshot: current }; return reply(last) }
    if (path.endsWith('/checks')) return route.fulfill({ json: { data: last && 'lines' in last ? [last] : [], meta: { page: 1, per_page: 20, ...(last && 'lines' in last ? { total: 1 } : {}) }, error: null } })
    return reply([])
  })
  await page.goto('/warehouse/flightcases')
  return { writes, resolutions, searches, block: () => { blocked = true }, change: () => { current = seal({ case: { ...current.case, revision: 5 }, items: current.items.map(i => ({ ...i, quantity: i.quantity + 2 })) }) } }
}
