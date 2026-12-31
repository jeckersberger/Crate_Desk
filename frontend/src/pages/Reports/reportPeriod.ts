import { useSearchParams } from 'react-router-dom'
import { today } from '../../services/finance'

export const PERIODS = [['year', 'Dieses Jahr'], ['quarter', 'Dieses Quartal'], ['month', 'Dieser Monat'], ['last-year', 'Letztes Jahr'], ['custom', 'Eigener Zeitraum']] as const
export type Period = typeof PERIODS[number][0]
export interface Range { from: string; to: string }

function periodRange(period: Period): Range {
  const day = today(), year = Number(day.slice(0, 4)), month = Number(day.slice(5, 7))
  if (period === 'last-year') return { from: `${year - 1}-01-01`, to: `${year - 1}-12-31` }
  if (period === 'quarter') return { from: `${year}-${String(Math.floor((month - 1) / 3) * 3 + 1).padStart(2, '0')}-01`, to: day }
  return { from: period === 'month' ? `${day.slice(0, 7)}-01` : `${year}-01-01`, to: day }
}

/** Der Zeitraum steht in der Adresse und bleibt beim Wechsel der Auswertung erhalten. */
export function useReportPeriod() {
  const [params, setParams] = useSearchParams()
  const period = PERIODS.find(([key]) => key === params.get('period'))?.[0] ?? 'year'
  const preset = periodRange(period)
  const range = period === 'custom' ? { from: params.get('from') || preset.from, to: params.get('to') || preset.to } : preset
  const change = (next: Period, custom: Range = range) => {
    const target = new URLSearchParams(params)
    target.set('period', next)
    for (const key of ['from', 'to'] as const) if (next === 'custom') target.set(key, custom[key]); else target.delete(key)
    setParams(target, { replace: true })
  }
  return { period, range, valid: range.from <= range.to, change }
}
