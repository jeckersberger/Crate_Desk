import { counted, formatMoney, formatPercent } from '../../services/finance'
import type { DurationTier, PriceRule } from '../../services/priceRules'
import { factorInput } from './priceDraft'

const from = (days: number) => `ab ${days} ${days === 1 ? 'Tag' : 'Tagen'}`
const dayAndMonth = (day: string) => `${day.slice(8, 10)}.${day.slice(5, 7)}.`

function tierText(tier: DurationTier): string {
  if (tier.kind === 'day_price') return `${from(tier.from_days)} ${formatMoney(tier.value)} je Tag`
  const show = tier.kind === 'factor' ? factorInput : formatMoney
  return `${from(tier.from_days)} ${tier.kind === 'factor' ? 'Faktor ' : ''}${show(tier.value)}${tier.extra_per_day ? ` + ${show(tier.extra_per_day)} je weiterer Tag` : ''}`
}

/** Eine Regel in kurzen Sätzen für Tabelle und Geräteseite. */
export function describeRule(rule: PriceRule): string[] {
  const prices = [rule.base_price_day > 0 && `${formatMoney(rule.base_price_day)} je Tag`, rule.base_price_week !== null && `${formatMoney(rule.base_price_week)} je Woche`].filter(Boolean)
  return [
    prices.length ? prices.join(', ') : 'Tages- und Wochenpreis des Geräts',
    ...(rule.use_company_factors ? ['Allgemeine Mietfaktoren'] : []),
    ...(rule.tiers.length ? [`Staffeln: ${rule.tiers.map(tierText).join('; ')}`] : []),
    ...(rule.quantity_tiers.length ? [`Mengenrabatt: ${rule.quantity_tiers.map(tier => `ab ${counted(tier.from_quantity, 'Stück', 'Stück')} ${formatPercent(tier.discount_bp)}`).join('; ')}`] : []),
    ...(rule.season_start && rule.season_end && rule.season_adjust_bp ? [`Saison ${dayAndMonth(rule.season_start)} bis ${dayAndMonth(rule.season_end)}: ${formatPercent(Math.abs(rule.season_adjust_bp))} ${rule.season_adjust_bp < 0 ? 'Nachlass' : 'Zuschlag'}`] : []),
  ]
}
