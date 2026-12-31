import { expect, test, type Page } from '@playwright/test'
import { serve, type Handler, type Row } from './core.fixture'

const PATH = '/api/v1/system/backup-copy'
const off: Row = {
  kind: '', url: '', username: '', fingerprint: '', has_password: false, encrypted: false, keep_days: 0, folder_available: false, same_drive: false, running: false,
  last_success_at: null, last_file: '', last_failure_at: null, last_error: '',
}
const nas: Row = {
  ...off, kind: 'webdav', url: 'https://nas.example.test/sicherung', username: 'sicherung', has_password: true, encrypted: true, keep_days: 30,
  last_success_at: '2026-12-30T01:32:00Z', last_file: 'cratedesk_auto_20261230_013000.sql.gz.enc',
}
const broken: Row = { ...nas, last_failure_at: '2026-12-31T01:32:00Z', last_error: 'Der Speicherort ist nicht erreichbar.' }
const file = { filename: 'cratedesk_auto_20261230_013000.sql.gz.enc', size: 3 * 1024 * 1024 }
const fingerprint = 'ab'.repeat(32)

interface Server { copy: Row; saved: Row[]; calls: string[]; certificate?: boolean }
const server = (copy: Row, over: Partial<Server> = {}): Server => ({ copy, saved: [], calls: [], ...over })

const answers = (state: Server): Handler => ({ method, path, body }, reply) => {
  if (path === '/api/v1/system/backups/schedule') return reply.ok({ enabled: true, daily_time: '02:30', timezone: 'Europe/Berlin', running: false, state_error: false, last_success_at: '2026-12-30T01:30:00Z' })
  if (path === '/api/v1/system/backups') return reply.ok([])
  if (!path.startsWith(PATH)) return
  if (method !== 'GET') state.calls.push(`${method} ${path.slice(PATH.length)}`)
  if (path === PATH && method === 'PUT') {
    const input = body as Row
    state.saved.push(input)
    if (state.certificate && input.fingerprint !== fingerprint) return reply.route.fulfill({ status: 422, json: { error: { code: 'BACKUP_COPY_CERTIFICATE', message: 'Das Zertifikat ist nicht bekannt.', details: { fingerprint } } } })
    state.copy = input.kind ? { ...nas, kind: input.kind, url: input.url, fingerprint: input.fingerprint, keep_days: input.keep_days, last_success_at: null } : off
    return reply.ok(state.copy)
  }
  if (path === `${PATH}/files`) return reply.ok([file])
  return reply.ok(state.copy)
}
const open = async (page: Page, state: Server) => {
  await serve(page, answers(state), 'admin')
  await page.goto('/settings/backups')
  return page.getByRole('region', { name: 'Zweiter Speicherort' })
}

test('richtet einen Online-Speicher ein und vertraut dem Zertifikat des NAS erst auf Nachfrage', async ({ page }) => {
  const state = server(off, { certificate: true })
  const card = await open(page, state)
  await expect(card.getByText('Bisher liegen alle Sicherungen nur auf diesem Server.', { exact: false })).toBeVisible()
  await card.getByRole('button', { name: 'Zweiten Speicherort einrichten' }).click()
  await expect(card.getByRole('checkbox', { name: /Kopien verschlüsseln/ })).toBeChecked()
  await card.getByLabel('Adresse des Ordners').fill('https://nas.example.test/sicherung')
  await card.getByLabel('Benutzername').fill('sicherung')
  await card.getByLabel('Kennwort des Speichers').fill('nur-ein-test')
  await card.getByLabel('Kennwort für die Verschlüsselung').fill('nur-ein-langer-test')
  await card.getByRole('button', { name: 'Prüfen und speichern' }).click()

  await expect(card.getByRole('alert')).toContainText('ab:ab:ab')
  expect(state.saved).toHaveLength(1)
  expect(state.saved[0]).toMatchObject({ kind: 'webdav', fingerprint: '', password: 'nur-ein-test', passphrase: 'nur-ein-langer-test', keep_days: 90 })
  await card.getByRole('button', { name: 'Diesem Zertifikat vertrauen' }).click()
  await expect(card.getByText('noch keine')).toBeVisible()
  expect(state.saved[1]).toMatchObject({ fingerprint })
})

test('ändert nur die Aufbewahrung, ohne gespeicherte Kennwörter anzufassen', async ({ page }) => {
  const state = server(nas)
  const card = await open(page, state)
  await card.getByRole('button', { name: 'Ändern' }).click()
  await card.getByLabel('Kopien aufbewahren').selectOption('90')
  await card.getByRole('button', { name: 'Prüfen und speichern' }).click()
  await expect(card.getByText('90 Tage')).toBeVisible()
  expect(state.saved[0]).toMatchObject({ password: null, passphrase: null, keep_days: 90 })
})

test('ein Ordner lässt sich erst wählen, wenn er am Server eingebunden ist', async ({ page }) => {
  const card = await open(page, server(off))
  await card.getByRole('button', { name: 'Zweiten Speicherort einrichten' }).click()
  await card.getByLabel('Art').selectOption('folder')
  await expect(card.getByRole('alert')).toContainText('BACKUP_COPY_PATH')
  await expect(card.getByRole('button', { name: 'Prüfen und speichern' })).toBeDisabled()
})

test('zeigt Kopien, holt eine zurück und lässt sich abschalten', async ({ page }) => {
  const state = server(nas)
  const card = await open(page, state)
  await card.getByRole('button', { name: 'Vorhandene Kopien anzeigen' }).click()
  await expect(card.getByRole('cell', { name: '3 MB' })).toBeVisible()
  await card.getByRole('button', { name: 'Zurückholen' }).click()
  await expect(card.getByText('Die Sicherung liegt jetzt wieder auf dem Server.')).toBeVisible()
  await card.getByRole('button', { name: 'Abschalten' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Abschalten' }).click()
  await expect(card.getByRole('button', { name: 'Zweiten Speicherort einrichten' })).toBeVisible()
  expect(state.calls).toEqual([`POST /files/${file.filename}/fetch`, 'PUT '])
})

test('eine fehlgeschlagene Kopie steht in den Einstellungen und auf der Startseite', async ({ page }) => {
  const card = await open(page, server(broken))
  await expect(card.getByRole('alert')).toContainText('Der Speicherort ist nicht erreichbar.')
  await page.goto('/')
  const notice = page.getByRole('region', { name: 'Datensicherung' })
  await expect(notice).toContainText('Die Sicherung wurde nicht auf den zweiten Speicherort kopiert.')
  await expect(notice.getByRole('link', { name: 'Sicherungen ansehen' })).toHaveAttribute('href', '/settings/backups')
})

test('die Startseite schweigt bei gelungener Kopie', async ({ page }) => {
  await serve(page, answers(server(nas)), 'admin')
  const asked = page.waitForResponse(response => response.url().endsWith(PATH))
  await page.goto('/')
  await asked
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Datensicherung' })).toHaveCount(0)
})

test('die Empfehlung klappt auf und passt aufs Handy', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 800 })
  await open(page, server(off))
  const step = page.getByText('Schlüssel getrennt aufbewahren')
  await expect(step).toBeHidden()
  await page.getByText('So empfehlen wir es').click()
  await expect(step).toBeVisible()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(375)
  if (process.env.BACKUP_SHOT) await page.getByText('So empfehlen wir es').locator('..').screenshot({ path: process.env.BACKUP_SHOT })
})
