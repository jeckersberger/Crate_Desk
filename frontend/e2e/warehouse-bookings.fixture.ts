import { createHash } from 'node:crypto'
import type { Page, Route } from '@playwright/test'
export const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d', location = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
export const equipmentId = (n = 1) => `bbbbbbbb-bbbb-4bbb-8bbb-${String(n).padStart(12, '0')}`
export const article = (n = 1) => ({ id: equipmentId(n), tenant_id: tenant, name: `Testdaten Artikel ${String(n).padStart(3, '0')}`, sku: `SKU-${n}`, barcode: `BC-${n}`, serial_number: '', is_active: true })
export const initialStock = (id = equipmentId()) => ({ equipment_id: id, stock_revision: 4, quantity_total: 15, quantity_available: 9, quantity_blocked: 2, quantity_outstanding: 3, quantity_in_transit: 1, prepared_remaining: 2, condition: 'good', status: 'available', is_active: true, reconciliation_required: false, conflicts: [], locations: [{ location_id: location, quantity_available: 7, quantity_blocked: 1 }], unassigned_available: 2, unassigned_blocked: 1 })
export type Command = { operation_id: string; action: string; expected_revision: number; location_id: string | null; quantity: number; condition: string; reason: string; reference: string }
export async function fixture(page: Page, mode = '', navigate = true) {
  const writes: Command[] = [], resolves: Command[] = [], reads: URL[] = [], receipts = new Map<string, Record<string, unknown>>()
  let stock = initialStock(), failReads = false, lostResolve = false
  await page.addInitScript(({ tenant, actor }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ tenant_id: tenant, sub: actor, role: 'user' }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, name: 'Testteam', email: 'fixture@example.invalid' } } }))
  }, { tenant, actor })
  const handler = async (route: Route) => {
    const request = route.request(), url = new URL(request.url()), path = url.pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (request.method() === 'GET' && failReads) return route.abort('failed')
    if (path === '/api/v1/setup/status') return reply({ is_completed: true })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === '/api/v1/locations') return route.fulfill({ json: { data: [{ id: location, tenant_id: tenant, code: 'Regal A', is_active: true }], meta: { page: 1, per_page: 100, total: 1 }, error: null } })
    if (path === '/api/v1/equipment') {
      reads.push(url); const page = Number(url.searchParams.get('page') || 1), size = Number(url.searchParams.get('per_page') || 25), search = url.searchParams.get('search') || ''
      const all = Array.from({ length: 30 }, (_, i) => article(i + 1)).filter(r => r.name.includes(search) || r.barcode.includes(search))
      return route.fulfill({ json: { data: all.slice((page - 1) * size, page * size), meta: { page, per_page: size, total: all.length }, error: null } })
    }
    if (/\/equipment\/[a-f0-9-]+$/.test(path)) return reply(article(Number(path.slice(-12))))
    if (path.includes('/scan/resolve/')) return reply(article(Number(decodeURIComponent(path.split('/').at(-1)!).replace('BC-', ''))))
    if (path.endsWith('/stock')) return reply({ ...stock, equipment_id: path.split('/')[4] })
    if (path.endsWith('/warehouse-history')) return route.fulfill({ json: { data: [], meta: { page: Number(url.searchParams.get('page')), per_page: 20 }, error: null } })
    if (path.endsWith('/resolve')) {
      const { command } = request.postDataJSON() as { command: Command }; resolves.push(command)
      const receipt = receipts.get(command.operation_id) || null
      const result = { operation_id: command.operation_id, tenant_id: tenant, equipment_id: equipmentId(), actor_id: mode === 'resolve-wrong' ? location : actor, action: command.action, outcome: receipt ? 'accepted' : 'cancelled', resolved_at: '2026-09-28T12:05:00Z', command, receipt }
      if (mode === 'resolve-lost' && !lostResolve) { lostResolve = true; return route.abort('failed') }
      return reply(result)
    }
    if (path.endsWith('/warehouse-commands')) {
      const c = request.postDataJSON() as Command; writes.push(c)
      if (['cancel', 'resolve-wrong', 'resolve-lost'].includes(mode)) return route.abort('failed')
      if (!receipts.has(c.operation_id)) {
        if (c.expected_revision !== stock.stock_revision) return reply(null, 409)
        const before = structuredClone(stock); if (mode === 'planning') before.prepared_remaining = 3
        const after = structuredClone(before), blocked = ['damaged', 'decommissioned'].includes(c.condition)
        const da = c.action === 'block_stock' ? -c.quantity : blocked ? 0 : c.quantity, db = blocked ? c.quantity : 0
        after.stock_revision++; after.quantity_total += c.action === 'receive_stock' ? c.quantity : 0; after.quantity_available += da; after.quantity_blocked += db
        if (c.location_id) { after.locations[0].quantity_available += da; after.locations[0].quantity_blocked += db } else { after.unassigned_available += da; after.unassigned_blocked += db }
        const fields = { operation_id: c.operation_id, tenant_id: tenant, equipment_id: equipmentId(), actor_id: actor, action: c.action, accepted_at: '2026-09-28T12:00:00Z', location_id: c.location_id, quantity: c.quantity, condition: c.condition, stock_class: blocked ? 'blocked' : 'available', reason: c.reason, reference: c.reference, before, after }
        if (mode === 'wrong-delta') fields.after.quantity_total++
        const manifest_json = JSON.stringify(fields), sha256 = createHash('sha256').update(manifest_json).digest('hex')
        receipts.set(c.operation_id, { ...fields, manifest_json, sha256: mode === 'wrong-hash' ? '0'.repeat(64) : sha256 }); stock = after
        if (mode === 'refresh-failed') failReads = true
        if (mode === 'lost') return route.abort('failed')
      }
      return reply(receipts.get(c.operation_id))
    }
    return reply([])
  }
  await page.route('**/api/v1/**', handler)
  if (navigate) await page.goto(`/warehouse/bookings?equipment=${equipmentId()}`)
  return { writes, resolves, reads, handler, stock: () => stock, failReads: () => { failReads = true } }
}
