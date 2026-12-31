import { test, expect } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { fixture, snapshot, tenant, actor, caseId, equipmentId, seal, identity } from './flightcases.fixture'
test('wire proof rejects inconsistent math, false complete from extra observation, and foreign tenant', async ({ page }) => {
  await fixture(page)
  const s = snapshot(), line = { ...identity(1), expected_quantity: 2, actual_quantity: 2, missing_quantity: 0, extra_quantity: 0 }, other = { ...identity(2), expected_quantity: 3, actual_quantity: 3, missing_quantity: 0, extra_quantity: 0 }
  const base = { id: equipmentId(999), operation_id: equipmentId(998), tenant_id: tenant, case_id: caseId, actor_id: actor, accepted_at: '2026-09-28T12:00:00Z', status: 'complete', snapshot: s, lines: [line, other], observations: [], notes: '' }
  const cases = [seal(base), seal({ ...base, lines: [{ ...line, actual_quantity: 0 }, other] }), seal({ ...base, observations: [{ kind: 'barcode', value: 'BC-3', equipment_id: equipmentId(3) }] }), seal({ ...base, tenant_id: equipmentId(995) })]
  const outcomes = await page.evaluate(async ({ cases, tenant }) => { const load = (p: string) => import(p); const types = await load('/src/types/flightcases.ts'); return Promise.all(cases.map(async raw => { try { const v = types.parseCaseReport(raw, tenant); await types.verifyCaseReport(v); return true } catch { return false } })) }, { cases, tenant })
  expect(outcomes).toEqual([true, false, false, false])
})
test('command limits prevent oversized rows, invalid quantities and oversized UTF8 notes before any transport', async ({ page }) => {
  const f = await fixture(page)
  const outcomes = await page.evaluate(async snapshot => { const load = (p: string) => import(p), { flightcaseCommands } = await load('/src/services/flightcaseCommands.ts'), { flightcaseOwner } = await load('/src/services/flightcaseStorage.ts'); const scope = flightcaseOwner(), results = []; for (const measurements of [[{ equipment_id: snapshot.items[0].equipment_id, quantity: 1000001 }, { equipment_id: snapshot.items[1].equipment_id, quantity: null }], Array.from({ length: 501 }, () => ({ equipment_id: snapshot.items[0].equipment_id, quantity: 0 }))]) { try { await flightcaseCommands.send(scope, 'check', snapshot, { snapshot_sha256: snapshot.sha256, measurements, observations: [], notes: '' }); results.push(true) } catch { results.push(false) } } try { await flightcaseCommands.send(scope, 'check', snapshot, { snapshot_sha256: snapshot.sha256, measurements: snapshot.items.map(i => ({ equipment_id: i.equipment_id, quantity: i.quantity })), observations: [], notes: 'ä'.repeat(1001) }); results.push(true) } catch { results.push(false) } return results }, snapshot())
  expect(outcomes).toEqual([false, false, false]); expect(f.writes).toHaveLength(0)
})
test('actual Go manifest and accepted resolution validate without re-encoding', async ({ page }) => {
  const path = process.env.FLIGHTCASE_WIRE_FIXTURE; test.skip(!path, 'Optional real Go fixture supplied by integration gate')
  const wire = JSON.parse(readFileSync(path!, 'utf8')); await fixture(page)
  const result = await page.evaluate(async wire => { const load = (p: string) => import(p), types = await load('/src/types/flightcases.ts'), commands = await load('/src/services/flightcaseCommands.ts'); const s = types.parseCaseSnapshot(wire.snapshot, wire.tenant_id); await types.verifyCaseSnapshot(s); const r = types.parseCaseReport(wire.report, wire.tenant_id); await types.verifyCaseReport(r); const p = { kind: 'check', caseId: s.case.id, before: s, command: wire.check_command, uncertain: true }; const resolved = await commands.parseCaseResolution({ tenantId: wire.tenant_id, userId: wire.actor_id }, p, wire.resolution); return { status: r.status, outcome: resolved.outcome } }, wire)
  expect(result).toEqual({ status: 'complete', outcome: 'accepted' })
})

test('receipt proof accepts server-added unmeasured observation row and rejects invented quantity', async ({ page }) => {
  await fixture(page); const s = snapshot(), operation_id = equipmentId(996), command = { operation_id, expected_revision: s.case.revision, snapshot_sha256: s.sha256, measurements: s.items.map(i => ({ equipment_id: i.equipment_id, quantity: i.quantity })), observations: [{ kind: 'barcode', value: 'BC-3', equipment_id: equipmentId(3) }], notes: '' }
  const base = { id: equipmentId(997), operation_id, tenant_id: tenant, case_id: caseId, actor_id: actor, accepted_at: '2026-09-28T12:00:00Z', status: 'incomplete', snapshot: s, lines: [...s.items.map(i => ({ ...identity(Number(i.equipment_id.slice(-12))), expected_quantity: i.quantity, actual_quantity: i.quantity, missing_quantity: 0, extra_quantity: 0 })), { ...identity(3), expected_quantity: 0, actual_quantity: null, missing_quantity: 0, extra_quantity: 0 }], observations: command.observations, notes: '' }
  const receipts = [seal(base), seal({ ...base, lines: base.lines.map(l => l.equipment_id === equipmentId(3) ? { ...l, actual_quantity: 1, extra_quantity: 1 } : l) })]
  const results = await page.evaluate(async ({ s, command, receipts, tenant, actor, caseId }) => { const load = (p: string) => import(p), { parseCaseResolution } = await load('/src/services/flightcaseCommands.ts'); const pending = { kind: 'check', caseId, before: s, command, uncertain: true }; return Promise.all(receipts.map(async receipt => { try { await parseCaseResolution({ tenantId: tenant, userId: actor }, pending, { operation_id: command.operation_id, case_id: caseId, tenant_id: tenant, actor_id: actor, action: 'check', outcome: 'accepted', resolved_at: receipt.accepted_at, command, receipt }); return true } catch { return false } })) }, { s, command, receipts, tenant, actor, caseId })
  expect(results).toEqual([true, false])
})
