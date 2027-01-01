import { pick } from './picker.fixture'
import { test, expect, type Page } from '@playwright/test'

const tenant = '0c6a593d-f172-4d54-88be-a2608cfdf64c', me = '4e0db0a2-7fe1-4369-b216-8080161ae10d'
const box = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', mine = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', mailId = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc'
const projectId = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd', fileId = 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', now = '2026-11-02T09:30:00Z'
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/

type Row = Record<string, unknown>
interface Options { role?: string; mailboxes?: Row[]; html?: string; sendStatus?: string; sendText?: string; listFails?: boolean; stale?: boolean }

const connection = { imap_host: 'imap.example.invalid', imap_port: 993, imap_tls_mode: 'implicit', smtp_host: 'smtp.example.invalid', smtp_port: 465, smtp_tls_mode: 'implicit', username: 'buero@example.invalid' }
const mailbox = (change: Row = {}): Row => ({ id: box, type: 'general', label: 'Büro', email: 'buero@example.invalid', sender_name: 'Büro', can_manage: true, last_sync_at: now, sync_error: '', sync_error_text: '', ...connection, ...change })
const message = (change: Row = {}): Row => ({
  id: mailId, mailbox_id: box, mailbox_label: 'Büro', mailbox_type: 'general', author_user_id: null, direction: 'inbound', status: 'received', status_code: '', status_text: '', revision: 1,
  from_address: 'kundin@example.invalid', from_name: 'Kundin', to: ['buero@example.invalid'], cc: [], reply_to: '', subject: 'Anfrage Bühne', preview: 'Guten Tag', body_text: 'Guten Tag,\nbitte um ein Angebot.', body_html: '',
  is_truncated: false, is_read: false, is_archived: false, project_id: null, project_name: '', received_at: now, sent_at: null, created_at: now, updated_at: now, attachments: [], ...change,
})

const without = (row: Row, keys: string[]): Row => Object.fromEntries(Object.entries(row).filter(([key]) => !keys.includes(key)))

/** Bildet den Benachrichtigungsdienst nach; unbekannte Felder lehnt er wie das Original ab. */
async function fixture(page: Page, path: string, options: Options = {}) {
  const role = options.role ?? 'manager'
  const calls: { method: string; path: string; body: Row }[] = [], lists: URLSearchParams[] = [], external: string[] = []
  const state = {
    mailboxes: options.mailboxes ?? [mailbox()],
    mails: [message(options.html ? { body_html: options.html, body_text: '' } : {})],
    preferences: [
      { type: 'mail_received_personal', channel: 'in_app', enabled: true }, { type: 'mail_received_shared', channel: 'in_app', enabled: false },
      { type: 'mail_sync_failed', channel: 'in_app', enabled: true }, { type: 'mail_sync_failed', channel: 'email', enabled: false, recipient_email: 'person@example.invalid' },
    ] as Row[],
  }
  await page.addInitScript(({ tenant, me, role }) => {
    localStorage.setItem('cratedesk_onboarding_done', 'true')
    localStorage.setItem('auth-storage', JSON.stringify({ version: 0, state: { token: `fixture.${btoa(JSON.stringify({ role, sub: me, user_id: me, tenant_id: tenant }))}.fixture`, refreshToken: 'fixture', tenantId: tenant, isAuthenticated: true, user: { id: me, email: 'fixture@example.invalid', name: 'Büroteam' } } }))
  }, { tenant, me, role })
  await page.route('**/*.tracker.invalid/**', route => { external.push(route.request().url()); return route.fulfill({ status: 204 }) })
  await page.route('**/api/v1/**', async route => {
    const request = route.request(), url = new URL(request.url()), at = url.pathname, method = request.method()
    const reply = (data: unknown, status = 200) => route.fulfill({ status, json: { data, error: null } })
    const refuse = (status: number, code: string, text: string) => route.fulfill({ status, json: { data: null, error: { code, message: text } } })
    const paged = (rows: Row[]) => route.fulfill({ json: { data: rows.map(row => ({ ...row, body_text: '', body_html: '' })), meta: { page: 1, per_page: 25, ...(rows.length && { total: rows.length }) }, error: null } })
    const body = (): Row => request.postDataJSON() ?? {}
    const strict = (value: Row, keys: string[]) => Object.keys(value).every(key => keys.includes(key)) && keys.every(key => key in value)
    if (method !== 'GET') calls.push({ method, path: at, body: method === 'DELETE' ? {} : body() })

    if (at === '/api/v1/setup/status') return reply({ is_completed: true })
    if (at === '/api/v1/config/modules.enabled') return reply({ key: 'modules.enabled', value: ['mail'] })
    if (at === '/api/v1/config/email.signature') return reply({ key: 'email.signature', value: { text: 'Viele Grüße\nBüroteam' } })
    if (at === '/api/v1/projects') return route.fulfill({ json: { data: [{ id: projectId, name: 'Stadtfest' }], meta: { page: 1, per_page: 50, total: 1 }, error: null } })
    if (at === '/api/v1/customers') return reply([{ id: projectId, company_name: 'Muster GmbH', email: 'info@muster.invalid' }])
    if (at === '/api/v1/notifications/unread-count') return reply({ count: 0 })
    if (at === '/api/v1/notification-preferences') {
      if (method === 'GET') return reply(state.preferences)
      const change = body()
      if (!strict(change, ['type', 'channel', 'enabled'])) return refuse(400, 'BAD_REQUEST', 'Unbekanntes Feld')
      const row = state.preferences.find(item => item.type === change.type && item.channel === change.channel)!
      row.enabled = change.enabled
      return reply(row)
    }

    if (at === '/api/v1/mail') {
      if (options.listFails) return refuse(500, 'INTERNAL', 'pq: broken')
      lists.push(url.searchParams)
      const wanted = url.searchParams
      return paged(state.mails.filter(mail => mail.direction === (wanted.get('direction') ?? 'inbound') && mail.status !== 'draft'
        && (mail.direction === 'outbound' || String(mail.is_archived) === (wanted.get('archived') ?? 'false'))
        && (!wanted.get('project_id') || mail.project_id === wanted.get('project_id')) && (!wanted.get('is_read') || String(mail.is_read) === wanted.get('is_read'))))
    }
    if (at === '/api/v1/mail/unread-count') { const total = state.mails.filter(mail => mail.direction === 'inbound' && !mail.is_read).length; return reply({ total, general: total, invoices: 0, personal: 0 }) }
    if (at === '/api/v1/mail/drafts') return paged(state.mails.filter(mail => mail.status === 'draft'))

    const mailboxKeys = ['type', 'label', 'email', 'sender_name', 'imap_host', 'imap_port', 'imap_tls_mode', 'smtp_host', 'smtp_port', 'smtp_tls_mode', 'username', 'password']
    if (at === '/api/v1/mail/mailboxes') {
      if (method === 'GET') return reply(state.mailboxes)
      const input = body()
      if (!strict(input, mailboxKeys)) return refuse(400, 'BAD_REQUEST', 'Unbekanntes Feld')
      const open = without(input, ['password'])
      const created = mailbox({ ...open, id: mine, last_sync_at: null })
      state.mailboxes.push(created)
      return reply(created, 201)
    }
    const box_ = /^\/api\/v1\/mail\/mailboxes\/([^/]+)(\/\w+)?$/.exec(at)
    if (box_) {
      if (box_[2] === '/test') return reply({ imap: { ok: true, code: 'login_ok', message: 'Verbindung und Anmeldung erfolgreich.' }, smtp: { ok: false, code: 'authentication_failed', message: 'Die Anmeldung wurde abgelehnt. Bitte Benutzername und Passwort prüfen.' } })
      if (box_[2] === '/sync') return refuse(502, 'MAIL_SYNC_FAILED', 'Der Server ist nicht erreichbar. Bitte Adresse und Port prüfen.')
      if (method === 'DELETE') { state.mailboxes = state.mailboxes.filter(item => item.id !== box_[1]); return route.fulfill({ status: 204 }) }
      const input = body()
      if (!strict(input, mailboxKeys)) return refuse(400, 'BAD_REQUEST', 'Unbekanntes Feld')
      const open = without(input, ['password'])
      const row = state.mailboxes.find(item => item.id === box_[1])!
      return reply(Object.assign(row, open))
    }

    const composeKeys = ['id', 'expected_revision', 'mailbox_id', 'to', 'cc', 'subject', 'body_text', 'project_id', 'reply_to_message_id', 'attachment_ids', 'attachments']
    const store = (input: Row, change: Row) => {
      const old = state.mails.find(mail => mail.id === input.id)
      const kept = state.mails.flatMap(mail => mail.attachments as Row[]).filter(file => (input.attachment_ids as string[]).includes(String(file.id)))
      const added = (input.attachments as Row[]).map(file => ({ id: fileId, filename: file.filename, mime_type: file.mime_type, size_bytes: Buffer.from(String(file.data), 'base64').length }))
      const saved = message({ id: input.id, direction: 'outbound', author_user_id: me, revision: Number(old?.revision ?? 0) + 1, mailbox_id: input.mailbox_id, mailbox_label: input.mailbox_id ? 'Büro' : '', from_address: 'buero@example.invalid', from_name: 'Büro',
        to: input.to, cc: input.cc, subject: input.subject, preview: String(input.body_text).slice(0, 40), body_text: input.body_text, project_id: input.project_id, project_name: input.project_id ? 'Stadtfest' : '', is_read: true, received_at: null, attachments: [...kept, ...added], ...change })
      state.mails = [...state.mails.filter(mail => mail.id !== input.id), saved]
      return saved
    }
    if (at.startsWith('/api/v1/mail/drafts/')) {
      const id = at.split('/').pop()
      if (method === 'DELETE') { state.mails = state.mails.filter(mail => mail.id !== id); return route.fulfill({ status: 204 }) }
      const input = body()
      if (!strict(input, composeKeys) || input.id !== id) return refuse(400, 'BAD_REQUEST', 'Unbekanntes Feld')
      if (options.stale) return refuse(409, 'DRAFT_CHANGED', 'Dieser Entwurf wurde inzwischen an anderer Stelle geändert. Bitte neu öffnen.')
      return reply(store(input, { status: 'draft' }))
    }
    if (at === '/api/v1/mail/send') {
      const input = body()
      if (!strict(input, composeKeys)) return refuse(400, 'BAD_REQUEST', 'Unbekanntes Feld')
      const status = options.sendStatus ?? 'accepted'
      return reply(store(input, { status, status_text: options.sendText ?? 'Vom Mailserver angenommen.', sent_at: status === 'failed' ? null : now }))
    }
    const single = /^\/api\/v1\/mail\/messages\/([^/]+)(\/\w+)?/.exec(at)
    if (single) {
      const row = state.mails.find(mail => mail.id === single[1])
      if (!row) return refuse(404, 'NOT_FOUND', 'Nicht gefunden')
      const change = method === 'GET' ? {} : body()
      if (single[2] === '/attachments') return route.fulfill({ body: 'Rider', contentType: 'application/octet-stream', headers: { 'content-disposition': 'attachment; filename="rider.pdf"' } })
      if (single[2] === '/read') row.is_read = change.is_read
      if (single[2] === '/archived') row.is_archived = change.archived
      if (single[2] === '/project') { row.project_id = change.project_id; row.project_name = change.project_id ? 'Stadtfest' : '' }
      return reply(row)
    }
    return reply([])
  })
  await page.goto(path)
  return { calls, lists, state, external, bodies: (method: string, end: string) => calls.filter(call => call.method === method && call.path.endsWith(end)).map(call => call.body) }
}

test('mailbox is created with the exact backend fields and tested separately for IMAP and SMTP', async ({ page }) => {
  const { bodies } = await fixture(page, '/settings/email-accounts', { mailboxes: [] })
  await expect(page.getByText('Noch kein Postfach eingerichtet')).toBeVisible()
  await page.getByRole('button', { name: 'Postfach hinzufügen' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Speichern und testen' }).click()
  await expect(dialog.getByRole('alert')).toHaveText('Bitte eine Bezeichnung angeben.')
  await dialog.getByLabel('Art').selectOption('invoices')
  await dialog.getByLabel('Bezeichnung').fill('Rechnungen')
  await dialog.getByLabel('E-Mail-Adresse').fill('rechnung@example.invalid')
  await dialog.getByLabel('IMAP-Server').fill('imap.example.invalid')
  await dialog.getByLabel('SMTP-Server').fill('smtp.example.invalid')
  await dialog.getByLabel('SMTP-Verschlüsselung').selectOption('starttls')
  await expect(dialog.getByLabel('SMTP-Port')).toHaveValue('587')
  await dialog.getByLabel('Passwort').fill('fixture-only')
  await dialog.getByRole('button', { name: 'Speichern und testen' }).click()
  const card = page.getByRole('region', { name: 'Postfach Rechnungen' })
  await expect(card.getByText('Empfang (IMAP): Verbindung und Anmeldung erfolgreich.')).toBeVisible()
  await expect(card.getByText('Versand (SMTP): Die Anmeldung wurde abgelehnt.', { exact: false })).toBeVisible()
  expect(bodies('POST', '/mailboxes')).toEqual([{ type: 'invoices', label: 'Rechnungen', email: 'rechnung@example.invalid', sender_name: '', imap_host: 'imap.example.invalid', imap_port: 993, imap_tls_mode: 'implicit', smtp_host: 'smtp.example.invalid', smtp_port: 587, smtp_tls_mode: 'starttls', username: 'rechnung@example.invalid', password: 'fixture-only' }])
  expect(bodies('POST', '/test')).toHaveLength(1)
  await page.reload()
  await expect(card).toBeVisible()
})

test('mailbox edit keeps the password, shows a failed sync and deletes only after confirmation', async ({ page }) => {
  const { bodies, calls } = await fixture(page, '/settings/email-accounts')
  const card = page.getByRole('region', { name: 'Postfach Büro' })
  await card.getByRole('button', { name: 'Jetzt abrufen' }).click()
  await expect(card.getByRole('alert')).toContainText('Der Server ist nicht erreichbar')
  await card.getByRole('button', { name: 'Bearbeiten' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByLabel('Passwort')).toHaveValue('')
  await expect(dialog.getByLabel('Art').locator('option[value=personal]')).toHaveCount(0)
  await dialog.getByLabel('IMAP-Server').fill('neu.example.invalid')
  await dialog.getByRole('button', { name: 'Speichern und testen' }).click()
  await expect(dialog.getByRole('alert')).toContainText('Passwort erneut eingeben')
  await dialog.getByLabel('IMAP-Server').fill('imap.example.invalid')
  await dialog.getByLabel('Bezeichnung').fill('Zentrale')
  await dialog.getByRole('button', { name: 'Speichern und testen' }).click()
  const renamed = page.getByRole('region', { name: 'Postfach Zentrale' })
  await expect(renamed).toBeVisible()
  expect(bodies('PUT', box)[0]).toMatchObject({ label: 'Zentrale', password: '' })
  await renamed.getByRole('button', { name: 'Löschen' }).click()
  expect(calls.filter(call => call.method === 'DELETE')).toHaveLength(0)
  await page.getByRole('dialog').getByRole('button', { name: 'Löschen' }).click()
  await expect(page.getByText('Noch kein Postfach eingerichtet')).toBeVisible()
  expect(calls.some(call => call.method === 'DELETE' && call.path === `/api/v1/mail/mailboxes/${box}`)).toBe(true)
})

test('role user can only add personal mailboxes and sees no connection data of shared ones', async ({ page }) => {
  const plain = without(mailbox({ can_manage: false }), Object.keys(connection))
  await fixture(page, '/settings/email-accounts', { role: 'user', mailboxes: [plain] })
  const card = page.getByRole('region', { name: 'Postfach Büro' })
  await expect(card.getByRole('button', { name: 'Jetzt abrufen' })).toBeVisible()
  await expect(card.getByRole('button', { name: 'Bearbeiten' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Postfach hinzufügen' }).click()
  await expect(page.getByLabel('Art').locator('option')).toHaveCount(1)
})

test('wer im Dialog sofort lostippt, behält den Cursor auch auf einem langsamen Rechner', async ({ page }) => {
  await page.addInitScript(() => {
    const draw = window.requestAnimationFrame.bind(window)
    window.requestAnimationFrame = work => draw(time => { setTimeout(() => work(time), 600) })
  })
  await fixture(page, '/mail/inbox')
  await page.getByRole('button', { name: /Anfrage Bühne/ }).click()
  await page.getByRole('region', { name: 'Ausgewählte E-Mail' }).getByRole('button', { name: 'Projekt zuordnen' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('button', { name: 'Dialog schließen' })).toBeFocused({ timeout: 300 })
  const field = dialog.getByRole('combobox', { name: 'Projekt', exact: true })
  await field.fill('Stadtfest')
  await page.waitForTimeout(900)
  await expect(field).toBeFocused()
  await expect(dialog.getByRole('option', { name: 'Stadtfest' })).toBeVisible()
})

test('opening marks as read, project and archive are stored and survive a reload', async ({ page }) => {
  const { bodies, lists } = await fixture(page, '/mail/inbox')
  await page.getByRole('button', { name: /Anfrage Bühne/ }).click()
  const detail = page.getByRole('region', { name: 'Ausgewählte E-Mail' })
  await expect(detail.getByText('bitte um ein Angebot', { exact: false })).toBeVisible()
  await expect(detail.getByRole('button', { name: 'Als ungelesen markieren' })).toBeEnabled()
  expect(bodies('PUT', '/read')).toEqual([{ is_read: true }])
  await detail.getByRole('button', { name: 'Als ungelesen markieren' }).click()
  await expect(detail.getByRole('button', { name: 'Als gelesen markieren' })).toBeVisible()
  expect(bodies('PUT', '/read')).toEqual([{ is_read: true }, { is_read: false }])
  await detail.getByRole('button', { name: 'Projekt zuordnen' }).click()
  await pick(page.getByRole('dialog'), 'Projekt', 'Stadtfest')
  await page.getByRole('dialog').getByRole('button', { name: 'Speichern' }).click()
  await expect(detail.getByRole('link', { name: 'Stadtfest' })).toBeVisible()
  expect(bodies('PUT', '/project')).toEqual([{ project_id: projectId }])
  await page.reload()
  await expect(detail.getByRole('link', { name: 'Stadtfest' })).toBeVisible()
  await page.getByRole('button', { name: 'Alle E-Mails zu „Stadtfest“ zeigen' }).click()
  await expect.poll(() => lists.at(-1)?.get('project_id')).toBe(projectId)
  await page.getByRole('button', { name: 'Filter entfernen' }).click()
  await page.getByRole('button', { name: /Anfrage Bühne/ }).click()
  await detail.getByRole('button', { name: 'Archivieren' }).click()
  await expect(page.getByText('Keine E-Mails im Posteingang')).toBeVisible()
  expect(bodies('PUT', '/archived')).toEqual([{ archived: true }])
  await page.getByLabel('Anzeigen').selectOption('archived')
  await expect(page.getByRole('button', { name: /Anfrage Bühne/ })).toBeVisible()
  await page.screenshot({ path: test.info().outputPath('cratedesk-mail-inbox.png'), fullPage: true })
})

test('html mail runs no scripts and loads remote images only after consent', async ({ page }) => {
  const { external } = await fixture(page, `/mail/inbox?id=${mailId}`, { html: '<p>Hallo <b>Welt</b></p><script>parent.hacked=1</script><img src="https://a.tracker.invalid/p.png" onerror="parent.hacked=1"><div style="background:url(https://b.tracker.invalid/q.png)">x</div><form action="https://c.tracker.invalid/"><input name="pw"></form><a href="https://example.invalid/">Link</a>' })
  const frame = page.frameLocator('iframe[title="Inhalt der E-Mail"]')
  await expect(frame.getByText('Hallo Welt')).toBeVisible()
  await expect(frame.locator('script, form, input')).toHaveCount(0)
  await expect(frame.getByRole('link', { name: 'Link' })).toHaveAttribute('rel', 'noopener noreferrer')
  await expect(page.locator('iframe[title="Inhalt der E-Mail"]')).toHaveAttribute('sandbox', 'allow-popups allow-popups-to-escape-sandbox')
  await page.waitForTimeout(500)
  expect(external).toEqual([])
  await page.getByRole('button', { name: 'Externe Bilder laden' }).click()
  await expect.poll(() => external.length).toBeGreaterThan(0)
  expect(await page.evaluate(() => 'hacked' in window)).toBe(false)
})

test('failed list is reported as error and never as empty inbox', async ({ page }) => {
  await fixture(page, '/mail/inbox', { listFails: true })
  await expect(page.getByRole('alert').filter({ hasText: 'E-Mails konnten nicht geladen werden' })).toBeVisible({ timeout: 15_000 })
  await expect(page.getByText('Keine E-Mails im Posteingang')).toHaveCount(0)
})

test('without mailbox the inbox leads to the settings', async ({ page }) => {
  const { state } = await fixture(page, '/settings/email-accounts', { mailboxes: [] })
  state.mails = []
  await page.goto('/mail/inbox')
  await page.getByRole('button', { name: 'Postfach einrichten' }).click()
  await expect(page).toHaveURL(/settings\/email-accounts/)
})

test('draft is stored on the server, reopened after reload and deleted', async ({ page }) => {
  const { bodies, calls } = await fixture(page, '/mail/compose')
  await expect(page.getByLabel('Nachricht', { exact: true })).toHaveValue(/Viele Grüße\nBüroteam/)
  await page.getByLabel('An', { exact: true }).fill('Must')
  await page.getByRole('button', { name: 'Muster GmbH – info@muster.invalid' }).click()
  await page.getByLabel('Betreff').fill('Angebot')
  await page.getByLabel('Anhänge').setInputFiles({ name: 'plan.txt', mimeType: 'text/plain', buffer: Buffer.from('Plan') })
  await page.getByRole('button', { name: 'Als Entwurf speichern' }).click()
  await expect(page).toHaveURL(/draft=/)
  const first = bodies('PUT', String(calls.at(-1)?.path.split('/').pop()))[0]
  expect(first).toMatchObject({ expected_revision: null, mailbox_id: box, to: ['info@muster.invalid'], cc: [], subject: 'Angebot', project_id: null, reply_to_message_id: null, attachment_ids: [], attachments: [{ filename: 'plan.txt', mime_type: 'text/plain', data: Buffer.from('Plan').toString('base64') }] })
  expect(first.id).toMatch(UUID)
  await page.getByLabel('Betreff').fill('Angebot 2')
  await page.getByRole('button', { name: 'Als Entwurf speichern' }).click()
  await expect.poll(() => calls.filter(call => call.path.includes('/drafts/')).length).toBe(2)
  expect(calls.at(-1)?.body).toMatchObject({ id: first.id, expected_revision: 1, subject: 'Angebot 2', attachment_ids: [fileId], attachments: [] })
  await page.goto('/mail/sent?view=drafts')
  await page.getByRole('button', { name: /Angebot 2/ }).first().click()
  await expect(page.getByLabel('Betreff')).toHaveValue('Angebot 2')
  await expect(page.getByLabel('An', { exact: true })).toHaveValue('info@muster.invalid')
  await expect(page.getByText('plan.txt (4 B)')).toBeVisible()
  await page.goto('/mail/sent?view=drafts')
  await page.getByRole('button', { name: 'Entwurf „Angebot 2“ löschen' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Löschen' }).click()
  await expect(page.getByText('Keine Entwürfe')).toBeVisible()
  expect(calls.at(-1)).toMatchObject({ method: 'DELETE', path: `/api/v1/mail/drafts/${first.id}` })
})

test('reply is sent over the original mailbox and shown with an honest status', async ({ page }) => {
  const { bodies } = await fixture(page, `/mail/inbox?id=${mailId}`)
  await page.getByRole('link', { name: 'Antworten' }).click()
  await expect(page.getByLabel('An', { exact: true })).toHaveValue('kundin@example.invalid')
  await expect(page.getByLabel('Betreff')).toHaveValue('Re: Anfrage Bühne')
  await expect(page.getByLabel('Nachricht', { exact: true })).toHaveValue(/> bitte um ein Angebot\./)
  await page.getByLabel('Kopie (CC)').fill('"Muster, Max" <max@example.invalid>; team@example.invalid')
  await page.screenshot({ path: test.info().outputPath('cratedesk-mail-compose.png'), fullPage: true })
  await page.getByRole('button', { name: 'Senden', exact: true }).click()
  await expect(page).toHaveURL(/\/mail\/sent\?id=/)
  await expect(page.getByRole('region', { name: 'Ausgewählte E-Mail' })).toContainText('An Mailserver übergeben')
  await expect(page.getByText('Zugestellt', { exact: true })).toHaveCount(0)
  expect(bodies('POST', '/send')).toHaveLength(1)
  expect(bodies('POST', '/send')[0]).toMatchObject({ mailbox_id: box, to: ['kundin@example.invalid'], cc: ['max@example.invalid', 'team@example.invalid'], reply_to_message_id: mailId, expected_revision: null })
})

test('rejected message stays editable and the retry reuses the same id', async ({ page }) => {
  const { bodies } = await fixture(page, '/mail/compose', { sendStatus: 'failed', sendText: 'Der Mailserver hat mindestens einen Empfänger abgelehnt.' })
  await page.getByRole('button', { name: 'Senden', exact: true }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'mindestens einen Empfänger angeben' })).toBeVisible()
  await page.getByLabel('An', { exact: true }).fill('falsch@')
  await page.getByRole('button', { name: 'Senden', exact: true }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'ungültig: falsch@' })).toBeVisible()
  expect(bodies('POST', '/send')).toHaveLength(0)
  await page.getByLabel('An', { exact: true }).fill('ziel@example.invalid')
  await page.getByLabel('Betreff').fill('Test')
  await page.getByRole('button', { name: 'Senden', exact: true }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'Nicht gesendet: Der Mailserver hat mindestens einen' })).toBeVisible()
  await expect(page.getByLabel('Betreff')).toHaveValue('Test')
  await page.getByRole('button', { name: 'Senden', exact: true }).click()
  await expect.poll(() => bodies('POST', '/send').length).toBe(2)
  const [first, second] = bodies('POST', '/send')
  expect(second).toMatchObject({ id: first.id, expected_revision: 1 })
})

test('changed draft is not overwritten and unsaved input asks before leaving', async ({ page }) => {
  await fixture(page, '/mail/compose', { stale: true })
  await page.getByLabel('Betreff').fill('Eigener Stand')
  await page.getByRole('button', { name: 'Als Entwurf speichern' }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'an anderer Stelle geändert' })).toBeVisible()
  await expect(page.getByLabel('Betreff')).toHaveValue('Eigener Stand')
  await page.getByRole('link', { name: /Posteingang/ }).click()
  await expect(page.getByRole('dialog', { name: 'Änderungen verwerfen?' })).toBeVisible()
  await page.getByRole('dialog').getByRole('button', { name: 'Abbrechen' }).click()
  await expect(page.getByLabel('Betreff')).toHaveValue('Eigener Stand')
})

test('notification preferences use the real endpoint and survive a reload', async ({ page }) => {
  const { bodies } = await fixture(page, '/settings/notifications')
  const toggle = page.getByRole('checkbox', { name: 'Postfach kann nicht abgerufen werden: E-Mail' })
  await expect(page.getByRole('checkbox')).toHaveCount(4)
  await toggle.click()
  await expect(toggle).toBeChecked()
  await expect(page.getByText('an person@example.invalid')).toBeVisible()
  expect(bodies('PUT', '/notification-preferences')).toEqual([{ type: 'mail_sync_failed', channel: 'email', enabled: true }])
  await page.reload()
  await expect(toggle).toBeChecked()
})
