import { pick } from './picker.fixture'
import { expect, test } from '@playwright/test'
import { mockApi, signIn, tenantId, userId } from './platform.fixture'

const projectId = '87fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const documentId = '97fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const attachmentId = 'a7fb1cc5-22c6-4361-adde-5ed6cf8b7f75'
const project = { id: projectId, tenant_id: tenantId, name: 'Stadtfest', status: 'draft', budget: null }
const record = {
  id: documentId, tenant_id: tenantId, document_number: 'LS-2026-001', type: 'delivery_note', title: 'Lieferschein Stadtfest',
  reference_id: projectId, reference_type: 'project', content: 'Zwei Lautsprecher und vier Stative', file_size: 35,
  mime_type: 'text/plain; charset=utf-8', status: 'draft', created_by: userId, created_at: '2026-10-04T18:00:00Z', updated_at: '2026-10-04T18:00:00Z',
}
const attachment = {
  id: attachmentId, tenant_id: tenantId, reference_id: documentId, reference_type: 'document', file_name: 'Unterschrift Müller.pdf',
  file_size: 2048, mime_type: 'application/pdf', sha256: 'a'.repeat(64), has_content: true, uploaded_by: userId, created_at: '2026-10-04T18:05:00Z',
}

test('creates a delivery note with the backend contract and opens it', async ({ page }) => {
  await signIn(page)
  let body: unknown
  await mockApi(page, (request, url) => {
    if (url.pathname === '/api/v1/projects') return { data: [project], meta: { page: 1, per_page: Number(url.searchParams.get('per_page')), total: 1 } }
    if (url.pathname === '/api/v1/documents' && request.method() === 'POST') { body = request.postDataJSON(); return { data: record, status: 201 } }
    if (url.pathname === `/api/v1/documents/${documentId}`) return { data: record }
  })
  await page.goto('/documents')
  await page.getByRole('button', { name: '+ Neues Dokument' }).click()
  await page.getByRole('button', { name: /^Lieferschein/ }).click()
  await expect(page.getByLabel('Dokumenttyp')).toHaveValue('delivery_note')
  await page.getByRole('button', { name: 'Dokument erstellen' }).click()
  await expect(page.getByText('Name ist erforderlich')).toBeVisible()
  await page.getByLabel('Name *').fill(record.title)
  await page.getByLabel('Dokumentnummer *').fill(record.document_number)
  await pick(page, 'Projekt', 'Stadtfest')
  await page.getByLabel('Inhalt').fill(record.content)
  await page.getByRole('button', { name: 'Dokument erstellen' }).click()
  await expect(page.getByRole('heading', { name: record.title })).toBeVisible()
  expect(body).toEqual({
    title: record.title, type: 'delivery_note', document_number: record.document_number, reference_id: projectId,
    reference_type: 'project', content: record.content, mime_type: 'text/plain; charset=utf-8',
  })
})

test('uploads, downloads and removes a real file', async ({ page }) => {
  await signIn(page)
  let stored: typeof attachment[] = []
  let upload = ''
  await mockApi(page, async (request, url, route) => {
    if (url.pathname === `/api/v1/documents/${documentId}`) return { data: record }
    if (url.pathname === '/api/v1/attachments' && request.method() === 'GET') {
      expect(url.searchParams.get('reference_type')).toBe('document')
      expect(url.searchParams.get('reference_id')).toBe(documentId)
      return { data: stored }
    }
    if (url.pathname === '/api/v1/attachments' && request.method() === 'POST') {
      expect(await request.headerValue('content-type')).toContain('multipart/form-data; boundary=')
      upload = request.postDataBuffer()?.toString('utf8') ?? ''
      stored = [attachment]
      return { data: attachment, status: 201 }
    }
    if (url.pathname === `/api/v1/attachments/${attachmentId}/download`) {
      await route.fulfill({ contentType: 'application/pdf', headers: { 'Content-Disposition': `attachment; filename*=UTF-8''${encodeURIComponent(attachment.file_name)}` }, body: '%PDF-1.4' })
      return 'handled'
    }
    if (url.pathname === `/api/v1/attachments/${attachmentId}` && request.method() === 'DELETE') { stored = []; return { status: 200 } }
  })
  await page.goto(`/documents/${documentId}`)
  await expect(page.getByText('Noch keine Dateien.', { exact: false })).toBeVisible()
  await page.locator('input[type=file]').setInputFiles({ name: attachment.file_name, mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4') })
  await expect(page.getByText(attachment.file_name, { exact: true })).toBeVisible()
  for (const part of ['name="reference_id"', documentId, 'name="reference_type"', 'name="file"', '%PDF-1.4']) expect(upload).toContain(part)

  const download = page.waitForEvent('download')
  await page.getByRole('button', { name: `${attachment.file_name} herunterladen` }).click()
  expect((await download).suggestedFilename()).toBe(attachment.file_name)

  page.on('dialog', dialog => void dialog.accept())
  await page.getByRole('button', { name: `${attachment.file_name} löschen` }).click()
  await expect(page.getByText('Noch keine Dateien.', { exact: false })).toBeVisible()
})

test('shows the server reason when a file is rejected', async ({ page }) => {
  await signIn(page)
  await mockApi(page, (request, url) => {
    if (url.pathname === `/api/v1/documents/${documentId}`) return { data: record }
    if (url.pathname === '/api/v1/attachments' && request.method() === 'POST') return { status: 415, error: { code: 'ATTACHMENT_TYPE', message: 'Dieser Dateityp ist nicht erlaubt.' } }
  })
  await page.goto(`/documents/${documentId}`)
  await page.locator('input[type=file]').setInputFiles({ name: 'falsch.pdf', mimeType: 'application/pdf', buffer: Buffer.from('MZ') })
  await expect(page.getByRole('alert').filter({ hasText: 'Dieser Dateityp ist nicht erlaubt.' })).toBeVisible()
})

test('edits a draft and changes its status only through the server', async ({ page }) => {
  await signIn(page)
  let current = { ...record }
  const writes: Array<[string, unknown]> = []
  await mockApi(page, (request, url) => {
    if (request.method() !== 'GET') writes.push([`${request.method()} ${url.pathname}`, request.postDataJSON()])
    if (url.pathname === `/api/v1/documents/${documentId}/status`) { current = { ...current, status: request.postDataJSON().status }; return { data: current } }
    if (url.pathname === `/api/v1/documents/${documentId}`) {
      if (request.method() === 'PUT') current = { ...current, ...request.postDataJSON() }
      return { data: current }
    }
  })
  await page.goto(`/documents/${documentId}`)
  await page.getByRole('button', { name: 'Bearbeiten', exact: true }).click()
  await page.getByLabel('Name *').fill('Lieferschein Tag 2')
  await page.getByRole('button', { name: 'Änderungen speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Lieferschein Tag 2' })).toBeVisible()
  await page.getByRole('button', { name: 'Fertigstellen' }).click()
  await expect(page.getByRole('button', { name: 'Als versendet markieren' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Bearbeiten', exact: true })).toHaveCount(0)
  expect(writes).toEqual([
    [`PUT /api/v1/documents/${documentId}`, expect.objectContaining({ title: 'Lieferschein Tag 2', document_number: 'LS-2026-001', reference_id: projectId, reference_type: 'project' })],
    [`POST /api/v1/documents/${documentId}/status`, { status: 'generated' }],
  ])
})

test('a viewer can read but gets no write controls', async ({ page }) => {
  await signIn(page, 'viewer')
  await mockApi(page, (_request, url) => {
    if (url.pathname === '/api/v1/documents') return { data: [record] }
    if (url.pathname === `/api/v1/documents/${documentId}`) return { data: record }
    if (url.pathname === '/api/v1/attachments') return { data: [attachment] }
  })
  await page.goto('/documents')
  await expect(page.getByText(record.document_number, { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: '+ Neues Dokument' })).toHaveCount(0)
  await page.goto(`/documents/${documentId}`)
  await expect(page.getByRole('button', { name: `${attachment.file_name} herunterladen` })).toBeVisible()
  await expect(page.getByRole('button', { name: `${attachment.file_name} löschen` })).toHaveCount(0)
  await expect(page.getByText('Datei hochladen')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Fertigstellen' })).toHaveCount(0)
})
