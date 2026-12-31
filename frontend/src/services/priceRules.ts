import { api } from './api'
import { wireList, wireReader, wireRequest } from './moduleWire'
import { parseRentalPrice, RENTAL_PRICES } from './rentalPrices'

export const TIER_KINDS = { day_price: 'Preis je Tag', total: 'Fester Preis', factor: 'Faktor' } as const
export type TierKind = keyof typeof TIER_KINDS
/** Gilt ab einer Mietdauer; Werte in Cent, bei Faktoren Zehntausendstel (10000 = 1,0). */
export interface DurationTier { from_days: number; kind: TierKind; value: number; extra_per_day: number }
export interface QuantityTier { from_quantity: number; discount_bp: number }

export interface PriceRuleInput {
  equipment_id: string | null
  category_id: string | null
  /** 0: Tages- und Wochenpreis des Geräts. */
  base_price_day: number
  base_price_week: number | null
  use_company_factors: boolean
  tiers: DurationTier[]
  quantity_tiers: QuantityTier[]
  season_start: string | null
  season_end: string | null
  /** Zuschlag in Hundertstel Prozent, negativ: Nachlass. */
  season_adjust_bp: number
  is_active: boolean
}
export interface PriceRule extends PriceRuleInput { id: string; target_name: string }

function parseTier(raw: unknown): DurationTier {
  const read = wireReader(raw, 'Mietstaffel')
  return { from_days: read.number('from_days'), kind: read.oneOf('kind', TIER_KINDS), value: read.number('value'), extra_per_day: read.optional('extra_per_day', read.number) ?? 0 }
}

function parseRule(raw: unknown): PriceRule {
  const read = wireReader(raw, 'Preisregel')
  // Die Saison kommt als Zeitpunkt, gemeint ist nur der Tag.
  const day = (key: string) => read.optional(key, read.text)?.slice(0, 10) ?? null
  return {
    id: read.id('id'), target_name: read.text('target_name'), equipment_id: read.optional('equipment_id', read.id), category_id: read.optional('category_id', read.id),
    base_price_day: read.number('base_price_day'), base_price_week: read.optional('base_price_week', read.number), use_company_factors: read.flag('use_company_factors'),
    tiers: read.list('tiers', parseTier),
    quantity_tiers: read.list('quantity_tiers', row => { const tier = wireReader(row, 'Mengenrabatt'); return { from_quantity: tier.number('from_quantity'), discount_bp: tier.number('discount_bp') } }),
    season_start: day('season_start'), season_end: day('season_end'), season_adjust_bp: read.number('season_adjust_bp'), is_active: read.flag('is_active'),
  }
}

/** Wie Miettage gezählt werden; gilt für Vorschau, Angebote und Rechnungen. */
export const BILLING_DAYS = { calendar: 'Kalendertage', hours24: '24-Stunden-Miettag' } as const
export type BillingDay = keyof typeof BILLING_DAYS
const parseBillingDay = (raw: unknown) => wireReader(raw, 'Miettage').oneOf('billing_day', BILLING_DAYS)
const parseFactors = (raw: unknown) => wireReader(raw, 'Mietfaktoren').list('factors', parseTier)

export interface PricePreview {
  rule?: PriceRuleInput
  factors?: DurationTier[]
  day_price: number
  week_price: number
  quantity: number
  start_date: string
  end_date: string
}

export const priceRulesApi = {
  list: () => wireList(RENTAL_PRICES, 'Preisregeln', parseRule),
  forEquipment: (id: string) => wireList(`${RENTAL_PRICES}?equipment_id=${encodeURIComponent(id)}`, 'Preisregeln', parseRule),
  create: (input: PriceRuleInput) => wireRequest('post', RENTAL_PRICES, parseRule, input),
  update: (id: string, input: PriceRuleInput) => wireRequest('put', `${RENTAL_PRICES}/${id}`, parseRule, input),
  remove: async (id: string): Promise<void> => { await api.delete(`${RENTAL_PRICES}/${id}`) },
  factors: () => wireRequest('get', `${RENTAL_PRICES}/factors`, parseFactors),
  saveFactors: (factors: DurationTier[]) => wireRequest('put', `${RENTAL_PRICES}/factors`, parseFactors, { factors }),
  billingDay: () => wireRequest('get', `${RENTAL_PRICES}/settings`, parseBillingDay),
  saveBillingDay: (mode: BillingDay) => wireRequest('put', `${RENTAL_PRICES}/settings`, parseBillingDay, { billing_day: mode }),
  /** Rechnet mit noch nicht gespeicherten Angaben. */
  preview: (input: PricePreview) => wireRequest('post', `${RENTAL_PRICES}/preview`, parseRentalPrice, input),
}
