import axios from 'axios'
import { object, uuid } from './equipmentWire'
import { wireError, wireReader, type WirePage } from './moduleWire'

// Der öffentliche Webshop. Hier ist niemand angemeldet, deshalb ein eigener Weg zum
// Server: Ein Fehler darf nie zur Anmeldeseite führen, und keine Sitzung wird mitgeschickt.

const BASE = `${import.meta.env.VITE_API_BASE_URL || ''}/api/v1/public/shop`
const transport = axios.create({ baseURL: BASE, timeout: 45_000, headers: { 'Content-Type': 'application/json' } })
const what = 'Der Shop'

export const SHOP_KINDS = { device: '', type: '', set: '' } as const
export type ShopKind = keyof typeof SHOP_KINDS
export interface ShopRef { kind: ShopKind; id: string }
export interface ShopLine extends ShopRef { quantity: number }
export interface ShopPrice { net: number; gross: number }
export interface ShopTotal extends ShopPrice { vat: number }
export interface ShopContent { name: string; unit: string; quantity: number }

export const SHOP_MODES = { request: 'Anfrage', order: 'Bestellung' } as const
export type ShopMode = keyof typeof SHOP_MODES
export const FULFILMENTS = { pickup: 'Abholung', delivery: 'Lieferung' } as const
export type Fulfilment = keyof typeof FULFILMENTS

/** Wie die Lieferung berechnet wird; auf Anfrage heißt, dass die Firma den Preis nennt. */
export const DELIVERY_MODES = { request: 'Auf Anfrage', flat: 'Pauschale', zones: 'Nach Postleitzahl', distance: 'Nach Entfernung' } as const
export type DeliveryMode = keyof typeof DELIVERY_MODES
/** Endpreise; null, wenn es so etwas nicht gibt. */
export interface DeliveryTerms { mode: DeliveryMode; flat: number | null; free_from: number | null }
export interface DeliveryCost { price: ShopPrice | null; km: number | null }
/** Mehr als Ort und Postleitzahl braucht der Preis nicht. */
export interface DeliveryPlace { zip: string; city: string; country: string }

export interface ShopTax { kleinunternehmer: boolean; vat_rate: number }
export interface ShopInfo extends ShopTax {
  company: Record<'name' | 'email' | 'phone' | 'street' | 'zip' | 'city', string>
  mode: ShopMode; show_prices: boolean; pickup: boolean; delivery: boolean; delivery_cost: DeliveryTerms
  greeting: string; terms: string; terms_version: string; max_days: number; earliest_day: string
}
export interface ShopCategory { id: string; name: string; parent_id: string | null }
export interface ShopCard extends ShopRef { name: string; description: string; photo_id: string | null; available: boolean | null; price: ShopPrice | null }
export interface ShopArticle extends ShopRef { name: string; description: string; photo_ids: string[]; included: ShopContent[]; suggestions: (ShopCard & { quantity: number })[] }
export interface ShopCartLine extends ShopLine { found: boolean; name: string; unit: string; available: number; price: ShopPrice | null; included: ShopContent[] }
export interface ShopCart { days: number; lines: ShopCartLine[]; total: ShopTotal | null; complete: boolean; available: boolean; delivery: DeliveryCost | null }

export interface ShopContact {
  name: string; company: string; email: string; phone: string; street: string; zip: string; city: string; country: string
  fulfilment: Fulfilment; delivery_street: string; delivery_zip: string; delivery_city: string; remark: string
}
export interface ShopOrderBody extends ShopContact {
  operation_id: string; mode: ShopMode; start: string; end: string; lines: ShopLine[]; expected_gross: number | null
  terms_version: string; terms_accepted: boolean; website: string
}
export const SHOP_STATES = { received: 'Eingegangen', confirmed: 'Bestätigt', rejected: 'Abgelehnt', cancelled: 'Zurückgezogen' } as const
export interface ShopStatus extends ShopTax {
  number: string; status: keyof typeof SHOP_STATES; mode: ShopMode; created_at: string; starts_at: string; ends_at: string; fulfilment: Fulfilment
  lines: { name: string; unit: string; quantity: number; included: ShopContent[]; price: ShopPrice | null }[]
  prices_shown: boolean; total: ShopTotal | null; complete: boolean; delivery: DeliveryCost | null; message: string; can_withdraw: boolean
}

type Reader = ReturnType<typeof wireReader>
const nested = <T>(r: Reader, key: string, parse: (raw: unknown) => T) => r.list(key, parse)
const orNull = <T>(raw: unknown, key: string, parse: (value: unknown) => T): T | null => object(raw) && raw[key] != null ? parse(raw[key]) : null

const parsePrice = (raw: unknown): ShopPrice => { const r = wireReader(raw, what); return { net: r.number('net'), gross: r.number('gross') } }
const parseTotal = (raw: unknown): ShopTotal => ({ ...parsePrice(raw), vat: wireReader(raw, what).number('vat') })
export const parseContent = (raw: unknown): ShopContent => { const r = wireReader(raw, what); return { name: r.text('name'), unit: r.text('unit'), quantity: r.number('quantity') } }
export const parseShopRef = (raw: unknown): ShopRef => { const r = wireReader(raw, what); return { kind: r.oneOf('kind', SHOP_KINDS), id: r.id('id') } }
const parseDelivery = (raw: unknown): DeliveryCost => ({ price: orNull(raw, 'price', parsePrice), km: wireReader(raw, what).optional('km', wireReader(raw, what).number) })
const parseTerms = (raw: unknown): DeliveryTerms => { const r = wireReader(raw, what); return { mode: r.oneOf('mode', DELIVERY_MODES), flat: r.optional('flat', r.number), free_from: r.optional('free_from', r.number) } }
const parseTax = (r: Reader): ShopTax => ({ kleinunternehmer: r.flag('kleinunternehmer'), vat_rate: r.number('vat_rate') })

function parseInfo(raw: unknown): ShopInfo {
  const r = wireReader(raw, what), company = wireReader(orNull(raw, 'company', value => value), what)
  return {
    company: { name: company.text('name'), email: company.text('email'), phone: company.text('phone'), street: company.text('street'), zip: company.text('zip'), city: company.text('city') },
    mode: r.oneOf('mode', SHOP_MODES), show_prices: r.flag('show_prices'), pickup: r.flag('pickup'), delivery: r.flag('delivery'), delivery_cost: parseTerms(orNull(raw, 'delivery_cost', value => value)), greeting: r.text('greeting'),
    terms: r.text('terms'), terms_version: r.text('terms_version'), max_days: r.number('max_days'), earliest_day: r.day('earliest_day'), ...parseTax(r),
  }
}

function parseCard(raw: unknown): ShopCard {
  const r = wireReader(raw, what)
  return { ...parseShopRef(raw), name: r.text('name'), description: r.text('description'), photo_id: r.optional('photo_id', r.id), available: r.optional('available', r.flag), price: orNull(raw, 'price', parsePrice) }
}

function parseArticle(raw: unknown): ShopArticle {
  const r = wireReader(raw, what)
  return {
    ...parseShopRef(raw), name: r.text('name'), description: r.text('description'), included: nested(r, 'included', parseContent),
    photo_ids: nested(r, 'photo_ids', id => { if (!uuid(id)) throw new Error('Ein Foto ist nicht lesbar.'); return id as string }),
    suggestions: nested(r, 'suggestions', item => ({ ...parseCard(item), quantity: wireReader(item, what).number('quantity') })),
  }
}

export function parseCart(raw: unknown): ShopCart {
  const r = wireReader(raw, what)
  return {
    days: r.number('days'), total: orNull(raw, 'total', parseTotal), complete: r.flag('complete'), available: r.flag('available'), delivery: orNull(raw, 'delivery', parseDelivery),
    lines: nested(r, 'lines', item => {
      const line = wireReader(item, what)
      return { ...parseShopRef(item), quantity: line.number('quantity'), found: line.flag('found'), name: line.text('name'), unit: line.text('unit'), available: line.number('available'), price: orNull(item, 'price', parsePrice), included: nested(line, 'included', parseContent) }
    }),
  }
}

function parseStatus(raw: unknown): ShopStatus {
  const r = wireReader(raw, what)
  return {
    number: r.text('number'), status: r.oneOf('status', SHOP_STATES), mode: r.oneOf('mode', SHOP_MODES), created_at: r.time('created_at'), starts_at: r.time('starts_at'), ends_at: r.time('ends_at'),
    fulfilment: r.oneOf('fulfilment', FULFILMENTS), prices_shown: r.flag('prices_shown'), total: orNull(raw, 'total', parseTotal), complete: r.flag('complete'), delivery: orNull(raw, 'delivery', parseDelivery), message: r.text('message'), can_withdraw: r.flag('can_withdraw'), ...parseTax(r),
    lines: nested(r, 'lines', item => { const line = wireReader(item, what); return { name: line.text('name'), unit: line.text('unit'), quantity: line.number('quantity'), included: nested(line, 'included', parseContent), price: orNull(item, 'price', parsePrice) } }),
  }
}

const envelope = (body: unknown) => {
  if (!object(body) || !('data' in body)) throw new Error('Der Shop antwortet gerade nicht richtig. Bitte neu laden.')
  return body
}
const get = async <T>(path: string, parse: (raw: unknown) => T, signal?: AbortSignal, headers?: Record<string, string>) => parse(envelope((await transport.get<unknown>(path, { signal, headers })).data).data)
const post = async <T>(path: string, parse: (raw: unknown) => T, body?: object, headers?: Record<string, string>) => parse(envelope((await transport.post<unknown>(path, body, { headers })).data).data)

export const SHOP_PAGE_SIZE = 24
export interface ShopSearch { search: string; category: string; page: number; start: string; end: string }

export const shopApi = {
  info: () => get('/', parseInfo),
  categories: () => get('/categories', raw => {
    if (!Array.isArray(raw)) throw new Error('Die Kategorien konnten nicht gelesen werden.')
    return raw.map((item): ShopCategory => { const r = wireReader(item, what); return { id: r.id('id'), name: r.text('name'), parent_id: r.optional('parent_id', r.id) } })
  }),
  async items({ search, category, page, start, end }: ShopSearch, signal?: AbortSignal): Promise<WirePage<ShopCard>> {
    const params = { search: search || undefined, category_id: category || undefined, page, start: start || undefined, end: end || undefined }
    const body = envelope((await transport.get<unknown>('/items', { params, signal })).data)
    if (!Array.isArray(body.data)) throw new Error('Die Artikel konnten nicht gelesen werden. Bitte neu laden.')
    const total = object(body.meta) && Number.isSafeInteger(body.meta.total) ? Number(body.meta.total) : 0
    return { rows: body.data.map(parseCard), total }
  },
  article: ({ kind, id }: ShopRef) => get(`/items/${encodeURIComponent(kind)}/${encodeURIComponent(id)}`, parseArticle),
  quote: (start: string, end: string, lines: ShopLine[], delivery: DeliveryPlace | null) => post('/quote', parseCart, { start, end, lines: lines.map(({ kind, id, quantity }) => ({ kind, id, quantity })), ...(delivery ? { delivery } : {}) }),
  order: (body: ShopOrderBody) => post('/orders', raw => { const r = wireReader(raw, what); return { number: r.text('number'), token: r.text('token') } }, body),
  // Das Kennwort des Statuslinks steht nur in der Kopfzeile, nie in der Adresse: Adressen landen in Protokollen.
  status: (token: string) => get('/order', parseStatus, undefined, { 'X-Order-Token': token }),
  withdraw: (token: string) => post('/order/cancel', parseStatus, undefined, { 'X-Order-Token': token }),
}

export const shopPhotoUrl = (id: string, size: 'large' | 'thumbnail') => `${BASE}/photos/${id}/${size}`

/** Fehlerkennung und Zusatzangaben der Serverantwort. */
export function shopFailure(error: unknown): { status: number; code: string; details: unknown } {
  const response = axios.isAxiosError(error) ? error.response : undefined
  const body: unknown = response?.data, detail = object(body) && object(body.error) ? body.error : {}
  return { status: response?.status ?? 0, code: typeof detail.code === 'string' ? detail.code : '', details: detail.details }
}

export function shopError(error: unknown): string {
  const { status, code } = shopFailure(error)
  if (status === 429 && code !== 'SHOP_LIMIT') return 'Das waren sehr viele Anfragen in kurzer Zeit. Bitte warten Sie einen Moment und versuchen Sie es dann noch einmal.'
  if (status === 404) return 'Das gibt es hier nicht (mehr).'
  return wireError(error)
}
