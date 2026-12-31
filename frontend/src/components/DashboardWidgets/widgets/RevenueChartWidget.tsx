import { useQuery } from '@tanstack/react-query'
import { formatMoney } from '../../../services/finance'
import { invoicesApi } from '../../../services/invoices'
import { localCalendarDate } from '../../../services/projectReads'
import { WidgetData } from '../WidgetData'
import { dateWords } from '../../../i18n/runtime'

const MONTHS = 6
const monthName = new Intl.DateTimeFormat(dateWords(), { month: 'short' })

async function loadRevenue() {
  const now = new Date()
  const starts = Array.from({ length: MONTHS }, (_, index) => new Date(now.getFullYear(), now.getMonth() - MONTHS + 1 + index, 1))
  const end = new Date(now.getFullYear(), now.getMonth() + 1, 0)
  const stats = await invoicesApi.stats({ from: localCalendarDate(starts[0]), to: localCalendarDate(end) })
  const net = new Map(stats.months.map(month => [month.month, month.net]))
  return starts.map(start => ({ month: monthName.format(start), net: net.get(localCalendarDate(start).slice(0, 7)) ?? 0 }))
}

export function RevenueChartWidget() {
  const query = useQuery({ queryKey: ['finance', 'stats', 'overview-months'], queryFn: loadRevenue, staleTime: 10 * 60_000 })
  return (
    <WidgetData query={query} failed="Umsatz konnte nicht geladen werden" empty={months => months.every(month => month.net === 0) && 'In den letzten sechs Monaten wurde nichts berechnet.'}>
      {months => {
        const highest = Math.max(...months.map(month => month.net), 1)
        return (
          <div className="revenue-chart-widget">
            <div className="revenue-chart-widget__summary">
              <div className="revenue-chart-widget__total">
                <span className="revenue-chart-widget__total-value">{formatMoney(months.reduce((sum, month) => sum + month.net, 0))}</span>
                <span className="revenue-chart-widget__total-label">Berechnet, netto (6 Monate)</span>
              </div>
            </div>
            <div className="revenue-chart-widget__bars">
              {months.map(month => (
                <div key={month.month} className="revenue-chart-widget__bar-col">
                  <div className="revenue-chart-widget__bar-wrapper">
                    <div className="revenue-chart-widget__bar" style={{ height: `${Math.max(month.net, 0) / highest * 100}%` }} title={`${month.month}: ${formatMoney(month.net)}`} />
                  </div>
                  <span className="revenue-chart-widget__bar-label">{month.month}</span>
                </div>
              ))}
            </div>
          </div>
        )
      }}
    </WidgetData>
  )
}
