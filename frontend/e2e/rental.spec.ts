import { pick } from './picker.fixture'
import { test, expect, type Page } from '@playwright/test'
import { createHash } from 'node:crypto'

const projectId = '79a11691-c9bb-412f-8b7e-ad300ce68f42'
const equipmentId = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const allocationId = '57fbf523-cd31-4468-8f22-d28ef00c9b68'
const tenantId = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const locationA = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa'
const locationB = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb'
const userId = '4e0db0a2-7fe1-4369-b216-8080161ae10d'

function eventId(operationId: string): string {
  const v5 = (namespace: string, name: string) => {
    const hash = createHash('sha1').update(Buffer.from(namespace.replace(/-/g, ''), 'hex')).update(name).digest().subarray(0, 16)
    hash[6] = (hash[6] & 15) | 80
    hash[8] = (hash[8] & 63) | 128
    const hex = hash.toString('hex')
    return hex.slice(0, 8) + '-' + hex.slice(8, 12) + '-' + hex.slice(12, 16) + '-' + hex.slice(16, 20) + '-' + hex.slice(20)
  }
  return v5('6ba7b812-9dad-11d1-80b4-00c04fd430c8', tenantId + ':' + v5(operationId, 'item:0'))
}

async function fixture(page: Page, options: { lostResponse?: boolean; rejectAllocation?: boolean; invalidAck?: boolean; rejectRetry?: boolean; checkout?: boolean; legacyAck?: boolean; wrongLocation?: boolean; consumed?: boolean; role?: string } = {}) {
  const row = { id: allocationId, project_id: projectId, equipment_id: equipmentId,
    quantity: 3, checked_out: options.checkout ? 0 : 3, returned: 0, returned_damaged: 0, outstanding: options.checkout ? 0 : 3, status: options.checkout ? 'planned' : 'checked_out',
    ...(options.consumed ? { returned: 3, consumed: 3, outstanding: 0, status: 'returned' } : {}) }
  const movements: { key: string; body: unknown }[] = []
  const allocations: { key: string; body: unknown }[] = []
  let applied = false
  await page.addInitScript(({ tenantId, userId, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: role ? `fixture.${btoa(JSON.stringify({ tenant_id: tenantId, sub: userId, role }))}.fixture` : 'fixture-token', refreshToken: '', isAuthenticated: true, tenantId,
      user: { id: userId, name: 'Test', email: 'test@example.invalid' },
    } }))
  }, { tenantId, userId, role: options.role })
  await page.route('**/api/v1/**', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse', 'projects'])
    if (path === '/api/v1/locations') return route.fulfill({ json: { data: [{ id: locationA, code: 'A-01', tenant_id: tenantId, is_active: true }, { id: locationB, code: 'B-02', tenant_id: tenantId, is_active: true }], error: null, meta: { page: 1, per_page: 100, total: 2 } } })
    if (path.endsWith('/stock')) return reply({ equipment_id: equipmentId, stock_revision: 3, quantity_total: 12, quantity_available: 7, quantity_blocked: 2, quantity_outstanding: 3, prepared_remaining: 0, condition: 'good', status: 'available', is_active: true, reconciliation_required: false, conflicts: [], locations: [{ location_id: locationA, quantity_available: 5, quantity_blocked: 2 }, { location_id: locationB, quantity_available: 1, quantity_blocked: 0 }], unassigned_available: 1, unassigned_blocked: 0 })
    if (path === '/api/v1/equipment/' + equipmentId) return reply({ id: equipmentId, tenant_id: tenantId, name: 'LED Scheinwerfer', updated_at: '2026-09-19T10:00:00Z' })
    if (path === '/api/v1/equipment') return reply([{ id: equipmentId, name: 'LED Scheinwerfer', quantity_available: 0 }])
    if (path === '/api/v1/projects/' + projectId) return reply({ id: projectId, name: 'Buchungstest', status: 'confirmed',
      start_date: '2026-10-01T08:00:00Z', end_date: '2026-10-02T20:00:00Z' })
    if (path === '/api/v1/projects/' + projectId + '/equipment') {
      if (request.method() === 'GET') return reply([row])
      allocations.push({ key: request.headers()['idempotency-key'], body: request.postDataJSON() })
      if (options.rejectAllocation) return route.fulfill({ status: 409, json: { error: { code: 'CONFLICT', message: 'Nicht genügend Bestand im Projektzeitraum.' } } })
      return reply(row, 201)
    }
    if (path === '/api/v1/scanner/checkin' || path === '/api/v1/scanner/checkout') {
      movements.push({ key: request.headers()['idempotency-key'], body: request.postDataJSON() })
      if (!applied) {
        applied = true
        if (options.consumed) Object.assign(row, { consumed: 2 })
        else {
        row.outstanding = 2
        row.returned_damaged = 1
        row.status = 'partial_return'
        }
      }
      if (options.lostResponse && movements.length === 1) return route.abort('failed')
      if (options.rejectRetry && movements.length > 1) return route.fulfill({ status: 403, json: { error: { code: 'FORBIDDEN', message: 'Berechtigung wurde entzogen.' } } })
      if (options.invalidAck) return reply([{}], 201)
      return reply([{ id: eventId(request.headers()['idempotency-key']), equipment_id: equipmentId, project_id: projectId, allocation_id: allocationId, action: options.checkout ? 'checkout' : 'checkin', quantity: 1, disposition: options.consumed ? 'serviceable' : 'damaged', ...(options.legacyAck ? {} : { from_location_id: options.checkout ? request.postDataJSON().items[0].location_id || null : null, to_location_id: options.wrongLocation ? locationA : options.checkout ? null : request.postDataJSON().items[0].location_id, stock_revision: 4 }) }], 201)
    }
    return reply([])
  })
  await page.goto('/projects/' + projectId)
  await page.locator('.tabBar button').filter({ hasText: 'Equipment' }).click()
  await expect(page.getByText('LED Scheinwerfer', { exact: true })).toBeVisible()
  return { movements, allocations }
}

test('verbrauchtes Material steht nicht aus; ein Rest wird zurückgelegt', async ({ page }) => {
  const { movements } = await fixture(page, { consumed: true })
  const row = page.locator('tr').filter({ hasText: 'LED Scheinwerfer' }).first()
  await expect(row).toContainText('Verbraucht')
  await expect(row).toContainText('3 verbraucht')
  await expect(page.getByRole('button', { name: 'Rücknahme', exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'Rest zurücklegen' }).click()
  await expect(page.getByLabel('Buchungsmenge')).toHaveValue('1')
  await page.getByLabel('Rückgabe nach Lagerort').selectOption(locationB)
  await page.getByRole('button', { name: 'Rückgabe buchen' }).click()
  await expect(page.getByRole('status')).toHaveText('Buchung bestätigt.')
  await expect(row).toContainText('2 verbraucht')
  expect(movements[0].body).toMatchObject({ items: [{ allocation_id: allocationId, quantity: 1, disposition: 'serviceable' }] })
})
test('damaged partial return is confirmed and remaining quantity stays outstanding', async ({ page }) => {
  const { movements } = await fixture(page)
  await page.getByRole('button', { name: 'Rücknahme', exact: true }).click()
  await page.getByLabel('Buchungsmenge').fill('1')
  await page.getByLabel('Rückgabezustand').selectOption('damaged')
  await page.getByLabel('Rückgabenotiz').fill('Gehäuse beschädigt')
  await page.getByLabel('Rückgabe nach Lagerort').selectOption(locationB)
  await page.getByRole('button', { name: 'Rückgabe buchen' }).click()
  await expect(page.getByRole('status')).toHaveText('Buchung bestätigt.')
  await expect(page.getByText('2 noch ausstehend · 1 beschädigt zurückgegeben')).toBeVisible()
  expect(movements).toHaveLength(1)
  expect(movements[0].key).toMatch(/^[0-9a-f-]{36}$/)
  expect(movements[0].body).toMatchObject({ project_id: projectId, items: [{ equipment_id: equipmentId, allocation_id: allocationId, quantity: 1,
    disposition: 'damaged', condition_notes: 'Gehäuse beschädigt' }] })
})

test('damaged return offers a workshop order that is filed for the damaged quantity', async ({ page }) => {
  const { movements } = await fixture(page, { role: 'manager' })
  const orders: Record<string, unknown>[] = []
  await page.route('**/api/v1/maintenance-tasks', route => {
    const body = route.request().postDataJSON() as Record<string, unknown>
    orders.push(body)
    return route.fulfill({ status: 201, json: { error: null, data: { ...body, status: 'pending', checklist: [], created_at: '2026-10-01T10:00:00Z', updated_at: '2026-10-01T10:00:00Z' } } })
  })
  await page.getByRole('button', { name: 'Rücknahme', exact: true }).click()
  await page.getByLabel('Buchungsmenge').fill('1')
  await page.getByLabel('Rückgabezustand').selectOption('damaged')
  await page.getByLabel('Rückgabenotiz').fill('Gehäuse beschädigt')
  await page.getByLabel('Rückgabe nach Lagerort').selectOption(locationB)
  await page.getByRole('button', { name: 'Rückgabe buchen' }).click()
  const offer = page.getByRole('region', { name: 'Beschädigte Rücknahmen' })
  await expect(offer).toContainText('1 Stück beschädigt zurückgenommen und gesperrt.')
  expect(orders).toHaveLength(0)
  await offer.getByRole('button', { name: 'Werkstattauftrag anlegen' }).click()
  await expect(offer.getByLabel('Schadensbeschreibung')).toHaveValue('Gehäuse beschädigt')
  await offer.getByLabel('Priorität').selectOption('high')
  await offer.getByLabel('Fällig am').fill('2026-10-05')
  await offer.getByRole('button', { name: 'Auftrag anlegen' }).click()
  await expect(offer.getByRole('link', { name: 'Werkstattauftrag öffnen' })).toHaveAttribute('href', `/maintenance/tasks/${movements[0].key}`)
  expect(orders).toHaveLength(1)
  expect(orders[0]).toMatchObject({ id: movements[0].key, equipment_id: equipmentId, task_type: 'repair', title: 'Schaden bei Rücknahme: LED Scheinwerfer',
    description: 'Gehäuse beschädigt', priority: 'high', due_date: '2026-10-05', hold_quantity: 1 })
})

test('lost response survives reload and resends identical operation before new writes', async ({ page }) => {
  const { movements } = await fixture(page, { lostResponse: true })
  await page.getByRole('button', { name: 'Rücknahme', exact: true }).click()
  await page.getByLabel('Buchungsmenge').fill('1')
  await page.getByLabel('Rückgabezustand').selectOption('damaged')
  await page.getByLabel('Rückgabe nach Lagerort').selectOption(locationB)
  await page.getByRole('button', { name: 'Rückgabe buchen' }).click()
  await expect(page.getByRole('button', { name: 'Unbestätigte Buchung erneut senden' })).toBeEnabled()
  await expect(page.getByRole('button', { name: 'Equipment zuweisen' })).toBeDisabled()
  await expect(page.getByRole('status')).toHaveCount(0)
  await page.reload()
  await page.locator('.tabBar button').filter({ hasText: 'Equipment' }).click()
  await page.getByRole('button', { name: 'Unbestätigte Buchung erneut senden' }).click()
  await expect(page.getByRole('status')).toHaveText('Buchung bestätigt.')
  expect(movements).toHaveLength(2)
  expect(movements[1]).toEqual(movements[0])
  await expect(page.getByText('2 noch ausstehend · 1 beschädigt zurückgegeben')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Equipment zuweisen' })).toBeEnabled()
})

test('allocation sends the entered quantity and shows authoritative rejection', async ({ page }) => {
  const { allocations } = await fixture(page, { rejectAllocation: true })
  await page.getByRole('button', { name: 'Equipment zuweisen' }).click()
  await pick(page, 'Gerät', 'LED Scheinwerfer')
  await page.getByLabel('Menge', { exact: true }).fill('7')
  await page.getByRole('button', { name: 'Zuweisen', exact: true }).click()
  await expect(page.getByRole('alert')).toHaveText('Nicht genügend Bestand im Projektzeitraum.')
  expect(allocations[0].body).toEqual({ equipment_id: equipmentId, quantity: 7,
    allocated_from: '2026-09-30T22:00:00Z', allocated_until: '2026-10-02T22:00:00Z' })
  expect(allocations[0].key).toMatch(/^[0-9a-f-]{36}$/)
  await expect(page.getByRole('button', { name: 'Zuweisen', exact: true })).toBeEnabled()
  await expect(page.getByRole('status')).toHaveCount(0)
})

test('malformed acknowledgement cannot clear a pending movement', async ({ page }) => {
  await fixture(page, { invalidAck: true })
  await page.getByRole('button', { name: 'Rücknahme', exact: true }).click()
  await page.getByLabel('Buchungsmenge').fill('1')
  await page.getByLabel('Rückgabezustand').selectOption('damaged')
  await page.getByLabel('Rückgabe nach Lagerort').selectOption(locationB)
  await page.getByRole('button', { name: 'Rückgabe buchen' }).click()
  await expect(page.getByRole('button', { name: 'Unbestätigte Buchung erneut senden' })).toBeEnabled()
  await expect(page.getByRole('status')).toHaveCount(0)
})

test('permission rejection after lost success retains the original uncertain key', async ({ page }) => {
  const { movements } = await fixture(page, { lostResponse: true, rejectRetry: true })
  await page.getByRole('button', { name: 'Rücknahme', exact: true }).click()
  await page.getByLabel('Buchungsmenge').fill('1')
  await page.getByLabel('Rückgabezustand').selectOption('damaged')
  await page.getByLabel('Rückgabe nach Lagerort').selectOption(locationB)
  await page.getByRole('button', { name: 'Rückgabe buchen' }).click()
  await page.getByRole('button', { name: 'Unbestätigte Buchung erneut senden' }).click()
  await expect(page.getByText('Berechtigung wurde entzogen.', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Equipment zuweisen' })).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Unbestätigte Buchung erneut senden' })).toBeEnabled()
  expect(movements[1]).toEqual(movements[0])
})

async function projectEditor(page: Page, options: { rejectClose?: boolean; refresh?: boolean } = {}) {
  const writes: { key: string; body: Record<string, unknown> }[] = []
  let project = { id: projectId, name: 'Projektabschluss', status: 'active', color: '#00d4ff',
    start_date: '2026-10-01T08:00:00Z', end_date: '2026-10-02T20:00:00Z' }
  await page.addInitScript(({ tenantId, userId }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token: 'fixture-token', refreshToken: 'fixture-refresh', isAuthenticated: true, tenantId,
      user: { id: userId, name: 'Test', email: 'test@example.invalid' },
    } }))
  }, { tenantId, userId })
  await page.route('**/api/v1/**', async route => {
    const request = route.request()
    const path = new URL(request.url()).pathname
    const reply = (data: unknown) => route.fulfill({ json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse', 'projects'])
    if (path === '/api/v1/auth/refresh') return reply({ access_token: 'refreshed-token', refresh_token: 'refreshed-refresh' })
    if (path === '/api/v1/projects/' + projectId) {
      if (request.method() === 'GET') return reply(project)
      const body = request.postDataJSON() as Record<string, unknown>
      writes.push({ key: request.headers()['idempotency-key'], body })
      if (options.refresh && writes.length === 1) return route.fulfill({ status: 401, json: { error: { code: 'TOKEN_EXPIRED' } } })
      if (options.rejectClose) return route.fulfill({ status: 409, json: { error: { code: 'RENTAL_CONFLICT', message: 'Projekt hat noch ausstehendes Material.' } } })
      project = { ...project, ...body }
      return reply(project)
    }
    return reply([])
  })
  await page.goto('/projects/' + projectId + '/edit')
  await expect(page.getByRole('heading', { name: 'Projekt bearbeiten' })).toBeVisible()
  await expect(page.getByLabel('Status', { exact: true })).toHaveValue('active')
  return writes
}

test('project editor sends canonical backend statuses and keeps one key through token refresh', async ({ page }) => {
  const writes = await projectEditor(page, { refresh: true })
  await page.getByLabel('Status', { exact: true }).selectOption('completed')
  await page.getByRole('button', { name: 'Änderungen speichern' }).click()
  await expect(page).toHaveURL(new RegExp('/projects/' + projectId + '$'))
  expect(writes).toHaveLength(2)
  expect(writes[0].key).toMatch(/^[0-9a-f-]{36}$/)
  expect(writes[1]).toEqual(writes[0])
  expect(writes[1].body.status).toBe('completed')
})

test('project closure conflict remains visible and does not navigate away', async ({ page }) => {
  const writes = await projectEditor(page, { rejectClose: true })
  await page.getByLabel('Status', { exact: true }).selectOption('completed')
  await page.getByRole('button', { name: 'Änderungen speichern' }).click()
  await expect(page.getByRole('alert')).toHaveText('Projekt hat noch ausstehendes Material.')
  await expect(page).toHaveURL(new RegExp('/projects/' + projectId + '/edit$'))
  expect(writes).toHaveLength(1)
  expect(writes[0].key).toMatch(/^[0-9a-f-]{36}$/)
})

test('checkout selects physical source and validates source receipt', async ({ page }) => {
  const { movements } = await fixture(page, { checkout: true })
  await page.getByRole('button', { name: 'Ausgeben', exact: true }).click()
  await page.getByLabel('Buchungsmenge').fill('1')
  await page.getByLabel('Ausgabe aus Lagerort').selectOption(locationA)
  await page.getByRole('button', { name: 'Ausgabe buchen' }).click()
  await expect(page.getByRole('status')).toHaveText('Buchung bestätigt.')
  expect(movements[0].body).toMatchObject({ items: [{ location_id: locationA, allocation_id: allocationId, quantity: 1 }] })
})
for (const option of ['legacyAck', 'wrongLocation'] as const) test(`explicit return rejects ${option} receipt`, async ({ page }) => {
  await fixture(page, { [option]: true })
  await page.getByRole('button', { name: 'Rücknahme', exact: true }).click()
  await page.getByLabel('Buchungsmenge').fill('1')
  await page.getByLabel('Rückgabezustand').selectOption('damaged')
  await page.getByLabel('Rückgabe nach Lagerort').selectOption(locationB)
  await page.getByRole('button', { name: 'Rückgabe buchen' }).click()
  await expect(page.getByRole('button', { name: 'Unbestätigte Buchung erneut senden' })).toBeEnabled()
  await expect(page.getByRole('status')).toHaveCount(0)
})
