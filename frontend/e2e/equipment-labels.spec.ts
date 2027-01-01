import { expect, test, type Page } from '@playwright/test'

const tenantId = '0c6a593d-f172-4d54-88be-a2608cfdf64c'
const actorId = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const itemId = (index: number) => `87fb1cc5-22c6-4361-adde-${index.toString(16).padStart(12, '0')}`
const token = `fixture.${Buffer.from(JSON.stringify({ tenant_id: tenantId, sub: actorId, role: 'manager' })).toString('base64')}.fixture`

function equipment(index: number, barcode = `EQP-2026-${String(index).padStart(5, '0')}`) {
  return {
    id: itemId(index), tenant_id: tenantId, name: `Testgerät ${index}`, description: '', sku: `SKU-${index}`,
    barcode, serial_number: '', rfid_tag: '', status: 'available', condition: 'operational',
    quantity_total: 1, quantity_available: 1, quantity_blocked: 0,
    rental_price_day: 1000, rental_price_week: 5000, replacement_value: 10000, purchase_price: 8000,
    manufacturer: '', model: '', image_url: '', notes: '', custom_fields: {}, is_active: true,
    created_at: '2026-09-01T10:00:00Z', updated_at: '2026-09-19T10:00:00Z',
  }
}

async function fixture(page: Page, items: ReturnType<typeof equipment>[]) {
  const requestedPages: number[] = []
  await page.addInitScript(({ tenantId, actorId, token }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: {
      token, refreshToken: 'fixture-refresh', tenantId, isAuthenticated: true,
      user: { id: actorId, email: 'test@example.invalid', name: 'Testlager' },
    } }))
  }, { tenantId, actorId, token })
  await page.route('**/api/v1/**', route => {
    const url = new URL(route.request().url())
    const reply = (data: unknown, meta?: object) => route.fulfill({ status: 200, json: { data, error: null, ...(meta ? { meta } : {}) } })
    if (url.pathname === '/api/v1/setup/status') return reply({ is_completed: true, has_setup_token: false })
    if (url.pathname === '/api/v1/config/modules.enabled') return reply(['warehouse'])
    if (url.pathname === '/api/v1/categories') return reply([])
    if (url.pathname === '/api/v1/equipment') {
      const pageNumber = Number(url.searchParams.get('page'))
      const perPage = Number(url.searchParams.get('per_page')), ids = url.searchParams.get('ids')?.split(','), search = url.searchParams.get('search')
      requestedPages.push(pageNumber)
      const matches = items.filter(item => (!ids || ids.includes(item.id)) && (!search || item.name.includes(search)))
      return reply(matches.slice((pageNumber - 1) * perPage, pageNumber * perPage), { page: pageNumber, per_page: perPage, total: matches.length })
    }
    return reply([])
  })
  return requestedPages
}

test('selects a linked device beyond the first page and prints the persisted barcode as QR and real Code 128', async ({ page }) => {
  const items = Array.from({ length: 101 }, (_, index) => equipment(index + 1))
  const pages = await fixture(page, items)
  await page.goto(`/equipment/labels?ids=${itemId(101)}`)
  await expect(page.getByText('1 ausgewählt', { exact: true })).toBeVisible()
  await expect(page.getByText('100 von 101 angezeigt – weitere über die Suche')).toBeVisible()
  expect(pages).toEqual([1, 1])
  await page.locator('.formatOption').filter({ hasText: 'Groß' }).click()
  await expect(page.getByRole('img', { name: 'QR-Code EQP-2026-00101' }).first()).toBeVisible()
  await expect(page.getByRole('img', { name: 'Code 128 EQP-2026-00101' }).first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'Im Browser drucken' }).first()).toBeEnabled()
  await expect(page.getByText('SKU-101')).toHaveCount(0)
  const downloadPromise = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Als PDF herunterladen' }).first().click()
  const download = await downloadPromise
  expect(download.suggestedFilename()).toMatch(/^CrateDesk-Labels-\d{4}-\d{2}-\d{2}\.pdf$/)
})

test('selecting all reaches every match, a search narrows it and keeps the selection', async ({ page }) => {
  await fixture(page, Array.from({ length: 130 }, (_, index) => equipment(index + 1)))
  await page.goto('/equipment/labels')
  const all = page.getByRole('checkbox', { name: /^Alle auswählen/ })
  await page.getByLabel('Geräte suchen').fill('Testgerät 12')
  await expect(page.getByText('Alle auswählen (11)')).toBeVisible()
  await all.check()
  await expect(page.getByText('11 ausgewählt', { exact: true })).toBeVisible()
  await page.getByLabel('Geräte suchen').fill('')
  await expect(page.getByText('Alle auswählen (130)')).toBeVisible()
  await expect(all).not.toBeChecked()
  await all.click()
  await expect(page.getByText('130 ausgewählt', { exact: true })).toBeVisible()
  await expect(all).toBeChecked()
  await all.click()
  await expect(page.getByText(/^\d+ ausgewählt$/)).toHaveCount(0)
})

test('more matches than one print run can take ask for a narrower search', async ({ page }) => {
  const pages = await fixture(page, Array.from({ length: 1001 }, (_, index) => equipment(index + 1)))
  await page.goto('/equipment/labels')
  await expect(page.getByText('Höchstens 1000 auf einmal. Bitte die Suche eingrenzen.')).toBeVisible()
  await expect(page.getByRole('checkbox', { name: /^Alle auswählen/ })).toBeDisabled()
  expect(pages).toEqual([1])
})

test('missing persisted barcode blocks both print paths instead of using SKU or ID', async ({ page }) => {
  await fixture(page, [equipment(1, '')])
  await page.goto(`/equipment/labels?ids=${itemId(1)}`)
  await expect(page.getByRole('alert')).toContainText('noch keinen gespeicherten Barcode')
  await expect(page.getByRole('button', { name: 'Im Browser drucken' }).first()).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Als PDF herunterladen' }).first()).toBeDisabled()
})

test('Unicode stored barcode prints as QR without substituting a different Code 128 payload', async ({ page }) => {
  await fixture(page, [equipment(1, 'Gerät-東京-17')])
  await page.goto(`/equipment/labels?ids=${itemId(1)}`)
  await expect(page.getByRole('img', { name: 'QR-Code Gerät-東京-17' }).first()).toBeVisible()
  await expect(page.getByRole('button', { name: 'Im Browser drucken' }).first()).toBeEnabled()
  await page.locator('.formatOption').filter({ hasText: 'Groß' }).click()
  await expect(page.getByRole('alert')).toContainText('Code 128 nicht darstellen')
  await expect(page.getByRole('button', { name: 'Im Browser drucken' }).first()).toBeDisabled()
  await expect(page.getByRole('img', { name: /^Code 128/ })).toHaveCount(0)
  await page.locator('.formatOption').filter({ hasText: 'Mittel' }).click()
  await expect(page.getByRole('alert')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Als PDF herunterladen' }).first()).toBeEnabled()
})
