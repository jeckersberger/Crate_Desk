import { expect, test } from '@playwright/test'

// Ohne HTTPS gibt der Browser künstlichen Testseiten keinen Zugriff auf die Programmdateien; die App selbst prüft http-address.spec.
test.skip(!!process.env.E2E_HTTP, 'braucht eine sichere Adresse')

const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const actor = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const id = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const stamp = '2026-09-19T10:00:00.123456789Z'

test.beforeEach(async ({ page }) => {
  await page.route('**/contract-test', route => route.fulfill({ contentType: 'text/html', body: '<html></html>' }))
  await page.goto('/contract-test')
})

test('supplied operation ID replays after settlement and invalid IDs never send', async ({ page }) => {
  const writes: Record<string, unknown>[] = []
  await page.route('**/api/v1/equipment/create-commands', async route => {
    const command = route.request().postDataJSON()
    writes.push(command)
    expect(route.request().headers()['idempotency-key']).toBe(command.operation_id)
    return route.fulfill({ json: { data: { operation_id: command.operation_id, actor_id: actor, action: 'create_equipment', accepted_at: stamp,
      equipment: { ...command.equipment, id, tenant_id: tenant, barcode: 'PERSISTED', status: 'available', condition: 'operational', quantity_available: 2, quantity_blocked: 0, updated_at: stamp } } } })
  })
  const result = await page.evaluate(async ({ tenant, actor }) => {
    const { useAuthStore } = await import('/src/stores/authStore.ts')
    const { equipmentMasterdata: service } = await import('/src/services/equipmentMasterdata.ts')
    useAuthStore.getState().login(`fixture.${btoa(JSON.stringify({ tenant_id: tenant, sub: actor, role: 'manager' }))}.fixture`, 'fixture', { id: actor, email: 'fixture@example.invalid', name: 'Fixture' })
    const operationId = crypto.randomUUID(), input = { name: 'Fixture', quantity_total: 2, rental_price_day: '0.29' }
    const first = await service.createEquipment(input, operationId)
    const cleared = service.pending() === null
    const replay = await service.createEquipment(input, operationId)
    const invalid = []
    for (const key of ['', 'invalid', '00000000-0000-0000-0000-000000000000']) {
      try { await service.createEquipment(input, key); invalid.push(false) } catch { invalid.push(true) }
    }
    return { first, replay, cleared, invalid, pending: service.pending() }
  }, { tenant, actor })
  expect(result.cleared).toBe(true)
  expect(result.first).toEqual(result.replay)
  expect(result.invalid).toEqual([true, true, true])
  expect(result.pending).toBeNull()
  expect(writes).toHaveLength(2)
  expect(writes[0]).toEqual(writes[1])
})

test('exact display units, nested tags, optional omissions and CAS receipt checks', async ({ page }) => {
  const result = await page.evaluate(async ({ tenant, actor, id, stamp }) => {
    const { parseEquipment, decimalToInteger } = await import('/src/services/equipmentWire.ts')
    const { equipmentInput, typeInput } = await import('/src/services/equipmentInputs.ts')
    const { parseMasterdataReceipt } = await import('/src/services/equipmentMasterdataReceipts.ts')
    const source = { id, tenant_id: tenant, name: 'Fixture', updated_at: stamp, status: 'available', condition: 'operational', rental_price_day: 29, weight_grams: 1234, depth_mm: 345, custom_fields: { tags: ['stage'], nested: { a: 1 } } }
    const view = parseEquipment(source)
    const output = equipmentInput({ name: 'Fixture', quantity_total: 2, rental_price_day: '0.29', weight: '1.234', dimensions: { length: '34.5' } }, true)
    const invalid = ['0.001', '-1', '21474836.48', '1e2'].map(value => { try { decimalToInteger(value, 2, 'Preis'); return false } catch { return true } })
    const operationId = crypto.randomUUID(), command = { expected_updated_at: stamp, changes: { description: '', manufacturer: null } }
    const receipt = { operation_id: operationId, actor_id: actor, action: 'update_equipment_metadata', accepted_at: stamp, before: source, after: source }
    const accepted = parseMasterdataReceipt(receipt, 'equipment_update', operationId, command, tenant, actor, id)
    const rejects = [{ ...receipt, actor_id: id }, { ...receipt, after: { ...source, tenant_id: id } }, { ...receipt, before: { ...source, updated_at: '2026-09-19T10:00:00Z' } }, { ...receipt, after: { ...source, status: 'damaged' } }].map(value => { try { parseMasterdataReceipt(value, 'equipment_update', operationId, command, tenant, actor, id); return false } catch { return true } })
    return { view, output, invalid, accepted, rejects, typeChange: typeInput({ manufacturer: null, weight: '1.234' }, false) }
  }, { tenant, actor, id, stamp })
  expect(result.view).toMatchObject({ rental_price_day: 0.29, weight: 1.234, dimensions: { length: 34.5 }, updated_at: stamp, tags: ['stage'], custom_fields: { nested: { a: 1 } } })
  expect(result.output).toMatchObject({ rental_price_day: 29, weight_grams: 1234, depth_mm: 345 })
  expect(result.invalid).toEqual([true, true, true, true])
  expect(result.rejects).toEqual([true, true, true, true])
  expect(result.accepted.kind).toBe('equipment_update')
  expect(result.typeChange).toEqual({ manufacturer: null, weight_grams: 1234 })
})

test('uncertain writes survive reload and 403 and remain scoped to owner and server', async ({ page }) => {
  const writes: string[] = []
  await page.route('**/api/v1/equipment/create-commands', async route => {
    writes.push(route.request().postData() || '')
    if (writes.length === 1) return route.abort('failed')
    if (writes.length === 2) return route.fulfill({ status: 403, json: { error: 'forbidden' } })
    const command = route.request().postDataJSON()
    return route.fulfill({ json: { data: { operation_id: command.operation_id, actor_id: actor, action: 'create_equipment', accepted_at: stamp,
      equipment: { ...command.equipment, id, tenant_id: tenant, barcode: 'PERSISTED', status: 'available', condition: 'operational', quantity_available: 2, quantity_blocked: 0, updated_at: stamp } } } })
  })
  const original = await page.evaluate(async ({ tenant, actor }) => {
    const { useAuthStore } = await import('/src/stores/authStore.ts')
    const { equipmentMasterdata: service } = await import('/src/services/equipmentMasterdata.ts')
    useAuthStore.getState().login(`fixture.${btoa(JSON.stringify({ tenant_id: tenant, sub: actor, role: 'manager' }))}.fixture`, 'fixture', { id: actor, email: 'fixture@example.invalid', name: 'Fixture' })
    try { await service.createEquipment({ name: 'Durable', quantity_total: 2 }) } catch { /* Lost response. */ }
    return service.pending()
  }, { tenant, actor })
  expect(original?.uncertain).toBe(true)
  await page.reload()
  const result = await page.evaluate(async ({ tenant, actor, id }) => {
    const { useAuthStore } = await import('/src/stores/authStore.ts')
    const { api } = await import('/src/services/api.ts')
    const { equipmentMasterdata: service } = await import('/src/services/equipmentMasterdata.ts')
    const restored = service.pending()
    const baseURL = api.defaults.baseURL
    api.defaults.baseURL = 'http://different-server.invalid'
    const differentServer = service.pending()
    api.defaults.baseURL = baseURL
    useAuthStore.getState().setUser({ id, email: 'other@example.invalid', name: 'Other' })
    const differentUser = service.pending()
    useAuthStore.getState().setUser({ id: actor, email: 'fixture@example.invalid', name: 'Fixture' })
    useAuthStore.getState().setTenantId(id)
    const differentTenant = service.pending()
    useAuthStore.getState().setTenantId(tenant)
    try { await service.retry() } catch { /* Forbidden retry is still uncertain. */ }
    const after403 = service.pending()
    let dismissRejected = false
    try { service.dismissRejected() } catch { dismissRejected = true }
    const receipt = await service.retry()
    return { restored, differentServer, differentUser, differentTenant, after403, dismissRejected, receipt, pending: service.pending() }
  }, { tenant, actor, id })
  expect(result.restored).toEqual(original)
  expect(result.after403).toEqual(original)
  expect(result.differentServer).toBeNull()
  expect(result.differentUser).toBeNull()
  expect(result.differentTenant).toBeNull()
  expect(result.dismissRejected).toBe(true)
  expect(result.receipt?.operation_id).toBe(original?.operationId)
  expect(result.pending).toBeNull()
  expect(writes).toHaveLength(3)
  expect(new Set(writes).size).toBe(1)
})

test('type receipts check inherited prices, specifications and initial state', async ({ page }) => {
  const result = await page.evaluate(async ({ tenant, actor, id, stamp }) => {
    const { typeInput } = await import('/src/services/equipmentInputs.ts')
    const { parseMasterdataReceipt } = await import('/src/services/equipmentMasterdataReceipts.ts')
    const operationId = crypto.randomUUID(), itemId = crypto.randomUUID()
    const type = typeInput({ name: 'Type', rental_price_day: '0.29', weight: '1.234', manufacturer: null, tags: ['stage'], custom_fields: { nested: { a: 1 } } }, true)
    const command = { type, initial_items: { count: 1 } }
    const item = { id: itemId, tenant_id: tenant, equipment_type_id: id, name: 'Type 1', barcode: 'UNIQUE', status: 'available', condition: 'operational', quantity_total: 1, quantity_available: 1, quantity_blocked: 0,
      rental_price_day: 29, rental_price_week: 0, replacement_value: 0, purchase_price: 0, weight_grams: 1234, custom_fields: { nested: { a: 1 }, tags: ['stage'] }, updated_at: stamp }
    const receipt = { operation_id: operationId, actor_id: actor, action: 'create_type', accepted_at: stamp,
      equipment_type: { ...type, id, tenant_id: tenant, updated_at: stamp }, items: [item] }
    const accepted = parseMasterdataReceipt(receipt, 'type_create', operationId, command, tenant, actor)
    const rejects = [{ rental_price_day: 30 }, { weight_grams: 1235 }, { status: 'reserved' }, { quantity_available: 0 }, { custom_fields: {} }].map(change => {
      try { parseMasterdataReceipt({ ...receipt, items: [{ ...item, ...change }] }, 'type_create', operationId, command, tenant, actor); return false } catch { return true }
    })
    return { accepted, rejects }
  }, { tenant, actor, id, stamp })
  expect(result.accepted.kind).toBe('type_create')
  expect(result.rejects).toEqual([true, true, true, true, true])
})
