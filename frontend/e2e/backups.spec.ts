import { expect, test } from '@playwright/test'
import { mockApi, signIn } from './platform.fixture'

const manual = { filename: 'cratedesk_20261220_101500.sql.gz', size: 1048576, size_human: '1.0 MB', created_at: '2026-12-20T09:15:00Z', type: 'Manuell', status: 'Erfolgreich' }
const schedule = {
  enabled: true, daily_time: '02:30', timezone: 'Europe/Berlin', running: false, next_run_at: '2026-12-22T01:30:00Z', state_error: false,
  last_success_at: '2026-12-20T01:30:00Z', last_success_file: 'cratedesk_auto_20261220_023000.sql.gz', last_failure_at: '2026-12-21T01:31:00Z',
}

test('shows schedule, last success and last failure and creates, downloads and deletes a backup', async ({ page }) => {
  await signIn(page)
  let backups: typeof manual[] = []
  await mockApi(page, async (request, url, route) => {
    if (url.pathname === '/api/v1/system/backups/schedule') return { data: schedule }
    if (url.pathname === '/api/v1/system/backups') return { data: backups }
    if (url.pathname === '/api/v1/system/backup' && request.method() === 'POST') { backups = [manual]; return { data: manual, status: 201 } }
    if (url.pathname === `/api/v1/system/backups/${manual.filename}`) {
      if (request.method() === 'DELETE') { backups = []; return { data: { status: 'deleted' } } }
      await route.fulfill({ contentType: 'application/gzip', headers: { 'Content-Disposition': `attachment; filename="${manual.filename}"` }, body: 'inhalt' })
      return 'handled'
    }
  })
  await page.goto('/settings/backups')
  const card = page.getByRole('region', { name: 'Automatische Sicherung' })
  await expect(card.getByText('täglich um 02:30 Uhr (Europe/Berlin)')).toBeVisible()
  await expect(card.getByText(schedule.last_success_file, { exact: false })).toBeVisible()
  await expect(card.getByRole('alert')).toContainText('letzte automatische Sicherung ist fehlgeschlagen')

  await page.getByRole('button', { name: 'Jetzt sichern' }).click()
  await expect(page.locator('code', { hasText: manual.filename })).toBeVisible()
  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: `${manual.filename} herunterladen` }).click()
  expect((await download).suggestedFilename()).toBe(manual.filename)
  await page.getByRole('button', { name: `${manual.filename} löschen` }).click()
  await page.getByRole('button', { name: 'Endgültig löschen' }).click()
  await expect(page.getByText('Noch keine Sicherungen vorhanden.')).toBeVisible()
})

test('says clearly when automatic backups are off and when the list cannot be loaded', async ({ page }) => {
  await signIn(page)
  await mockApi(page, (_request, url) => {
    if (url.pathname === '/api/v1/system/backups/schedule') return { data: { enabled: false, running: false, state_error: false } }
    if (url.pathname === '/api/v1/system/backups') return { status: 500, error: { code: 'INTERNAL', message: 'Sicherungsordner nicht lesbar' } }
  })
  await page.goto('/settings/backups')
  await expect(page.getByText('Es werden keine Sicherungen von selbst erstellt.', { exact: false })).toBeVisible()
  await expect(page.getByText('Sicherungsordner nicht lesbar', { exact: false })).toBeVisible({ timeout: 15_000 })
})

test('other roles cannot open the backup management', async ({ page }) => {
  await signIn(page, 'manager')
  let requests = 0
  await mockApi(page, (_request, url) => { if (url.pathname.startsWith('/api/v1/system/backup')) requests += 1; return undefined })
  await page.goto('/settings/backups')
  await expect(page.getByText('Diese Einstellung können nur Administratoren öffnen.')).toBeVisible()
  expect(requests).toBe(0)
})
