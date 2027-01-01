import { test, expect, type Page } from '@playwright/test'

const equipmentId = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const tenantId = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const actorId = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const queueKey = `equipment-rfid-write:${tenantId}:${actorId}:${equipmentId}`
const oldTag = 'E280116060000201'
const newTag = 'E280116060000202'
const laterTag = 'E280116060000203'
type Snapshot = { equipment_id: string; rfid_revision: number; rfid_tag: string | null }
type Write = { key: string; body: Record<string, unknown> }
type Receipt = { operation_id: string; action: 'bind' | 'unbind'; reason: string; actor_id: string; accepted_at: string; before: Snapshot; after: Snapshot }
type Mode = 'normal' | 'lost' | 'collision' | 'stale' | 'bad-ack' | 'old-replay' | 'race' | 'viewer' | 'bad-read' | 'reload-fails'
const token = (role = 'manager') => `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenantId, sub: actorId, role })).toString('base64')}.fixture`

async function fixture(page: Page, mode: Mode = 'normal', initialTag: string | null = null, id = equipmentId) {
  const writes: Write[] = []
  const receipts = new Map<string, Receipt>()
  let current: Snapshot = { equipment_id: id, rfid_revision: 3, rfid_tag: initialTag }
  let held: (() => void) | undefined
  let waiting = false
  await page.addInitScript(({ tenantId, actorId, token }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    if (!localStorage.getItem('auth-storage')) localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token, refreshToken: 'fixture-refresh', tenantId, isAuthenticated: true,
      user: { id: actorId, email: 'fixture@example.invalid', name: 'Testlager' },
    } }))
  }, { tenantId, actorId, token: token(mode === 'viewer' ? 'user' : 'manager') })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), path = new URL(request.url()).pathname
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    if (path === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (path === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (path === `/api/v1/equipment/${id}`) return reply({ id, tenant_id: tenantId, name: 'Testlager LED', sku: 'TEST-LED', status: 'available', condition: 'good', category_id: '', tags: [], created_at: '2026-09-01T10:00:00Z', updated_at: '2026-09-19T10:00:00Z' })
    if (path === `/api/v1/equipment/${id}/rfid`) {
      if (mode === 'reload-fails' && writes.length) return reply(null, 503)
      return reply(mode === 'bad-read' ? { ...current, rfid_revision: null } : current)
    }
    if (path === `/api/v1/equipment/${id}/rfid-commands`) {
      const body: Record<string, unknown> = request.postDataJSON()
      const key = request.headers()['idempotency-key']
      writes.push({ key, body })
      if (mode === 'collision' || mode === 'stale') return route.fulfill({ status: 409, json: { error: { message: mode === 'collision' ? 'RFID-Tag bereits einem anderen Gerät zugeordnet.' : 'Die RFID-Zuordnung wurde zwischenzeitlich geändert.' } } })
      let receipt = receipts.get(key)
      if (!receipt) {
        const before = structuredClone(current)
        current = { ...current, rfid_revision: current.rfid_revision + 1, rfid_tag: body.action === 'unbind' ? null : String(body.rfid_tag) }
        receipt = { operation_id: key, action: body.action === 'unbind' ? 'unbind' : 'bind', reason: String(body.reason), actor_id: actorId,
          accepted_at: '2026-10-01T10:00:00Z', before, after: structuredClone(current) }
        receipts.set(key, receipt)
      }
      if ((mode === 'lost' || mode === 'old-replay') && writes.length === 1) {
        if (mode === 'old-replay') current = { ...current, rfid_revision: current.rfid_revision + 1, rfid_tag: laterTag }
        return route.abort('failed')
      }
      if (mode === 'race') { waiting = true; await new Promise<void>(resolve => { held = resolve }) }
      if (mode === 'bad-ack') return reply({ ...receipt, actor_id: '831388f5-118a-4183-b915-b673c5138ac3' })
      return reply(receipt)
    }
    return reply([])
  })
  await page.goto('/equipment/' + id)
  const panel = page.getByRole('region', { name: 'RFID-Zuordnung' })
  await expect(panel).toBeVisible()
  return { panel, writes, current: () => current, changeSnapshot: (tag: string | null) => { current = { ...current, rfid_revision: current.rfid_revision + 1, rfid_tag: tag } }, waiting: () => waiting, release: () => held?.() }
}

async function bind(page: Page, tag = newTag, reason = 'Neues RFID-Etikett angebracht') {
  const panel = page.getByRole('region', { name: 'RFID-Zuordnung' })
  await panel.getByRole('button', { name: /RFID (binden|ersetzen)/ }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByLabel('Neuer EPC (Hex)').fill(tag)
  await dialog.getByLabel('Grund der RFID-Änderung').fill(reason)
  return dialog
}

test('initial bind requires exact device and EPC confirmation and reloads current mapping', async ({ page }) => {
  const { panel, writes } = await fixture(page)
  const dialog = await bind(page, ` ${newTag.toLowerCase()} `)
  await expect(dialog).toContainText(`Testlager LED (${equipmentId})`)
  await expect(dialog).toContainText(`Zu bindender EPC: ${newTag}`)
  await expect(dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' })).toBeDisabled()
  await dialog.getByRole('checkbox').check()
  if (process.env.CRATEDESK_RFID_CAPTURE === '1') {
    await dialog.screenshot({ path: test.info().outputPath('cratedesk-rfid-confirmation.png') })
  }
  await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel.getByRole('status')).toContainText('aktuelle Zuordnung wurde neu geladen')
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${newTag}`)
  if (process.env.CRATEDESK_RFID_CAPTURE === '1') {
    await page.setViewportSize({ width: 1440, height: 900 })
    await panel.screenshot({ path: test.info().outputPath('cratedesk-rfid-desktop.png') })
    await page.setViewportSize({ width: 390, height: 1200 })
    await panel.screenshot({ path: test.info().outputPath('cratedesk-rfid-mobile.png') })
  }
  expect(writes).toHaveLength(1)
  expect(writes[0].body).toEqual({ operation_id: writes[0].key, action: 'bind', expected_revision: 3, reason: 'Neues RFID-Etikett angebracht', rfid_tag: newTag })
  expect(writes[0].key).toMatch(/^[0-9a-f-]{36}$/i)
})

test('imported equipment with a version 7 UUID can load and bind an RFID tag', async ({ page }) => {
  const importedId = '87fb1cc5-22c6-7361-adde-5ed6cf8b7f75'
  const { panel, writes } = await fixture(page, 'normal', null, importedId)
  const dialog = await bind(page)
  await expect(dialog).toContainText(importedId)
  await dialog.getByRole('checkbox').check()
  await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${newTag}`)
  expect(writes).toHaveLength(1)
})

test('a refreshed binding cannot silently change an already confirmed modal operation', async ({ page }) => {
  const { panel, writes, changeSnapshot } = await fixture(page, 'normal', oldTag)
  const dialog = await bind(page)
  await dialog.getByRole('checkbox').check()
  await expect(dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' })).toBeEnabled()
  changeSnapshot(laterTag)
  await panel.getByRole('button', { name: 'RFID neu laden' }).evaluate((button: HTMLButtonElement) => button.click())
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${laterTag}`)
  await expect(dialog).toContainText(`Bisheriger RFID-Tag: ${oldTag}`)
  await expect(dialog.getByText('Die RFID-Zuordnung hat sich seit dem Öffnen geändert. Bitte den Dialog schließen und erneut öffnen.')).toBeVisible()
  await expect(dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' })).toBeDisabled()
  expect(writes).toHaveLength(0)
  await dialog.getByRole('button', { name: 'Abbrechen' }).click()
  const freshDialog = await bind(page)
  await expect(freshDialog).toContainText(`Bisheriger RFID-Tag: ${laterTag}`)
  await freshDialog.getByRole('checkbox').check()
  await freshDialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${newTag}`)
  expect(writes[0].body).toMatchObject({ expected_revision: 4, rfid_tag: newTag })
})

test('replacement and unbind each require explicit confirmation', async ({ page }) => {
  const { panel, writes } = await fixture(page, 'normal', oldTag)
  const replacement = await bind(page, newTag, 'Defektes Etikett ersetzt')
  await expect(replacement).toContainText(`Bisheriger RFID-Tag: ${oldTag}`)
  await replacement.getByRole('checkbox').check()
  await replacement.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${newTag}`)
  await panel.getByRole('button', { name: 'RFID lösen' }).click()
  const unbind = page.getByRole('dialog')
  await expect(unbind).toContainText(`Lösen von EPC ${newTag}`)
  await unbind.getByLabel('Grund der RFID-Änderung').fill('Gerät wird neu etikettiert')
  await expect(unbind.getByRole('button', { name: 'RFID-Änderung bestätigen' })).toBeDisabled()
  await unbind.getByRole('checkbox').check()
  await unbind.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel).toContainText('Aktueller RFID-Tag: Keiner')
  expect(writes[0].body).toMatchObject({ action: 'bind', expected_revision: 3, rfid_tag: newTag })
  expect(writes[1].body).toMatchObject({ action: 'unbind', expected_revision: 4 })
  expect(writes[1].body).not.toHaveProperty('rfid_tag')
})

test('invalid or unchanged EPC cannot be confirmed', async ({ page }) => {
  const { writes } = await fixture(page, 'normal', oldTag)
  const dialog = await bind(page, 'ABC')
  await dialog.getByRole('checkbox').check()
  await expect(dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' })).toBeDisabled()
  await dialog.getByLabel('Neuer EPC (Hex)').fill(oldTag)
  await dialog.getByRole('checkbox').check()
  await expect(dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' })).toBeDisabled()
  expect(writes).toHaveLength(0)
})

for (const mode of ['collision', 'stale'] as const) {
  test(`${mode} conflict shows rejection without inventing a binding`, async ({ page }) => {
    const { panel, writes } = await fixture(page, mode)
    const dialog = await bind(page)
    await dialog.getByRole('checkbox').check()
    await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
    await expect(panel.getByText(mode === 'collision' ? 'RFID-Tag bereits einem anderen Gerät zugeordnet.' : 'Die RFID-Zuordnung wurde zwischenzeitlich geändert.')).toBeVisible()
    await expect(panel).toContainText('Aktueller RFID-Tag: Keiner')
    await expect(panel.getByRole('button', { name: 'RFID-Änderung erneut senden' })).toHaveCount(0)
    expect(writes).toHaveLength(1)
    expect(await page.evaluate(key => localStorage.getItem(key), queueKey)).toBeNull()
  })
}

test('historical non-hex tag stays readable and can be explicitly replaced', async ({ page }) => {
  const historicalTag = 'legacy-rfid/001'
  const { panel, writes } = await fixture(page, 'normal', historicalTag)
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${historicalTag}`)
  const dialog = await bind(page)
  await expect(dialog).toContainText(`Bisheriger RFID-Tag: ${historicalTag}`)
  await dialog.getByRole('checkbox').check()
  await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${newTag}`)
  expect(writes).toHaveLength(1)
  expect(writes[0].body).toMatchObject({ action: 'bind', expected_revision: 3, rfid_tag: newTag })
})

test('lost response retries the exact frozen command and does not mint another operation', async ({ page }) => {
  const { panel, writes } = await fixture(page, 'lost')
  const dialog = await bind(page)
  await dialog.getByRole('checkbox').check()
  await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel.getByRole('button', { name: 'RFID-Änderung erneut senden' })).toBeVisible()
  expect(await page.evaluate(key => !!localStorage.getItem(key), queueKey)).toBe(true)
  await page.reload()
  await panel.getByRole('button', { name: 'RFID-Änderung erneut senden' }).click()
  await expect(panel.getByRole('status')).toBeVisible()
  expect(writes).toHaveLength(2)
  expect(writes[1]).toEqual(writes[0])
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${newTag}`)
})

test('old replay receipt is followed by a fresh snapshot, not displayed as current', async ({ page }) => {
  const { panel, writes } = await fixture(page, 'old-replay')
  const dialog = await bind(page)
  await dialog.getByRole('checkbox').check()
  await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel.getByRole('button', { name: 'RFID-Änderung erneut senden' })).toBeVisible()
  await panel.getByRole('button', { name: 'RFID-Änderung erneut senden' }).click()
  await expect(panel.getByRole('status')).toBeVisible()
  await expect(panel).toContainText(`Aktueller RFID-Tag: ${laterTag}`)
  expect(writes[1]).toEqual(writes[0])
})

test('malformed actor acknowledgement keeps the command frozen', async ({ page }) => {
  const { panel } = await fixture(page, 'bad-ack')
  const dialog = await bind(page)
  await dialog.getByRole('checkbox').check()
  await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel.getByRole('button', { name: 'RFID-Änderung erneut senden' })).toBeVisible()
  await expect(panel.getByRole('button', { name: 'RFID binden' })).toBeDisabled()
  expect(await page.evaluate(key => !!localStorage.getItem(key), queueKey)).toBe(true)
})

test('failed current refresh blocks another write after a valid receipt', async ({ page }) => {
  const { panel } = await fixture(page, 'reload-fails')
  const dialog = await bind(page)
  await dialog.getByRole('checkbox').check()
  await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect(panel.getByText('Die aktuelle RFID-Zuordnung muss vor weiteren Änderungen erfolgreich neu geladen werden.')).toBeVisible()
  await expect(panel.getByRole('button', { name: 'RFID binden' })).toBeDisabled()
  expect(await page.evaluate(key => localStorage.getItem(key), queueKey)).toBeNull()
})

test('account switch during acknowledgement preserves old owner operation', async ({ page }) => {
  const { writes, waiting, release } = await fixture(page, 'race')
  const dialog = await bind(page)
  await dialog.getByRole('checkbox').check()
  await dialog.getByRole('button', { name: 'RFID-Änderung bestätigen' }).click()
  await expect.poll(waiting).toBe(true)
  await page.evaluate(async ({ tenantId }) => {
    const { useAuthStore } = await import('/src/stores/authStore.ts')
    const userId = '831388f5-118a-4183-b915-b673c5138ac3'
    const otherToken = `fixture.${btoa(JSON.stringify({ tenant_id: tenantId, sub: userId, role: 'user' }))}.fixture`
    useAuthStore.getState().login(otherToken, 'other-refresh', { id: userId, email: 'other@example.invalid', name: 'Andere Person' })
  }, { tenantId })
  release()
  await expect(page.getByRole('region', { name: 'RFID-Zuordnung' })).toContainText('RFID-Änderungen können Administratoren und Manager bestätigen.')
  expect(await page.evaluate(key => !!localStorage.getItem(key), queueKey)).toBe(true)
  expect(writes).toHaveLength(1)
})

test('read role sees binding without write controls; invalid read never implies unknown tag', async ({ page }) => {
  const { panel } = await fixture(page, 'viewer', oldTag)
  await expect(panel).toContainText(oldTag)
  await expect(panel.getByRole('button', { name: 'RFID ersetzen' })).toHaveCount(0)
  await expect(panel.getByRole('button', { name: 'RFID lösen' })).toHaveCount(0)
  await page.reload()
  await expect(panel).toContainText(oldTag)
})

test('malformed read is visible and prevents write', async ({ page }) => {
  const { panel } = await fixture(page, 'bad-read')
  await expect(panel.getByText('Die aktuelle RFID-Zuordnung muss vor weiteren Änderungen erfolgreich neu geladen werden.')).toBeVisible()
  await expect(panel.getByRole('button', { name: 'RFID binden' })).toHaveCount(0)
})
