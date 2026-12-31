import { readFileSync } from 'node:fs'
import type { Page } from '@playwright/test'
import { jsPDF } from 'jspdf'
import type { LayoutRules, LayoutSettings } from '../src/types/documentLayout'
import { mockApi, signIn, type Reply, type Role } from './platform.fixture'

/** Vorgaben des Dienstes; services/invoice prüft, dass die Datei aktuell ist. */
export const contract = JSON.parse(readFileSync(new URL('./document-layout.fixture.json', import.meta.url), 'utf8')) as { defaults: LayoutSettings; rules: LayoutRules }
/** Ein Bildpunkt genügt: Geprüft wird die Anzeige, nicht das Bild. */
export const pixel = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')

export function samplePdf(text: string, pages = 1): Buffer {
  const pdf = new jsPDF()
  pdf.text(text, 20, 40)
  for (let page = 1; page < pages; page++) { pdf.addPage(); pdf.text(`Seite ${page + 1}`, 20, 40) }
  return Buffer.from(pdf.output('arraybuffer'))
}

export interface LayoutServer {
  revision: number
  settings: LayoutSettings
  saves: { revision: number; settings: LayoutSettings }[]
  previews: { document: string; settings: LayoutSettings }[]
  logo: Buffer | null
  uploads: string[]
  /** Antwort des Dienstes auf die nächste Vorschau. */
  refuse: string
  pdf: Buffer
}

/** Kleiner Nachbau von Vorlagen und Firmenlogo; gespeichert wird wie im Dienst nur mit passender Revision. */
export async function layoutPage(page: Page, path = '/settings/document-layouts', role: Role = 'admin', initial: Partial<LayoutServer> = {}, other?: (path: string) => Reply | undefined) {
  const server: LayoutServer = { revision: 3, settings: structuredClone(contract.defaults), saves: [], previews: [], logo: null, uploads: [], refuse: '', pdf: samplePdf('Rechnung'), ...initial }
  await signIn(page, role)
  await mockApi(page, async (request, url, route) => {
    const method = request.method(), at = url.pathname.replace('/api/v1', '')
    const view = () => ({ revision: server.revision, updated_at: null, settings: server.settings, ...contract })
    if (at === '/tenants/current/logo') {
      if (method === 'PUT') { server.uploads.push(request.headers()['content-type']); server.logo = pixel; return { data: { content_type: 'image/png', width: 1, height: 1, version: 'a', updated_at: '2026-03-10T09:00:00Z' } } }
      if (method === 'DELETE') server.logo = null
      await (server.logo ? route.fulfill({ status: 200, body: server.logo, headers: { 'content-type': 'image/png' } }) : route.fulfill({ status: 204 }))
      return 'handled'
    }
    if (at === '/invoices/layouts/preview') {
      server.previews.push(request.postDataJSON())
      if (server.refuse) return { status: 400, error: { code: 'BAD_REQUEST', message: server.refuse } }
      await route.fulfill({ status: 200, body: server.pdf, headers: { 'content-type': 'application/pdf' } })
      return 'handled'
    }
    if (at === '/invoices/layouts') {
      if (method === 'GET') return { data: view() }
      const body = request.postDataJSON() as { revision: number; settings: LayoutSettings }
      server.saves.push(body)
      if (body.revision !== server.revision) return { status: 409, error: { code: 'CONFLICT', message: 'Die Vorlagen wurden inzwischen geändert.' } }
      server.revision++
      server.settings = body.settings
      return { data: view() }
    }
    return other?.(at)
  })
  await page.goto(path)
  return server
}
