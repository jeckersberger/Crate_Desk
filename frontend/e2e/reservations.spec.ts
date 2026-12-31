import { pick } from './picker.fixture'
import { test, expect, type Page } from '@playwright/test'
import { createHash } from 'node:crypto'

const projectId = '79a11691-c9bb-412f-8b7e-ad300ce68f42'
const equipmentId = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const tenantId = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const userId = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const allocationId = '57fbf523-cd31-4468-8f22-d28ef00c9b68'
const reservationId = '2a828f02-360c-48da-a99a-55cf40b6909c'
function idFor(key: string) {
  const bytes = createHash('sha1').update(Buffer.from(tenantId.replace(/-/g, ''), 'hex')).update('reservation:' + key).digest().subarray(0, 16)
  bytes[6] = (bytes[6] & 15) | 80
  bytes[8] = (bytes[8] & 63) | 128
  const hex = bytes.toString('hex')
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`
}
interface Row {
  id: string; project_id: string; equipment_id: string; quantity: number; start_date: string; end_date: string
  status: string; operation_id: string; rental_requirement_id: string; rental_revision: number
  reconciliation_required: boolean; allocation_id?: string
}

async function fixture(page: Page, options: { conflict?: boolean; lost?: boolean; malformed?: boolean; refresh?: boolean; legacy?: boolean } = {}) {
  const writes: { method: string; key: string; body: Record<string, unknown> }[] = []
  let rows: Row[] = options.legacy ? [{ id: reservationId, project_id: projectId, equipment_id: equipmentId, quantity: 2,
    start_date: '2026-10-01T00:00:00Z', end_date: '2026-10-02T00:00:00Z', status: 'confirmed', operation_id: '',
    rental_requirement_id: '', rental_revision: 0, reconciliation_required: true }] : []
  let conflict = options.conflict
  const receipts = new Map<string, Row>()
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
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse', 'projects'])
    if (path === '/api/v1/equipment') return reply([{ id: equipmentId, name: 'LED Scheinwerfer' }])
    if (path === '/api/v1/equipment/' + equipmentId) return reply({ id: equipmentId, name: 'LED Scheinwerfer' })
    if (path === '/api/v1/auth/refresh') return reply({ access_token: 'fixture-refreshed', refresh_token: 'fixture-refresh2' })
    if (path === '/api/v1/projects/' + projectId) return reply({ id: projectId, name: 'Reservierungsplanung', status: 'confirmed',
      start_date: '2026-10-01T08:00:00Z', end_date: '2026-10-02T20:00:00Z' })
    if (path === '/api/v1/projects/' + projectId + '/equipment') return reply(rows.filter(row => row.status === 'confirmed' && !row.reconciliation_required).map(row => ({
      id: allocationId, project_id: projectId, equipment_id: equipmentId, requirement_id: row.id, source_kind: 'reservation',
      quantity: row.quantity, checked_out: 0, returned: 0, returned_damaged: 0, outstanding: 0, status: 'planned',
    })))
    if (path === '/api/v1/reservations' && request.method() === 'GET') {
      expect(new URL(request.url()).searchParams.get('project_id')).toBe(projectId)
      return reply(rows)
    }
    if (path.startsWith('/api/v1/reservations')) {
      const key = request.headers()['idempotency-key']
      const body: Record<string, unknown> = request.postDataJSON()
      writes.push({ method: request.method(), key, body })
      if (options.refresh && writes.length === 1) return route.fulfill({ status: 401, json: { error: { code: 'TOKEN_EXPIRED' } } })
      if (conflict && body.status === 'confirmed') {
        conflict = false
        return route.fulfill({ status: 409, json: { error: { message: 'Nicht genügend Bestand im Reservierungszeitraum.' } } })
      }
      let result = receipts.get(key)
      if (!result) {
        const previous = rows[0]
        result = request.method() === 'POST' ? {
          id: idFor(key), project_id: projectId, equipment_id: equipmentId, quantity: Number(body.quantity),
          start_date: String(body.start_date) + 'T00:00:00Z', end_date: String(body.end_date) + 'T00:00:00Z', status: 'pending',
          operation_id: key, rental_requirement_id: idFor(key), rental_revision: 1, reconciliation_required: false,
        } : { ...previous, status: String(body.status), operation_id: key, rental_requirement_id: previous.id,
          rental_revision: previous.rental_revision + 1, reconciliation_required: false, allocation_id: body.status === 'confirmed' ? allocationId : undefined }
        rows = [result]
        receipts.set(key, result)
      }
      if (options.lost && writes.length === 1) return route.abort('failed')
      return reply(options.malformed ? { ...result, rental_revision: 99 } : result, request.method() === 'POST' ? 201 : 200)
    }
    return reply([])
  })
  await page.goto('/projects/' + projectId)
  await page.locator('.tabBar button').filter({ hasText: 'Equipment' }).click()
  await expect(page.getByRole('heading', { name: 'Vormerkungen und Reservierungen' })).toBeVisible()
  return writes
}

async function create(page: Page) {
  await page.getByRole('button', { name: 'Reservierung vormerken', exact: true }).click()
  await pick(page, 'Reservierungs-Gerät', 'LED Scheinwerfer')
  await page.getByLabel('Reservierungsmenge').fill('2')
  await page.getByRole('button', { name: 'Vormerkung speichern' }).click()
}

test('pending demand, capacity rejection, explicit confirmation and cancellation preserve history', async ({ page }) => {
  const writes = await fixture(page, { conflict: true })
  const panel = page.getByRole('region', { name: 'Reservierungsplanung' })
  await create(page)
  await expect(panel.getByText('Vorgemerkt', { exact: true })).toBeVisible()
  await expect(page.getByText('Kein Equipment zugewiesen.', { exact: true })).toBeVisible()
  expect(writes[0].body).toEqual({ project_id: projectId, equipment_id: equipmentId, quantity: 2, start_date: '2026-10-01', end_date: '2026-10-02' })
  await panel.getByRole('button', { name: 'Reservierung bestätigen', exact: true }).click()
  await expect(panel.getByRole('alert')).toHaveText('Nicht genügend Bestand im Reservierungszeitraum.')
  await expect(panel.getByText('Vorgemerkt', { exact: true })).toBeVisible()
  await panel.getByRole('button', { name: 'Reservierung bestätigen', exact: true }).click()
  await expect(panel.getByText('Bestätigt', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Zuweisung entfernen', exact: true })).toHaveCount(0)
  await page.getByRole('button', { name: 'Ausgeben', exact: true }).click()
  await expect(page.getByLabel('Zuweisung für Buchung')).toHaveValue(allocationId)
  await expect(page.getByLabel('Zuweisung für Buchung').locator('option')).toContainText('Reservierung')
  await panel.getByRole('button', { name: 'Reservierung stornieren', exact: true }).click()
  await expect(panel.getByText('Storniert', { exact: true })).toBeVisible()
  expect(writes).toHaveLength(4)
  expect(new Set(writes.map(write => write.key)).size).toBe(4)
})

test('lost reservation response survives reload with identical immutable command and key', async ({ page }) => {
  const writes = await fixture(page, { lost: true })
  await create(page)
  await expect(page.getByRole('button', { name: 'Reservierungsänderung erneut senden' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Reservierung vormerken', exact: true })).toBeDisabled()
  await page.reload()
  await page.locator('.tabBar button').filter({ hasText: 'Equipment' }).click()
  await page.getByRole('button', { name: 'Reservierungsänderung erneut senden' }).click()
  await expect(page.getByRole('status')).toHaveText('Reservierungsänderung bestätigt.')
  expect(writes).toHaveLength(2)
  expect(writes[1]).toEqual(writes[0])
})

test('wrong revision retains pending write without success', async ({ page }) => {
  await fixture(page, { malformed: true })
  await create(page)
  await expect(page.getByRole('button', { name: 'Reservierungsänderung erneut senden' })).toBeVisible()
  await expect(page.getByRole('status')).toHaveCount(0)
})

test('token refresh resends identical reservation command', async ({ page }) => {
  const writes = await fixture(page, { refresh: true })
  await create(page)
  await expect(page.getByRole('status')).toHaveText('Reservierungsänderung bestätigt.')
  expect(writes).toHaveLength(2)
  expect(writes[1]).toEqual(writes[0])
})

test('legacy reservation requires an explicit reconciliation action', async ({ page }) => {
  const writes = await fixture(page, { legacy: true })
  await expect(page.getByText('Abgleich erforderlich – Bestand noch nicht verbindlich bestätigt.')).toBeVisible()
  expect(writes).toHaveLength(0)
  await page.getByRole('button', { name: 'Abgleichen und bestätigen' }).click()
  await expect(page.getByRole('status')).toHaveText('Reservierungsänderung bestätigt.')
  await expect(page.getByRole('button', { name: 'Abgleichen und bestätigen' })).toHaveCount(0)
  expect(writes[0].body).toEqual({ status: 'confirmed' })
})

test('another account cannot see or replay the original account pending reservation', async ({ page }) => {
  const writes = await fixture(page, { lost: true })
  await create(page)
  await expect(page.getByRole('button', { name: 'Reservierungsänderung erneut senden' })).toBeVisible()
  await page.addInitScript(() => {
    const auth = JSON.parse(localStorage.getItem('auth-storage') || '{}')
    auth.state.user.id = '9f629a50-099e-4b67-a43a-83fbb31d612b'
    localStorage.setItem('auth-storage', JSON.stringify(auth))
  })
  await page.reload()
  await page.locator('.tabBar button').filter({ hasText: 'Equipment' }).click()
  await expect(page.getByRole('button', { name: 'Reservierung vormerken', exact: true })).toBeEnabled()
  await expect(page.getByRole('button', { name: 'Reservierungsänderung erneut senden' })).toHaveCount(0)
  expect(writes).toHaveLength(1)
  const retained = await page.evaluate(key => JSON.parse(localStorage.getItem(key) || '{}'), `reservation-write:${tenantId}:${userId}:${projectId}`)
  expect(retained.operationId).toBe(writes[0].key)
})
