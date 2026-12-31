import { createHash } from 'node:crypto'
import type { Page, Route } from '@playwright/test'
import wire from './case-dispatch-wire.fixture.json' with { type: 'json' }
export const checked = wire.inventory.checked.dispatch, caseId = checked.case_id, dispatchId = checked.id, projectId = checked.project_id, tenant = checked.tenant_id, actor = checked.actor_id
export const articleName = checked.snapshot.items[0].name
export function seal<T extends { sha256: string; manifest_json: string }>(value: T): T { const data = Object.fromEntries(Object.entries(value).filter(([key]) => !['sha256', 'manifest_json'].includes(key))); const manifest_json = JSON.stringify(data); return { ...value, manifest_json, sha256: createHash('sha256').update(manifest_json).digest('hex') } }
function child(parent: string, equipment: string) { const bytes = createHash('sha1').update(Buffer.from(parent.replaceAll('-', ''), 'hex')).update(`case-movement:${equipment}`).digest().subarray(0, 16); bytes[6] = bytes[6] & 15 | 80; bytes[8] = bytes[8] & 63 | 128; const h = bytes.toString('hex'); return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}` }
export async function dispatchFixture(page: Page, mode = '') {
  let current = structuredClone(checked), failed = false, lost = false
  if (mode === 'return') current = structuredClone(wire.inventory.checkout.dispatch) as typeof current
  if (mode === 'stale') current.revision++
  if (mode === 'counting') current = structuredClone(wire.inventory.prepared.dispatch) as typeof current
  if (mode === 'blocked' || mode === 'warning') {
    const item = current.snapshot.items[0], report = current.check!, decision = report.decisions[0]
    if (mode === 'blocked') { report.measurements[0].quantity = null as unknown as number; decision.actual_quantity = null as unknown as number; decision.severity = 'blocker'; decision.code = `uncounted:${item.equipment_id}`; report.eligible = false }
    else { current.lines[0].quantity = 2; current.policy.items[0].requirement_level = 'recommended'; report.measurements[0].quantity = 2; Object.assign(decision, { requirement_level: 'recommended', actual_quantity: 2, bound_quantity: 2, missing_quantity: 1, severity: 'warning', code: `missing:${item.equipment_id}` }); report.warning_ids = [decision.code] }
    current.check = seal(report)
  }
  const writes: Record<string, unknown>[] = [], resolves: unknown[] = [], finalizations: unknown[] = [], receipts = new Map<string, ReturnType<typeof wrapper>>(), history: unknown[] = []
  function wrapper(command: Record<string, unknown>) {
    const base = structuredClone(command.action === 'checkout' ? wire.scanner.checkout : current.revision === 5 ? wire.scanner.items_returned : current.revision === 6 ? wire.scanner.returned : wire.scanner.partial_return)
    const operation = String(command.operation_id); base.receipt.operation_id = operation
    base.receipt.movements.forEach(m => { m.result.operation_id = child(operation, m.equipment_id) })
    base.receipt = seal(base.receipt)
    base.events.forEach((e, i) => { e.id = base.receipt.movements[i].result.operation_id; e.case_reference.operation_id = operation; e.case_reference.receipt_sha256 = base.receipt.sha256 })
    return base
  }
  await page.addInitScript(({ tenant, actor }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ tenant_id: tenant, sub: actor, role: 'manager' }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: actor, name: 'Testdaten Lagerteam', email: 'fixture@example.invalid' } } }))
  }, { tenant, actor })
  const handler = async (route: Route) => {
    const req = route.request(), url = new URL(req.url()), path = url.pathname
    const reply = (data: unknown) => route.fulfill({ json: { data, error: null } }), paged = (items: unknown[]) => route.fulfill({ json: { data: items, error: null, meta: { page: Number(url.searchParams.get('page') || 1), per_page: Number(url.searchParams.get('per_page') || 20), total: items.length } } })
    if (req.method() === 'GET' && failed) return route.abort('failed')
    if (path.endsWith('/setup/status')) return reply({ is_completed: true })
    if (path.endsWith('/config/modules.enabled')) return reply(['warehouse', 'projects'])
    if (path.endsWith('/flightcases/catalog')) return paged([current.snapshot.case])
    if (path === '/api/v1/projects') return paged([{ id: projectId, tenant_id: tenant, name: 'Testdaten Projekt', status: 'planning', start_date: '2026-09-28', end_date: '2026-09-29' }])
    if (path.endsWith(`/projects/${projectId}/equipment`)) return reply([wire.scanner.checkout.receipt.movements[0].result.allocation])
    if (path === '/api/v1/flightcase-dispatches') return paged([current])
    if (path.endsWith(`/flightcase-dispatches/${dispatchId}`)) return reply(current)
    if (path.endsWith('/history')) return paged(history)
    if (path.endsWith('/snapshot')) return reply(current.snapshot)
    if (path.endsWith('/policy') && req.method() === 'GET') return reply(current.policy)
    if (path.endsWith('/policy') && req.method() === 'POST') { const c = req.postDataJSON(); writes.push(c); current.policy = { ...current.policy, revision: current.policy.revision + 1, case_type: c.case_type, items: c.items }; return reply(seal({ ...wire.inventory.prepared, operation_id: c.operation_id, action: 'policy', dispatch: null, policy: current.policy, movements: [] })) }
    if (path.endsWith('/locations')) return paged([])
    if (path.endsWith('/stock')) return reply(current.status === 'checked_out' ? current.revision >= 6 ? wire.scanner.items_returned.receipt.movements[0].after : current.revision === 5 ? wire.scanner.items_returned.receipt.movements[0].before : wire.scanner.partial_return.receipt.movements[0].before : wire.scanner.checkout.receipt.movements[0].before)
    if (path.includes('/scan/resolve/')) return reply({ id: current.snapshot.items[0].equipment_id, tenant_id: tenant, barcode: decodeURIComponent(path.split('/').at(-1)!), rfid_tag: null, rfid_revision: 0 })
    if (path.endsWith('/finalize') && req.method() === 'PUT') {
      const body = req.postDataJSON(); finalizations.push(body)
      const p = structuredClone(wire.scanner.checkout_protocol), group = [...receipts.values()].at(-1)!
      p.session.id = path.split('/').at(-2)!; p.events = group.events as typeof p.events; p.session.items_count = group.events.reduce((n, e) => n + e.quantity, 0)
      const manifest_json = JSON.stringify({ session: p.session, events: p.events, finalized_at: p.finalized_at, signature_sha256: p.signature_sha256 }); p.manifest_json = manifest_json; p.sha256 = createHash('sha256').update(manifest_json).digest('hex')
      if (mode === 'lost-finalize' && finalizations.length === 1) return route.abort('failed')
      return reply(p)
    }
    if (path.endsWith('/resolve') && req.method() === 'POST') {
      const body = req.postDataJSON(); resolves.push(body)
      const saved = receipts.get(body.command.operation_id)
      if (mode === 'resolve-lost' && resolves.length === 1) return route.abort('failed')
      return reply({ resolution: { operation_id: body.command.operation_id, tenant_id: tenant, actor_id: mode === 'wrong-resolve' ? caseId : actor, target_id: dispatchId, action: body.action, outcome: saved ? 'accepted' : 'cancelled', resolved_at: '2026-09-28T18:00:00Z', command: body.command, receipt: saved?.receipt || null }, events: saved?.events || [] })
    }
    if ((path.endsWith('/commands') || path.endsWith('/create-commands')) && req.method() === 'POST') {
      const command = req.postDataJSON(); writes.push(command)
      if (mode === 'cancel' || mode === 'wrong-resolve') return route.abort('failed')
      if (path.endsWith('/create-commands') || ['replace', 'prepare', 'cancel'].includes(command.action)) {
        const r = structuredClone(wire.inventory.prepared), create = path.endsWith('/create-commands'); r.operation_id = command.operation_id; r.action = create ? 'create' : command.action
        r.dispatch = { ...current, revision: create ? 1 : current.revision + 1, status: command.action === 'prepare' ? 'prepared' : command.action === 'cancel' ? 'cancelled' : 'draft', check: null, notes: command.notes ?? current.notes, updated_at: r.accepted_at, ...(create ? { created_at: r.accepted_at } : {}), lines: (command.lines || current.lines).map((l: object) => ({ ...l, checked_out: 0, returned: 0, returned_damaged: 0, outstanding: 0 })) } as typeof r.dispatch
        const receipt = seal(r); current = receipt.dispatch as typeof current; history.unshift(receipt); return reply(receipt)
      }
      if (command.action === 'check') { const r = structuredClone(wire.inventory.checked); r.operation_id = command.operation_id; r.dispatch = { ...current, revision: current.revision + 1, updated_at: r.accepted_at, check: r.dispatch.check }; r.dispatch.check.dispatch_revision = r.dispatch.revision; r.dispatch.check.measurements = command.measurements; r.dispatch.check.observations = command.observations; r.dispatch.check = seal(r.dispatch.check); const receipt = seal(r); current = receipt.dispatch; history.unshift(receipt); return reply(receipt) }
      if (!receipts.has(command.operation_id)) { const result = wrapper(command); receipts.set(command.operation_id, result); current = result.receipt.dispatch as typeof current; history.unshift(result.receipt) }
      const result = structuredClone(receipts.get(command.operation_id)!)
      if (['lost', 'resolve-lost'].includes(mode) && !lost) { lost = true; return route.abort('failed') }
      if (mode === 'wrong-event') result.events = []
      if (mode === 'refresh-failed') failed = true
      return reply(result)
    }
    return reply([])
  }
  await page.route('**/api/v1/**', handler)
  await page.goto(`/warehouse/flightcases/dispatches?dispatch=${dispatchId}`)
  return { writes, resolves, finalizations, handler, failReads: () => { failed = true } }
}
