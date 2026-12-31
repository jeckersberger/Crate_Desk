import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { counted, formatMoney, moneyInput, today } from '../../services/finance'
import { reportingApi } from '../../services/reporting'
import { usePermissions } from '../../services/roles'
import { PROJECT_STATUS_LABELS } from '../../types/project'
import { PartnerReturnList } from '../Federation/loans/PartnerReturns'
import type { CustomerReportRow, EquipmentReportRow, OverdueReturn, UnbilledProject } from '../../types/reporting'
import { endText } from '../../utils/berlinTime'
import { Loaded, showDay, Stats } from '../Invoices/financeViews'
import { PeriodFilter } from './PeriodFilter'
import { useReportPeriod } from './reportPeriod'
import { ReportTable, type Column } from './ReportTable'

const amount = (value: number) => value.toLocaleString('de-DE')
const sum = <T,>(rows: T[], value: (row: T) => number) => rows.reduce((total, row) => total + value(row), 0)
const euro = <T,>(key: string, label: string, value: (row: T) => number): Column<T> => ({ key, label, value, show: row => formatMoney(value(row)), csv: row => moneyInput(value(row)) })
const count = <T,>(key: string, label: string, value: (row: T) => number): Column<T> => ({ key, label, value, show: row => amount(value(row)) })
const day = <T,>(key: string, label: string, value: (row: T) => string): Column<T> => ({ key, label, value, show: row => value(row) ? showDay(value(row)) : '—' })

const customerColumns: Column<CustomerReportRow>[] = [
  { key: 'customer', label: 'Kunde', value: row => row.customer_name || 'Ohne Namen', show: row => row.customer_id ? <Link to={`/contacts/${row.customer_id}`}>{row.customer_name || 'Ohne Namen'}</Link> : <>{row.customer_name || 'Ohne Namen'}<small>nicht mit einem Kontakt verknüpft</small></> },
  euro('invoiced', 'Umsatz netto', row => row.invoiced_net),
  euro('received', 'Bezahlt brutto', row => row.received),
  euro('open', 'Heute offen brutto', row => row.open),
  count('jobs', 'Aufträge', row => row.jobs),
  { ...day<CustomerReportRow>('last', 'Letzter Auftrag', row => row.last_job_date), show: row => row.last_job_id ? <><Link to={`/projects/${row.last_job_id}`}>{row.last_job_name}</Link><small>{showDay(row.last_job_date)}</small></> : '—' },
]

export function CustomerReport() {
  const state = useReportPeriod(), { range, valid } = state
  const query = useQuery({ queryKey: ['finance', 'report-customers', range], queryFn: () => reportingApi.customers(range.from, range.to), enabled: valid })
  return (
    <>
      <PeriodFilter state={state} />
      {valid && <Loaded query={query} failed="Die Auswertung je Kunde konnte nicht geladen werden">
        {rows => <>
          <Stats label="Summen je Kunde" cards={[
            ['Umsatz netto', formatMoney(sum(rows, row => row.invoiced_net)), 'berechnet im Zeitraum'], ['Bezahlt brutto', formatMoney(sum(rows, row => row.received)), 'eingegangen im Zeitraum'],
            ['Heute offen brutto', formatMoney(sum(rows, row => row.open)), 'über alle Rechnungen'], ['Aufträge', amount(sum(rows, row => row.jobs)), 'mit mindestens einem Tag im Zeitraum'],
          ]} />
          <ReportTable title="Auswertung je Kunde" rows={rows} columns={customerColumns} rowKey={row => row.customer_id ?? `name:${row.customer_name}`} start="invoiced" startDescending noun={['Kunde', 'Kunden']}
            empty="In diesem Zeitraum gibt es keine Rechnungen und keine Aufträge." fileName={`Kunden_${range.from}_${range.to}.csv`}
            note={<p className="module-hint">Gutschriften und Stornos sind abgezogen, Entwürfe zählen nicht. Anfragen, offene Angebote und Absagen zählen nicht als Auftrag.</p>} />
        </>}
      </Loaded>}
    </>
  )
}

const percent = (value: number) => `${value.toLocaleString('de-DE', { maximumFractionDigits: 1 })} %`
const equipmentColumns = (linked: boolean): Column<EquipmentReportRow>[] => [
  { key: 'name', label: 'Gerät', value: row => row.name, show: row => <><Link to={`/equipment/${row.equipment_id}`}>{row.name}</Link>{!row.is_active && <small>nicht mehr im Bestand</small>}</> },
  count('quantity', 'Bestand', row => row.quantity_total),
  count('days', 'Miettage', row => row.rental_days),
  { key: 'utilization', label: 'Auslastung', value: row => row.utilization, show: row => percent(row.utilization), csv: row => row.utilization.toLocaleString('de-DE', { useGrouping: false }) },
  count('jobs', 'Aufträge', row => row.projects),
  ...(linked ? [euro<EquipmentReportRow>('revenue', 'Umsatz netto', row => row.revenue ?? 0)] : []),
  euro('value', 'Rechnerischer Mietwert', row => row.rental_value),
  euro('purchase', 'Kaufpreis je Stück', row => row.purchase_price),
  count('damaged', 'Beschädigt zurück', row => row.damaged),
  count('repairs', 'Reparaturen', row => row.repairs),
  euro('cost', 'Reparaturkosten', row => row.repair_cost),
]

export function EquipmentReport() {
  const state = useReportPeriod(), { range, valid } = state
  const query = useQuery({ queryKey: ['finance', 'report-equipment', range], queryFn: () => reportingApi.equipment(range.from, range.to), enabled: valid })
  return (
    <>
      <PeriodFilter state={state} />
      {valid && <Loaded query={query} failed="Die Auswertung je Gerät konnte nicht geladen werden">
        {({ revenue_linked: linked, rows }) => <>
          <Stats label="Summen je Gerät" cards={[
            ['Miettage', amount(sum(rows, row => row.rental_days)), 'Stückzahl mal Kalendertage'],
            ...(linked ? [['Umsatz netto', formatMoney(sum(rows, row => row.revenue ?? 0)), 'aus verknüpften Rechnungspositionen'] as const] : []),
            ['Rechnerischer Mietwert', formatMoney(sum(rows, row => row.rental_value)), 'kein Umsatz'], ['Reparaturkosten', formatMoney(sum(rows, row => row.repair_cost)), counted(sum(rows, row => row.repairs), 'Reparatur', 'Reparaturen')],
          ]} />
          <ReportTable key={String(linked)} title="Auswertung je Gerät" rows={rows} columns={equipmentColumns(linked)} rowKey={row => row.equipment_id} start="days" startDescending noun={['Gerät', 'Geräte']}
            empty="Es gibt noch keine Geräte." fileName={`Geräte_${range.from}_${range.to}.csv`}
            note={<p className="module-hint">Der rechnerische Mietwert ist Miettage mal Tagespreis aus der Preisliste, ohne Staffel und Rabatt. Er zeigt, was ein Gerät nach Liste gebracht hätte, und ist kein Umsatz.{' '}
              {linked ? 'Der Umsatz enthält nur Rechnungspositionen, die mit dem Gerät verknüpft sind.' : 'Umsatz je Gerät ist noch nicht bekannt, weil keine Rechnungsposition mit einem Gerät verknüpft ist.'}</p>} />
        </>}
      </Loaded>}
    </>
  )
}

const unbilledColumns: Column<UnbilledProject>[] = [
  { key: 'project', label: 'Projekt', value: row => row.name, show: row => <><Link to={`/projects/${row.id}?tab=finance`}>{row.name}</Link>{row.project_number && <small>{row.project_number}</small>}</> },
  { key: 'customer', label: 'Kunde', value: row => row.customer_name, show: row => row.customer_id ? <Link to={`/contacts/${row.customer_id}`}>{row.customer_name || 'Kunde öffnen'}</Link> : '—' },
  day('end', 'Letzter Tag', row => row.end_date || row.start_date),
  { key: 'status', label: 'Status', value: row => PROJECT_STATUS_LABELS[row.status] },
  euro('invoiced', 'Bisher berechnet netto', row => row.invoiced_net),
  { key: 'drafts', label: 'Rechnungsentwurf', value: row => row.open_documents ? 'vorhanden' : 'keiner' },
]

export function UnbilledReport() {
  const query = useQuery({ queryKey: ['finance', 'report-unbilled'], queryFn: reportingApi.unbilled })
  return (
    <Loaded query={query} failed="Die Liste konnte nicht geladen werden">
      {rows => <ReportTable title="Fertig, aber nicht abgerechnet" rows={rows} columns={unbilledColumns} rowKey={row => row.id} start="end" noun={['Projekt', 'Projekte']} empty="Alles abgerechnet." fileName={`Nicht_abgerechnet_${today()}.csv`}
        note={<p className="module-hint">Projekte, die abgeschlossen oder zeitlich vorbei sind und noch keine vollständige Rechnung haben. Teil- und Abschlagsrechnungen zählen als „bisher berechnet“.</p>} />}
    </Loaded>
  )
}

export function OverdueReturnReport() {
  const query = useQuery({ queryKey: ['overdue-returns'], queryFn: reportingApi.overdueReturns })
  const { write } = usePermissions()
  const columns: Column<OverdueReturn>[] = [
    { key: 'equipment', label: 'Gerät', value: row => row.equipment_name, show: row => write ? <Link to={`/equipment/${row.equipment_id}`}>{row.equipment_name}</Link> : row.equipment_name },
    count('quantity', 'Noch draußen', row => row.quantity),
    { key: 'project', label: 'Projekt', value: row => row.project_name, show: row => <><Link to={`/projects/${row.project_id}`}>{row.project_name || 'Projekt öffnen'}</Link>{row.project_number && <small>{row.project_number}</small>}</> },
    { key: 'due', label: 'Mietende', value: row => row.due_date, show: row => row.due_at ? endText(row.due_at) : row.due_date ? showDay(row.due_date) : '—' },
    { ...count<OverdueReturn>('days', 'Tage überfällig', row => row.days_overdue) },
  ]
  return (
    <>
    <Loaded query={query} failed="Die Liste konnte nicht geladen werden">
      {rows => <ReportTable title="Rückgabe überfällig" rows={rows} columns={columns} rowKey={row => `${row.project_id}:${row.equipment_id}:${row.due_date}`} start="days" startDescending noun={['Eintrag', 'Einträge']} empty="Alles ist pünktlich zurück." fileName={`Rueckgabe_ueberfaellig_${today()}.csv`}
        note={<p className="module-hint">Ausgegebenes Material, dessen Mietende vorbei ist und das noch nicht zurückgebucht wurde.</p>} />}
    </Loaded>
    <PartnerReturnList />
    </>
  )
}
