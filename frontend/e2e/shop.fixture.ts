import type { Page } from '@playwright/test'
import { mockApi } from './platform.fixture'

export type Row = Record<string, unknown>
export const uid = (n: number) => `bbbbbbbb-bbbb-4bbb-8bbb-${String(n).padStart(12, '0')}`
export const movingHead = uid(1), stand = uid(2), party = uid(3), lights = uid(20), heads = uid(21), sound = uid(22), photo = uid(90)
export const TOKEN = 'testkennwort-0123456789-abcdefghijklmnopqrst'

const content = (name: string, quantity = 1) => ({ name, unit: 'Stück', quantity })
interface Article { kind: string; id: string; name: string; description: string; category: string; free: number; net: number | null; photos: string[]; included: Row[] }
const ARTICLES: Article[] = [
  { kind: 'type', id: movingHead, name: 'Movinghead Spot 250', description: 'Heller Scheinwerfer mit beweglichem Kopf.\n\nFür Bühnen bis 10 Meter.', category: heads, free: 3, net: 5000, photos: [photo, uid(91)], included: [content('Netzkabel 5 m')] },
  { kind: 'device', id: stand, name: 'Stativ 3 m', description: '', category: lights, free: 6, net: 1000, photos: [], included: [] },
  { kind: 'set', id: party, name: 'Partyset klein', description: 'Zwei Boxen und ein Mischpult.', category: sound, free: 1, net: null, photos: [], included: [content('Box 12 Zoll', 2), content('Mischpult')] },
]
const CATEGORIES = [{ id: lights, name: 'Licht', parent_id: null }, { id: heads, name: 'Movingheads', parent_id: lights }, { id: sound, name: 'Ton', parent_id: null }]
const company = { name: 'Musterverleih GmbH', email: 'shop@example.test', phone: '09123 4567', street: 'Musterweg 1', zip: '12345', city: 'Musterstadt' }
export const TERMS = 'Die Geräte sind pfleglich zu behandeln.\n\nSchäden sind sofort zu melden.'

interface Refusal { status: number; code: string; message: string; details?: unknown }
interface Options { info?: Row; closed?: boolean; photo?: Buffer; order?: (body: Row, tries: number) => Refusal | 'abort' | undefined }

/** Der öffentliche Shop wie im Dienst: Zeitraum ein Tag je 24 Stunden, Preise netto je Tag, 19 % Umsatzsteuer. */
export async function shopFixture(page: Page, options: Options = {}) {
  const info: Row = {
    company, mode: 'request', show_prices: true, pickup: true, delivery: true, greeting: 'Schön, dass Sie da sind.', terms: TERMS, terms_version: 'v1',
    kleinunternehmer: false, vat_rate: 1900, lead_hours: 24, max_days: 30, delivery_cost: { mode: 'request', flat: null, free_from: null }, earliest_day: '2027-01-02', ...options.info,
  }
  const state = { info, surcharge: 0, places: [] as Row[], orders: [] as Row[], headers: [] as Record<string, string>[], searches: [] as URLSearchParams[], closed: !!options.closed, status: 'received', message: '' }
  const visible = (net: number | null) => info.show_prices ? net : null
  const gross = (net: number) => info.kleinunternehmer ? net : Math.round(net * 1.19)
  const price = (net: number | null, days: number, quantity = 1) => visible(net) === null ? null : { net: (net! + state.surcharge) * days * quantity, gross: gross((net! + state.surcharge) * days * quantity) }
  const daysOf = (start: string, end: string) => start.length > 10 || end.length > 10 ? Math.ceil((Date.parse(end) - Date.parse(start)) / 86_400_000) : Math.round((Date.parse(end) - Date.parse(start)) / 86_400_000) + 1
  const card = (item: Article, days: number) => ({ kind: item.kind, id: item.id, name: item.name, description: item.description.split('\n')[0], category_id: item.category, photo_id: item.photos[0] ?? null, available: days ? item.free > 0 : null, price: days ? price(item.net, days) : null })
  const quote = (body: Row) => {
    const days = daysOf(String(body.start), String(body.end))
    const lines = (body.lines as { kind: string; id: string; quantity: number }[]).map(line => {
      const item = ARTICLES.find(entry => entry.id === line.id && entry.kind === line.kind)
      return item ? { ...line, found: true, name: item.name, unit: item.kind === 'set' ? 'Set' : 'Stück', available: Math.min(item.free, line.quantity), price: price(item.net, days, line.quantity), included: item.included }
        : { ...line, found: false, name: '', unit: '', available: 0, price: null, included: [] }
    })
    // Geliefert wird nur in Postleitzahlen mit 5 am Anfang, 42 km für 57,80 € netto.
    const place = body.delivery as { zip: string } | undefined, bring = place && info.show_prices && place.zip.startsWith('5') ? 5780 : null
    if (place) state.places.push(body.delivery as Row)
    const goods = lines.reduce((sum, line) => sum + (line.price?.net ?? 0), 0), net = goods + (bring ?? 0), priced = lines.filter(line => line.price)
    const delivery = place ? { price: bring === null ? null : { net: bring, gross: gross(net) - gross(goods) }, km: bring === null ? null : 42 } : null
    return { days, lines, delivery, total: priced.length ? { net, vat: gross(net) - net, gross: gross(net) } : null, complete: priced.length === lines.length, available: lines.every(line => line.found && line.available >= line.quantity) }
  }
  const status = () => {
    const [body] = state.orders, cart = quote({ ...body, ...(body.fulfilment === 'delivery' && (info.delivery_cost as Row).mode !== 'request' ? { delivery: { zip: body.delivery_zip } } : {}) })
    return {
      number: 'WS-2027-0001', status: state.status, mode: info.mode, created_at: '2027-01-01T10:00:00Z', starts_at: '2027-05-06T22:00:00Z', ends_at: '2027-05-08T22:00:00Z', fulfilment: body.fulfilment, lines: cart.lines, prices_shown: info.show_prices,
      kleinunternehmer: info.kleinunternehmer, vat_rate: info.vat_rate, total: cart.total, complete: cart.complete, delivery: cart.delivery, message: state.message, can_withdraw: state.status === 'received',
    }
  }
  let tries = 0
  await mockApi(page, async (request, url, route) => {
    const path = url.pathname.replace('/api/v1/public/shop', '')
    if (url.pathname === '/api/v1/auth/branding/company') return { data: { ...company, slug: 'muster', country: 'DE' } }
    if (path === url.pathname) return undefined
    state.headers.push(request.headers())
    if (state.closed) return { status: 404, error: { code: 'NOT_FOUND', message: 'Nicht gefunden' } }
    const body = (request.postDataJSON() ?? {}) as Row, days = url.searchParams.get('start') ? daysOf(url.searchParams.get('start')!, url.searchParams.get('end')!) : 0
    if (path === '/') return { data: info }
    if (path === '/categories') return { data: CATEGORIES }
    if (path === '/items') {
      state.searches.push(url.searchParams)
      const wanted = url.searchParams.get('category_id'), text = (url.searchParams.get('search') ?? '').toLowerCase()
      const found = ARTICLES.filter(item => item.name.toLowerCase().includes(text) && (!wanted || item.category === wanted || CATEGORIES.find(entry => entry.id === item.category)?.parent_id === wanted))
      return { data: found.map(item => card(item, days)), meta: { page: 1, per_page: 24, total: found.length } }
    }
    const [, id] = /^\/items\/[a-z]+\/(.+)$/.exec(path) ?? []
    if (id) {
      const item = ARTICLES.find(entry => entry.id === id)
      if (!item) return { status: 404, error: { code: 'NOT_FOUND', message: 'Nicht gefunden' } }
      return { data: { kind: item.kind, id, name: item.name, description: item.description, category_id: item.category, photo_ids: item.photos, included: item.included, suggestions: id === movingHead ? [{ ...card(ARTICLES[1], 0), quantity: 1 }] : [] } }
    }
    if (path.startsWith('/photos/')) { if (options.photo) await route.fulfill({ body: options.photo, contentType: 'image/png' }); else await route.fulfill({ status: 404 }); return 'handled' }
    if (path === '/quote') return { data: quote(body) }
    if (path === '/orders') {
      state.orders.push(body)
      const special = options.order?.(body, ++tries)
      if (special === 'abort') { await route.abort('connectionreset'); return 'handled' }
      if (special) { const { status, ...error } = special; await route.fulfill({ status, json: { data: null, error } }); return 'handled' }
      return { status: 201, data: { number: 'WS-2027-0001', token: TOKEN } }
    }
    if (path.startsWith('/order')) {
      if (request.headers()['x-order-token'] !== TOKEN || !state.orders.length) return { status: 404, error: { code: 'NOT_FOUND', message: 'Nicht gefunden' } }
      if (path === '/order/cancel') state.status = 'cancelled'
      return { data: status() }
    }
    return undefined
  })
  return { state, quote }
}

export async function choosePeriod(page: Page, start = '2027-05-07', end = '2027-05-08') {
  await page.getByLabel('Von', { exact: true }).fill(start)
  await page.getByLabel('Bis', { exact: true }).fill(end)
}

export async function fillContact(page: Page) {
  for (const [label, value] of [['Vor- und Nachname', 'Erika Muster'], ['E-Mail-Adresse', 'erika@example.test'], ['Telefon', '0170 1234567'], ['Straße und Hausnummer', 'Festplatz 2'], ['Postleitzahl', '54321'], ['Ort', 'Festdorf']]) await page.getByLabel(label, { exact: true }).fill(value)
}
