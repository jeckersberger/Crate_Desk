import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import { expenseApi } from '../../services/expense'
import { counted, addDays, formatMoney, moneyInput, today } from '../../services/finance'
import { invoicesApi } from '../../services/invoices'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { reportingApi } from '../../services/reporting'
import { usePermissions } from '../../services/roles'
import { PROJECT_STATUS_LABELS } from '../../types/project'
import { EQUIPMENT_STATUS_LABELS, type KpiSnapshot } from '../../types/reporting'
import { downloadCSV, generateCSV } from '../../utils/csvExport'
import { toast } from '../../utils/toasts'
import { Card, FinancePage, Loaded, showDay, Stats } from '../Invoices/financeViews'
import { PeriodFilter } from './PeriodFilter'
import { useReportPeriod, type Range } from './reportPeriod'
import { CustomerReport, EquipmentReport, OverdueReturnReport, UnbilledReport } from './ReportSections'
import { MoneyChart, monthLabel, UtilizationChart, type MonthRow } from './ReportCharts'
import './Reports.scss'

async function loadMoney(range: Range) {
  const [invoices, expenses] = await Promise.all([invoicesApi.stats(range), expenseApi.summary(range)])
  const rows: MonthRow[] = invoices.months.map(month => ({ month: month.month, invoiced: month.gross, received: month.received, spent: expenses.months.find(row => row.month === month.month)?.gross ?? 0 }))
  return { invoices, expenses, rows }
}

function CountTable<T extends string>({ title, labels, counts }: { title: string; labels: Record<T, string>; counts: Record<T, number> }) {
  const rows = (Object.keys(labels) as T[]).filter(key => counts[key] > 0)
  return (
    <Card title={title}>
      {rows.length === 0 ? <p className="module-hint">Keine Einträge.</p> : <dl className="module-facts">{rows.map(key => <div key={key}><dt>{labels[key]}</dt><dd>{counts[key].toLocaleString('de-DE')}</dd></div>)}</dl>}
    </Card>
  )
}

function KpiSection() {
  const client = useQueryClient()
  const { manage } = usePermissions()
  const [busy, setBusy] = useState(false), [problem, setProblem] = useState('')
  const started = useRef(false)
  const current = useQuery({ queryKey: ['finance', 'kpis'], queryFn: reportingApi.current })
  const history = useQuery({ queryKey: ['finance', 'kpi-history'], queryFn: () => reportingApi.history(addDays(today(), -90), today()) })
  const refresh = async (announce: boolean) => {
    setBusy(true)
    setProblem('')
    try {
      client.setQueryData<KpiSnapshot | null>(['finance', 'kpis'], await reportingApi.refresh())
      void client.invalidateQueries({ queryKey: ['finance', 'kpi-history'] })
      if (announce) toast.success('Kennzahlen neu berechnet')
    } catch (error) { setProblem(wireError(error)) } finally { setBusy(false) }
  }
  // Beim ersten Aufruf am Tag den Tagesstand einmal berechnen.
  const outdated = current.data !== undefined && current.data?.snapshot_date !== today()
  useEffect(() => {
    if (!manage || !outdated || started.current) return
    started.current = true
    void refresh(false)
  })
  return (
    <>
      <div className="module-head">
        <div><h2>Tagesstand</h2><p className="module-hint">{busy ? 'Kennzahlen werden berechnet…' : current.data ? `Stand ${formatDateTime(current.data.updated_at)}` : 'Noch nicht berechnet'}</p></div>
        {manage && <button type="button" className="btn btn--secondary" disabled={busy} onClick={() => void refresh(true)}>Neu berechnen</button>}
      </div>
      {problem && <div className="module-alert" role="alert">Die Kennzahlen konnten nicht aktualisiert werden. {problem}</div>}
      <Loaded query={current} failed="Kennzahlen konnten nicht geladen werden">
        {data => data ? <>
          <Stats label="Kennzahlen" cards={[
            ['Laufende Projekte', data.active_projects, 'bestätigt, in Vorbereitung oder aktiv'], ['Equipment im Einsatz', data.equipment_out_count, `von ${data.total_equipment} Geräten`],
            ['Auslastung', `${data.utilization_pct} %`, 'ausgegeben oder unterwegs'], ['Umsatz diesen Monat', formatMoney(data.monthly_revenue), 'berechnet, netto'],
            ['Offene Rechnungen', formatMoney(data.open_invoices_amount), `${formatMoney(data.overdue_invoices_amount)} überfällig`], ['Kunden', data.customer_count],
          ]} />
          <div className="module-cards">
            <CountTable title="Projekte nach Status" labels={PROJECT_STATUS_LABELS} counts={data.project_status} />
            <CountTable title="Equipment nach Status" labels={EQUIPMENT_STATUS_LABELS} counts={data.equipment_status} />
          </div>
        </> : <p className="module-hint">{manage ? 'Die Kennzahlen werden beim ersten Aufruf berechnet.' : 'Die Kennzahlen berechnet ein Administrator oder Manager.'}</p>}
      </Loaded>
      {(history.data?.length ?? 0) > 1 && <Card title="Auslastung der letzten 90 Tage"><UtilizationChart snapshots={[...history.data!].sort((a, b) => a.snapshot_date.localeCompare(b.snapshot_date))} /><p className="module-hint">Nur Tage, an denen Kennzahlen berechnet wurden.</p></Card>}
      {history.error && <Loaded query={history} failed="Verlauf konnte nicht geladen werden">{() => null}</Loaded>}
    </>
  )
}

function OverviewReport() {
  const state = useReportPeriod(), { range, valid } = state
  const money = useQuery({ queryKey: ['finance', 'report', range], queryFn: () => loadMoney(range), enabled: valid })
  const exportRows = (rows: MonthRow[]) => downloadCSV(generateCSV(
    [{ key: 'month', label: 'Monat' }, { key: 'invoiced', label: 'Berechnet brutto' }, { key: 'received', label: 'Eingegangen' }, { key: 'spent', label: 'Ausgegeben brutto' }],
    rows.map(row => ({ month: row.month, invoiced: moneyInput(row.invoiced), received: moneyInput(row.received), spent: moneyInput(row.spent) })),
  ), `Auswertung_${range.from}_${range.to}.csv`)
  return (
    <>
      <KpiSection />
      <h2>Umsatz und Ausgaben</h2>
      <PeriodFilter state={state} />
      {valid && (
        <Loaded query={money} failed="Umsatz und Ausgaben konnten nicht geladen werden">
          {data => <>
            <Stats label="Umsatz und Ausgaben" cards={[
              ['Berechnet netto', formatMoney(data.invoices.invoiced_net), data.invoices.discount_net ? `${formatMoney(data.invoices.invoiced_vat)} USt., gewährtes Skonto ${formatMoney(data.invoices.discount_net)} netto` : `${formatMoney(data.invoices.invoiced_vat)} USt.`], ['Eingegangen', formatMoney(data.invoices.received), 'erfasste Zahlungen'],
              ['Ausgaben netto', formatMoney(data.expenses.net), counted(data.expenses.count, 'Ausgabe', 'Ausgaben')], ['Ergebnis netto', formatMoney(data.invoices.invoiced_net - data.invoices.discount_net - data.expenses.net), data.invoices.discount_net ? 'berechnet abzüglich Skonto und Ausgaben' : 'berechnet abzüglich Ausgaben'],
            ]} />
            <Card title={`Verlauf ${showDay(range.from)} bis ${showDay(range.to)}`} actions={<button type="button" className="btn btn--secondary btn--sm" onClick={() => exportRows(data.rows)}>Als CSV herunterladen</button>}>
              <MoneyChart rows={data.rows} />
              <div className="module-table-wrap"><table className="module-table">
                <thead><tr><th>Monat</th><th className="is-number">Berechnet (brutto)</th><th className="is-number">Eingegangen</th><th className="is-number">Ausgegeben (brutto)</th></tr></thead>
                <tbody>{data.rows.map(row => <tr key={row.month}><td>{monthLabel(row.month)}</td><td className="is-number">{formatMoney(row.invoiced)}</td><td className="is-number">{formatMoney(row.received)}</td><td className="is-number">{formatMoney(row.spent)}</td></tr>)}</tbody>
              </table></div>
            </Card>
            {data.expenses.categories.length > 0 && <Card title="Ausgaben nach Kategorie"><dl className="module-facts">{data.expenses.categories.map(row => <div key={row.category_id ?? 'none'}><dt>{row.name || 'Ohne Kategorie'}</dt><dd>{formatMoney(row.gross)}</dd></div>)}</dl></Card>}
          </>}
        </Loaded>
      )}
    </>
  )
}

const REPORTS = [
  { key: 'overview', label: 'Übersicht', section: OverviewReport, finance: true },
  { key: 'customers', label: 'Je Kunde', section: CustomerReport, finance: true },
  { key: 'equipment', label: 'Je Gerät', section: EquipmentReport, finance: true },
  { key: 'unbilled', label: 'Nicht abgerechnet', section: UnbilledReport, finance: true },
  { key: 'returns', label: 'Rückgabe überfällig', section: OverdueReturnReport, finance: false },
] as const

function ReportsPage() {
  const [params] = useSearchParams()
  const { manage } = usePermissions()
  const reports = REPORTS.filter(report => manage || !report.finance)
  const active = reports.find(report => report.key === params.get('report')) ?? reports[0]
  const target = (key: string) => { const next = new URLSearchParams(params); next.set('report', key); return next.toString() }
  return (
    <FinancePage title="Auswertungen" hint={manage ? 'Kennzahlen aus Rechnungen, Ausgaben, Projekten und Lager' : 'Offene Rückgaben aus Projekten und Lager'} actions={<button type="button" className="btn btn--secondary" onClick={() => window.print()}>Drucken</button>}>
      <nav className="module-tabs" aria-label="Auswertung wählen">
        {reports.map(report => <Link key={report.key} to={{ search: target(report.key) }} aria-current={report === active ? 'page' : undefined}>{report.label}</Link>)}
      </nav>
      <active.section />
    </FinancePage>
  )
}

export default ReportsPage
