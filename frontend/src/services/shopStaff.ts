import { api } from './api'
import { fetchPage } from './finance'
import { wireReader, wireRequest } from './moduleWire'
import { DELIVERY_MODES, FULFILMENTS, parseContent, parseShopRef, SHOP_MODES, shopFailure, type DeliveryMode, type Fulfilment, type ShopContent, type ShopMode, type ShopRef } from './shop'

// Webshop aus Sicht der Firma: Bestellungen, Angebot im Shop und Einstellungen.

export const shopStaffKey = ['webshop'] as const
const what = 'Webshop', ORDERS = '/api/v1/shop/orders', SETTINGS = '/api/v1/shop/settings', OFFER = '/api/v1/equipment-shop'

/** Nettopreise in Cent. Alle Werte bleiben erhalten, auch wenn gerade eine andere Art gilt. */
export interface DeliveryPricing {
  mode: DeliveryMode; flat_net: number; zones: { prefixes: string[]; net: number }[]; base_net: number; per_km_net: number; max_km: number; free_from_net: number
}
export interface ShopSettings {
  enabled: boolean; mode: ShopMode; show_prices: boolean; pickup: boolean; delivery: boolean; greeting: string; terms: string
  lead_hours: number; max_days: number; retention_days: number; delivery_pricing: DeliveryPricing
}
/** Obstacle nennt, was dem Einschalten noch im Weg steht. */
export interface ShopSetup extends ShopSettings { obstacle: string }

export const ORDER_STATES = { open: 'Neu', quoted: 'Angebot erstellt', confirming: 'Bestätigung unvollständig', confirmed: 'Bestätigt', rejected: 'Abgelehnt', cancelled: 'Storniert' } as const
export type OrderState = keyof typeof ORDER_STATES
export interface ShopOrder {
  id: string; number: string; status: OrderState; mode: ShopMode; name: string; company: string; email: string; phone: string
  street: string; zip: string; city: string; country: string; fulfilment: Fulfilment; delivery_street: string; delivery_zip: string; delivery_city: string; remark: string
  starts_at: string; ends_at: string; days: number; prices_shown: boolean; kleinunternehmer: boolean; vat_rate: number; total_net: number; total_vat: number; total_gross: number; delivery_net: number | null; delivery_km: number | null
  terms_text: string; terms_accepted_at: string | null; message: string; internal_note: string
  customer_id: string | null; quote_id: string | null; quote_number: string; project_id: string | null; created_at: string; closed_at: string | null; anonymized_at: string | null
}
export interface ShopOrderItem extends ShopRef { quantity: number; name: string; unit: string; unit_price_net: number | null; included: ShopContent[] }
export interface StockLine { quantity: number; available: number; missing: ShopContent[]; gone: boolean }
export interface CustomerMatch { id: string; company_name: string; customer_number: string; zip: string; city: string }
export interface ShopOrderDetail extends ShopOrder { items: ShopOrderItem[]; stock: StockLine[]; stock_error: string; matches: CustomerMatch[] }
export interface Shortage { name: string; missing: number; message: string }
export interface AcceptRequest { action: 'quote' | 'confirm'; customer_id?: string; new_customer?: boolean; allow_shortage?: boolean; message: string }

export const OFFER_KINDS = { type: 'Gerätetyp', device: 'Gerät', set: 'Set' } as const
export interface OfferItem extends ShopRef { name: string; description: string; category: string; visible: boolean; photo_type_ids: string[]; day_price_net: number | null }
export interface OfferFilter { search: string; kind: string; visible: string; page: number }

function parsePricing(raw: unknown): DeliveryPricing {
  const r = wireReader(raw, what)
  return {
    mode: r.oneOf('mode', DELIVERY_MODES), flat_net: r.number('flat_net'), base_net: r.number('base_net'), per_km_net: r.number('per_km_net'), max_km: r.number('max_km'), free_from_net: r.number('free_from_net'),
    zones: r.list('zones', item => { const zone = wireReader(item, what); return { prefixes: zone.list('prefixes', String), net: zone.number('net') } }),
  }
}

function parseSetup(raw: unknown): ShopSetup {
  const r = wireReader(raw, what)
  return {
    enabled: r.flag('enabled'), mode: r.oneOf('mode', SHOP_MODES), show_prices: r.flag('show_prices'), pickup: r.flag('pickup'), delivery: r.flag('delivery'), greeting: r.text('greeting'), terms: r.text('terms'),
    lead_hours: r.number('lead_hours'), max_days: r.number('max_days'), retention_days: r.number('retention_days'), obstacle: r.text('obstacle'),
    delivery_pricing: parsePricing((raw as Record<string, unknown>).delivery_pricing),
  }
}

function parseOrder(raw: unknown): ShopOrder {
  const r = wireReader(raw, 'Bestellung')
  return {
    id: r.id('id'), number: r.text('number'), status: r.oneOf('status', ORDER_STATES), mode: r.oneOf('mode', SHOP_MODES), name: r.text('name'), company: r.text('company'), email: r.text('email'), phone: r.text('phone'),
    street: r.text('street'), zip: r.text('zip'), city: r.text('city'), country: r.text('country'), fulfilment: r.oneOf('fulfilment', FULFILMENTS),
    delivery_street: r.text('delivery_street'), delivery_zip: r.text('delivery_zip'), delivery_city: r.text('delivery_city'), remark: r.text('remark'),
    starts_at: r.time('starts_at'), ends_at: r.time('ends_at'), days: r.number('days'), prices_shown: r.flag('prices_shown'), kleinunternehmer: r.flag('kleinunternehmer'), vat_rate: r.number('vat_rate'),
    total_net: r.number('total_net'), total_vat: r.number('total_vat'), total_gross: r.number('total_gross'), delivery_net: r.optional('delivery_net', r.number), delivery_km: r.optional('delivery_km', r.number), terms_text: r.optional('terms_text', r.text) ?? '', terms_accepted_at: r.optional('terms_accepted_at', r.time),
    message: r.text('message'), internal_note: r.text('internal_note'), customer_id: r.optional('customer_id', r.id), quote_id: r.optional('quote_id', r.id), quote_number: r.text('quote_number'), project_id: r.optional('project_id', r.id),
    created_at: r.time('created_at'), closed_at: r.optional('closed_at', r.time), anonymized_at: r.optional('anonymized_at', r.time),
  }
}

function parseDetail(raw: unknown): ShopOrderDetail {
  const r = wireReader(raw, 'Bestellung')
  return {
    ...parseOrder(raw), stock_error: r.text('stock_error'),
    items: r.list('items', item => { const i = wireReader(item, what); return { ...parseShopRef(item), quantity: i.number('quantity'), name: i.text('name'), unit: i.text('unit'), unit_price_net: i.optional('unit_price_net', i.number), included: i.list('included', parseContent) } }),
    stock: r.list('stock', item => { const s = wireReader(item, what); return { quantity: s.number('quantity'), available: s.number('available'), missing: s.list('missing', parseContent), gone: s.flag('gone') } }),
    matches: r.list('matches', item => { const m = wireReader(item, what); return { id: m.id('id'), company_name: m.text('company_name'), customer_number: m.text('customer_number'), zip: m.text('zip'), city: m.text('city') } }),
  }
}
const parseShortage = (raw: unknown): Shortage => { const r = wireReader(raw, what); return { name: r.text('name'), missing: r.number('missing'), message: r.optional('message', r.text) ?? '' } }

function parseOffer(raw: unknown): OfferItem {
  const r = wireReader(raw, what)
  return { ...parseShopRef(raw), name: r.text('name'), description: r.text('description'), category: r.text('category'), visible: r.flag('visible'), photo_type_ids: r.list('photo_type_ids', String), day_price_net: r.optional('day_price_net', r.number) }
}

export const OFFER_PAGE = 50
export const shopStaffApi = {
  settings: () => wireRequest('get', SETTINGS, parseSetup),
  saveSettings: ({ enabled, mode, show_prices, pickup, delivery, greeting, terms, lead_hours, max_days, retention_days, delivery_pricing }: ShopSettings) =>
    wireRequest('put', SETTINGS, parseSetup, { enabled, mode, show_prices, pickup, delivery, greeting, terms, lead_hours, max_days, retention_days, delivery_pricing }),
  orders: (status: string, page: number, perPage: number) => fetchPage(ORDERS, { page, per_page: perPage, ...(status ? { status } : {}) }, 'Bestellungen', parseOrder),
  order: (id: string) => wireRequest('get', `${ORDERS}/${id}`, parseDetail),
  saveNote: async (id: string, note: string) => { await api.put(`${ORDERS}/${id}/note`, { note }) },
  reject: (id: string, message: string) => wireRequest('post', `${ORDERS}/${id}/reject`, parseDetail, { message }),
  // Ein Projekt mit vielen Positionen braucht Zeit; der Dienst rechnet höchstens gut zwei Minuten.
  accept: async (id: string, request: AcceptRequest) => {
    const { data } = await api.post<unknown>(`${ORDERS}/${id}/accept`, request, { timeout: 150_000 }), r = wireReader(data, 'Bestellung')
    return { order: parseDetail((data as { order: unknown }).order), shortages: r.list('shortages', parseShortage) }
  },
  offer: ({ search, kind, visible, page }: OfferFilter) => fetchPage(OFFER, { page, per_page: OFFER_PAGE, ...(search ? { search } : {}), ...(kind ? { kind } : {}), ...(visible ? { visible } : {}) }, 'Was steht im Shop', parseOffer),
  changeOffer: async (items: ShopRef[], change: { visible?: boolean; description?: string }) => { await api.post(`${OFFER}/changes`, { items: items.map(({ kind, id }) => ({ kind, id })), ...change }) },
  /** Zahl der freigegebenen Fotos je Gerät und Gerätetyp. */
  async photoCounts(items: OfferItem[]): Promise<Map<string, number>> {
    const equipment = items.filter(item => item.kind === 'device').map(item => item.id), types = [...new Set(items.flatMap(item => item.photo_type_ids))]
    const found = new Map<string, number>()
    // Der Dienst nimmt höchstens hundert Kennungen je Anfrage.
    for (let start = 0; start < Math.max(equipment.length, types.length); start += 100) {
      const { data } = await api.get<unknown>('/api/v1/photos/shop', { params: { equipment: equipment.slice(start, start + 100).join(',') || undefined, types: types.slice(start, start + 100).join(',') || undefined } })
      if (!Array.isArray(data)) throw new Error('Die Fotos konnten nicht gelesen werden.')
      for (const row of data) { const id = wireReader(row, 'Fotos').id('reference_id'); found.set(id, (found.get(id) ?? 0) + 1) }
    }
    return new Map(items.map(item => [item.id, [item.kind === 'device' ? item.id : '', ...item.photo_type_ids].reduce((sum, id) => sum + (found.get(id) ?? 0), 0)]))
  },
}

/** Was beim Bestätigen fehlt; null, wenn es ein anderer Fehler ist. */
export function shortageOf(error: unknown): Shortage[] | null {
  const { code, details } = shopFailure(error)
  return code === 'SHOP_SHORTAGE' && Array.isArray(details) ? details.map(parseShortage) : null
}
