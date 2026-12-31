import axios from 'axios'
import { api } from './api'
import { object } from './equipmentWire'
import { fetchFile, listOf } from './finance'
import { wireReader, wireRequest } from './moduleWire'
import { BUSINESS_DOCUMENT_LABELS, type BusinessDocument, type BusinessDocumentInput, type LayoutRules, type LayoutSettings, type LayoutView } from '../types/documentLayout'

const LAYOUTS = '/api/v1/invoices/layouts'
const DOCUMENTS = '/api/v1/invoices/documents'
const WHAT = 'Belegvorlagen'
const incomplete = () => new Error(`${WHAT}: Die Antwort des Servers ist unvollständig. Bitte neu laden.`)

/** Der Dienst liefert Vorlagen immer vollständig; geprüft wird, worauf sich der Editor verlässt. */
function parseSettings(raw: unknown, rules: LayoutRules): LayoutSettings {
  if (!object(raw) || !object(raw.style) || !object(raw.style.blocks) || !Array.isArray(raw.style.footer) || !object(raw.documents)) throw incomplete()
  for (const { key } of rules.documents) {
    const document = raw.documents[key]
    if (!object(document) || !object(document.content)) throw incomplete()
    const { columns, options, texts, contact } = document.content
    if (!Array.isArray(columns) || !object(options) || !Array.isArray(texts) || !object(contact)) throw incomplete()
  }
  return raw as unknown as LayoutSettings
}

function parseView(raw: unknown): LayoutView {
  const read = wireReader(raw, WHAT)
  if (!object(raw) || !object(raw.rules)) throw incomplete()
  const { documents, blocks, slots, fonts, placeholders, positions, languages, wording } = raw.rules
  if (![documents, blocks, slots, fonts, placeholders, positions, languages].every(Array.isArray) || !object(wording)) throw incomplete()
  const rules = raw.rules as unknown as LayoutRules
  return { revision: read.number('revision'), updated_at: read.optional('updated_at', read.time), settings: parseSettings(raw.settings, rules), defaults: parseSettings(raw.defaults, rules), rules }
}

/** Bei Dateianfragen steckt auch die Fehlermeldung in einem Blob. */
async function previewError(error: unknown): Promise<Error> {
  if (axios.isAxiosError(error) && error.response?.status === 400 && error.response.data instanceof Blob) {
    try {
      const body: unknown = JSON.parse(await error.response.data.text())
      if (object(body) && object(body.error) && typeof body.error.message === 'string') return new Error(body.error.message)
    } catch { /* keine lesbare Meldung */ }
  }
  return new Error('Die Vorschau konnte nicht erstellt werden. Ihre Eingaben bleiben erhalten.')
}

export const documentLayouts = {
  load: () => wireRequest('get', LAYOUTS, parseView),
  save: (revision: number, settings: LayoutSettings) => wireRequest('put', LAYOUTS, parseView, { revision, settings }),
  /** PDF mit Beispieldaten; der Dienst speichert dabei nichts. */
  preview: async (document: string, language: string, settings: LayoutSettings, signal: AbortSignal): Promise<Blob> => {
    try {
      const { data } = await api.post<Blob>(`${LAYOUTS}/preview`, { document, language, settings }, { responseType: 'blob', signal })
      return data
    } catch (error) {
      throw axios.isCancel(error) ? error : await previewError(error)
    }
  },
}

function parseDocument(raw: unknown): BusinessDocument {
  const read = wireReader(raw, 'Beleg')
  return { id: read.id('id'), kind: read.oneOf('kind', BUSINESS_DOCUMENT_LABELS), number: read.text('number'), document_date: read.day('document_date'), customer_name: read.text('customer_name'), created_at: read.time('created_at'),
    quote_id: read.optional('quote_id', read.id) ?? undefined, sent_at: read.optional('sent_at', read.time) ?? undefined, sent_to: read.optional('sent_to', read.text) ?? undefined }
}

export const businessDocuments = {
  list: (filter: { quote_id: string } | { project_id: string }) => api.get<unknown>(DOCUMENTS, { params: filter }).then(response => listOf(parseDocument, 'Belege')(response.data)),
  create: (input: BusinessDocumentInput) => wireRequest('post', DOCUMENTS, parseDocument, input),
  /** Sendet eine Auftragsbestätigung an die E-Mail-Adresse aus dem Angebot. */
  send: (id: string) => wireRequest('post', `${DOCUMENTS}/${id}/send`, parseDocument),
  pdf: (id: string) => fetchFile(`${DOCUMENTS}/${id}/pdf`),
}
