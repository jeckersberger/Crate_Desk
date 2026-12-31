import { moneyInput, parseMoney, parsePercent, percentInput } from '../../services/finance'
import type { DurationTier, PriceRule, PriceRuleInput, QuantityTier, TierKind } from '../../services/priceRules'
import type { PickerItem } from '../../components/SearchPicker/SearchPicker'

// Eingaben der Preisseiten als Text; erst beim Lesen entstehen Cent und Zehntausendstel.

export interface TierDraft { key: string; from: string; kind: TierKind; value: string; extra: string }
export interface QuantityDraft { key: string; from: string; discount: string }
export type DurationMode = 'plain' | 'company' | 'tiers'
export interface RuleDraft {
  target: 'category' | 'equipment'
  category: string
  equipment: PickerItem | null
  day: string
  week: string
  mode: DurationMode
  tiers: TierDraft[]
  quantities: QuantityDraft[]
  season: boolean
  seasonStart: string
  seasonEnd: string
  adjust: 'plus' | 'minus'
  percent: string
  active: boolean
}

/** Faktoren haben höchstens vier Nachkommastellen: "1,5" ist 15000. */
export function parseFactor(input: string): number | null {
  const value = input.trim().replace(',', '.')
  return /^\d{1,4}(\.\d{1,4})?$/.test(value) ? Math.round(Number(value) * 10_000) : null
}
export const factorInput = (value: number) => (value / 10_000).toLocaleString('de-DE', { minimumFractionDigits: 1, maximumFractionDigits: 4, useGrouping: false })

const tierInput = (kind: TierKind, value: number) => kind === 'factor' ? factorInput(value) : moneyInput(value)
export const emptyTier = (kind: TierKind = 'factor'): TierDraft => ({ key: crypto.randomUUID(), from: '', kind, value: '', extra: '' })
export const tierDraft = (tier: DurationTier): TierDraft => ({ key: crypto.randomUUID(), from: String(tier.from_days), kind: tier.kind, value: tierInput(tier.kind, tier.value), extra: tier.extra_per_day ? tierInput(tier.kind, tier.extra_per_day) : '' })
export const emptyQuantity = (): QuantityDraft => ({ key: crypto.randomUUID(), from: '', discount: '' })

const whole = (input: string, max: number) => { const value = /^\d{1,6}$/.test(input.trim()) ? Number(input) : 0; return value >= 1 && value <= max ? value : null }

export function readTiers(tiers: TierDraft[]): DurationTier[] {
  const seen = new Set<number>()
  return tiers.map((tier, index) => {
    const row = `Zeile ${index + 1}: `
    const from_days = whole(tier.from, 3660)
    if (from_days === null) throw new Error(`${row}Bitte angeben, ab wie vielen Tagen sie gilt (1 bis 3660).`)
    if (seen.has(from_days)) throw new Error(`${row}Ab ${from_days} ${from_days === 1 ? 'Tag' : 'Tagen'} ist schon eingetragen.`)
    seen.add(from_days)
    const parse = tier.kind === 'factor' ? parseFactor : parseMoney
    const value = parse(tier.value), extra = tier.kind === 'day_price' || !tier.extra.trim() ? 0 : parse(tier.extra)
    if (value === null || value < 0 || tier.kind === 'factor' && value === 0) throw new Error(`${row}${tier.kind === 'factor' ? 'Bitte einen Faktor wie 1,5 eingeben.' : 'Bitte einen gültigen Betrag eingeben.'}`)
    if (extra === null || extra < 0) throw new Error(`${row}Bitte „Je weiterer Tag“ prüfen oder leer lassen.`)
    return { from_days, kind: tier.kind, value, extra_per_day: extra }
  }).sort((a, b) => a.from_days - b.from_days)
}

function readQuantities(tiers: QuantityDraft[]): QuantityTier[] {
  const seen = new Set<number>()
  return tiers.map((tier, index) => {
    const from_quantity = whole(tier.from, 100_000), discount_bp = tier.discount.trim() ? parsePercent(tier.discount) : null
    if (from_quantity === null || !discount_bp) throw new Error(`Mengenrabatt ${index + 1}: Bitte Stückzahl und Rabatt in Prozent eingeben.`)
    if (seen.has(from_quantity)) throw new Error(`Mengenrabatt ${index + 1}: Ab ${from_quantity} Stück ist schon eingetragen.`)
    seen.add(from_quantity)
    return { from_quantity, discount_bp }
  }).sort((a, b) => a.from_quantity - b.from_quantity)
}

export const emptyRule = (equipment: PickerItem | null = null): RuleDraft => ({
  target: equipment ? 'equipment' : 'category', category: '', equipment, day: '', week: '', mode: 'plain', tiers: [], quantities: [],
  season: false, seasonStart: '', seasonEnd: '', adjust: 'plus', percent: '', active: true,
})

export function ruleDraft(rule: PriceRule): RuleDraft {
  return {
    target: rule.equipment_id ? 'equipment' : 'category', category: rule.category_id ?? '', equipment: rule.equipment_id ? { id: rule.equipment_id, name: rule.target_name } : null,
    day: rule.base_price_day ? moneyInput(rule.base_price_day) : '', week: rule.base_price_week ? moneyInput(rule.base_price_week) : '',
    mode: rule.use_company_factors ? 'company' : rule.tiers.length ? 'tiers' : 'plain', tiers: rule.tiers.map(tierDraft),
    quantities: rule.quantity_tiers.map(tier => ({ key: crypto.randomUUID(), from: String(tier.from_quantity), discount: percentInput(tier.discount_bp) })),
    season: !!rule.season_start, seasonStart: rule.season_start ?? '', seasonEnd: rule.season_end ?? '',
    adjust: rule.season_adjust_bp < 0 ? 'minus' : 'plus', percent: rule.season_adjust_bp ? percentInput(Math.abs(rule.season_adjust_bp)) : '', active: rule.is_active,
  }
}

function readPrice(input: string, name: string): number {
  const value = input.trim() ? parseMoney(input) : 0
  if (value === null || value < 0) throw new Error(`Bitte einen gültigen ${name} eingeben oder das Feld leer lassen.`)
  return value
}

function readSeason(draft: RuleDraft): Pick<PriceRuleInput, 'season_start' | 'season_end' | 'season_adjust_bp'> {
  if (!draft.season) return { season_start: null, season_end: null, season_adjust_bp: 0 }
  if (!draft.seasonStart || !draft.seasonEnd) throw new Error('Bitte Beginn und Ende der Saison angeben.')
  // Zuschläge dürfen über 100 % liegen, deshalb nicht parsePercent.
  const percent = parseMoney(draft.percent.replace('%', ''))
  if (percent === null || percent <= 0 || percent > (draft.adjust === 'minus' ? 10_000 : 100_000)) throw new Error('Bitte den Saisonzuschlag oder -nachlass in Prozent eingeben.')
  return { season_start: draft.seasonStart, season_end: draft.seasonEnd, season_adjust_bp: draft.adjust === 'minus' ? -percent : percent }
}

/** Liest nur die Preise; für das Beispiel muss noch kein Gerät gewählt sein. */
export function readPrices(draft: RuleDraft): PriceRuleInput {
  if (draft.mode === 'tiers' && draft.tiers.length === 0) throw new Error('Bitte mindestens eine Staffel eintragen oder eine andere Berechnung wählen.')
  return {
    equipment_id: null, category_id: null, base_price_day: readPrice(draft.day, 'Tagespreis'), base_price_week: readPrice(draft.week, 'Wochenpreis') || null,
    use_company_factors: draft.mode === 'company', tiers: draft.mode === 'tiers' ? readTiers(draft.tiers) : [], quantity_tiers: readQuantities(draft.quantities),
    ...readSeason(draft), is_active: draft.active,
  }
}

export function readRule(draft: RuleDraft): PriceRuleInput {
  const equipment_id = draft.target === 'equipment' ? draft.equipment?.id : null, category_id = draft.target === 'category' ? draft.category : null
  if (!equipment_id && !category_id) throw new Error(draft.target === 'equipment' ? 'Bitte ein Gerät auswählen.' : 'Bitte eine Kategorie auswählen.')
  return { ...readPrices(draft), equipment_id: equipment_id || null, category_id: category_id || null }
}
