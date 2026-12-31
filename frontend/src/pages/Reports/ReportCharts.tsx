import { Bar, BarChart, CartesianGrid, Legend, Line, LineChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { formatMoney } from '../../services/finance'
import { displayCalendarDate } from '../../services/projectReads'
import type { KpiSnapshot } from '../../types/reporting'
import { dateWords } from '../../i18n/runtime'

const tooltip = { background: 'var(--color-bg-secondary)', border: '1px solid var(--color-border)', borderRadius: 8, color: 'var(--color-text-primary)' }
const axis = { stroke: 'var(--color-text-secondary)', fontSize: 12, tickLine: false }
const euro = (value: number) => `${Math.round(value / 100).toLocaleString('de-DE')} €`

export interface MonthRow { month: string; invoiced: number; received: number; spent: number }
export const monthLabel = (month: string) => new Date(`${month}-01T12:00:00`).toLocaleDateString(dateWords(), { month: 'short', year: '2-digit' })

export function MoneyChart({ rows }: { rows: MonthRow[] }) {
  return (
    <div className="finance-chart" role="img" aria-label="Berechnet, eingegangen und ausgegeben je Monat; die Werte stehen in der Tabelle darunter">
      <ResponsiveContainer width="100%" height="100%">
        <BarChart data={rows} margin={{ top: 8, right: 8, left: 8, bottom: 0 }}>
          <CartesianGrid stroke="var(--color-border)" vertical={false} />
          <XAxis dataKey="month" tickFormatter={monthLabel} {...axis} />
          <YAxis tickFormatter={euro} width={90} {...axis} />
          <Tooltip contentStyle={tooltip} cursor={{ fill: 'var(--color-border)', opacity: 0.3 }} labelFormatter={label => monthLabel(String(label))} formatter={value => formatMoney(Number(value))} />
          <Legend formatter={label => <span style={{ color: 'var(--color-text-secondary)' }}>{label}</span>} />
          <Bar dataKey="invoiced" name="Berechnet (brutto)" fill="var(--color-primary)" radius={[3, 3, 0, 0]} />
          <Bar dataKey="received" name="Eingegangen" fill="var(--color-success)" radius={[3, 3, 0, 0]} />
          <Bar dataKey="spent" name="Ausgegeben (brutto)" fill="var(--color-warning)" radius={[3, 3, 0, 0]} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  )
}

export function UtilizationChart({ snapshots }: { snapshots: KpiSnapshot[] }) {
  return (
    <div className="finance-chart" role="img" aria-label="Verlauf der Equipment-Auslastung in Prozent">
      <ResponsiveContainer width="100%" height="100%">
        <LineChart data={snapshots} margin={{ top: 8, right: 8, left: 8, bottom: 0 }}>
          <CartesianGrid stroke="var(--color-border)" vertical={false} />
          <XAxis dataKey="snapshot_date" tickFormatter={displayCalendarDate} {...axis} />
          <YAxis domain={[0, 100]} unit=" %" width={60} {...axis} />
          <Tooltip contentStyle={tooltip} labelFormatter={label => displayCalendarDate(String(label))} formatter={value => `${Number(value).toLocaleString('de-DE')} %`} />
          <Line type="monotone" dataKey="utilization_pct" name="Auslastung" stroke="var(--color-primary)" strokeWidth={2} dot={{ r: 3 }} />
        </LineChart>
      </ResponsiveContainer>
    </div>
  )
}
